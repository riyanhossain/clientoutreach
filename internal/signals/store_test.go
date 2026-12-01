package signals_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var found = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

type fixture struct {
	db      *sql.DB
	clk     *clock.Fake
	log     *actionlog.Log
	signals *signals.Store
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(found.Add(24 * time.Hour))
	log := actionlog.New(db, clk)
	return fixture{db: db, clk: clk, log: log, signals: signals.New(db, log, clk)}
}

// newLead inserts a person found by a post and returns its id.
func (f fixture) newLead(t *testing.T, sourceRef string) int64 {
	t.Helper()
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO leads (kind, name, website, domain, country, city,
		segment, stage, score_reason, source, source_ref, created_at, updated_at)
		VALUES ('person', 'Example Person', '', '', 'US', '', 'A', 'found', '', 'posts', ?, 0, 0)`, sourceRef)
	if err != nil {
		t.Fatalf("inserting lead: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading lead id: %v", err)
	}
	return id
}

// intentPost is leadID's post on linkedin, known to the network as
// externalID and written at at.
func intentPost(leadID int64, externalID string, at time.Time) signals.Signal {
	return signals.Signal{LeadID: leadID, Channel: "linkedin", Kind: "intent_post",
		URL: "https://example.com/posts/1", Text: "Who builds booking pages?", ExternalID: externalID, At: at}
}

func (f fixture) record(t *testing.T, sg signals.Signal) int64 {
	t.Helper()
	id, _, err := f.signals.Record(t.Context(), sg)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	return id
}

func (f fixture) get(t *testing.T, id int64) signals.Signal {
	t.Helper()
	sg, err := f.signals.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return sg
}

func ids(sgs []signals.Signal) []int64 {
	var out []int64
	for _, sg := range sgs {
		out = append(out, sg.ID)
	}
	return out
}

func (f fixture) undrafted(t *testing.T, limit int) []int64 {
	t.Helper()
	sgs, err := f.signals.Undrafted(t.Context(), limit)
	if err != nil {
		t.Fatalf("Undrafted: %v", err)
	}
	return ids(sgs)
}

func (f fixture) setDrafted(t *testing.T, id int64) error {
	t.Helper()
	return store.InTx(t.Context(), f.db, func(tx *sql.Tx) error { return f.signals.SetDrafted(t.Context(), tx, id) })
}

func TestRecordSignalOnceByExternalID(t *testing.T) {
	f := newFixture(t)
	leadID := f.newLead(t, "in/example")
	first := intentPost(leadID, "urn:li:activity:1", found)

	id, created, err := f.signals.Record(t.Context(), first)
	if err != nil || !created {
		t.Fatalf("first Record = %d, %v, %v; want a new signal", id, created, err)
	}
	repeat := first
	repeat.Text = "The same post, read again."
	again, created, err := f.signals.Record(t.Context(), repeat)
	if err != nil || created || again != id {
		t.Errorf("repeat Record = %d, %v, %v; want %d, not created", again, created, err, id)
	}
	if got := f.get(t, id).Text; got != first.Text {
		t.Errorf("the repeat changed the text to %q", got)
	}
	otherKind := first
	otherKind.Kind = "comment_reply"
	if other := f.record(t, otherKind); other == id {
		t.Errorf("another kind with the same external id got the first signal's id %d", id)
	}

	entries, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SignalRecorded}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("%d signal.recorded rows, want 2: one per signal kept", len(entries))
	}
	e := entries[1] // newest first
	if e.LeadID != leadID || e.Channel != "linkedin" || e.Detail["signal_id"] != float64(id) || e.Detail["kind"] != "intent_post" {
		t.Errorf("signal.recorded = %+v, want lead %d on linkedin naming signal %d, intent_post", e, leadID, id)
	}
}

func TestRecordCutsTextToOneThousandCharacters(t *testing.T) {
	f := newFixture(t)
	sg := intentPost(f.newLead(t, "in/example"), "urn:li:activity:1", found)
	sg.Text = strings.Repeat("é", 1001)
	if got := f.get(t, f.record(t, sg)).Text; got != strings.Repeat("é", 1000) {
		t.Errorf("stored text has %d characters, want the first 1000", utf8.RuneCountInString(got))
	}
}

func TestRecordRefusesAnEmptyExternalID(t *testing.T) {
	f := newFixture(t)
	leadID := f.newLead(t, "in/example")
	if _, _, err := f.signals.Record(t.Context(), intentPost(leadID, "", found)); err == nil {
		t.Error("Record of a signal with no external id returned no error")
	}
	if sgs, err := f.signals.ListByLead(t.Context(), leadID); err != nil || len(sgs) != 0 {
		t.Errorf("ListByLead = %v, %v; want nothing stored", sgs, err)
	}
}

func TestGetReturnsTheRecordedSignal(t *testing.T) {
	f := newFixture(t)
	want := intentPost(f.newLead(t, "in/example"), "urn:li:activity:1", found)
	want.CampaignID = 7
	want.ID = f.record(t, want)
	if got := f.get(t, want.ID); got != want {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
}

func TestGetMissingSignalErrors(t *testing.T) {
	f := newFixture(t)
	if _, err := f.signals.Get(t.Context(), 99); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Get of a missing signal = %v, want one wrapping sql.ErrNoRows", err)
	}
}

func TestListByLeadReturnsTheLeadsSignalsOldestFirst(t *testing.T) {
	f := newFixture(t)
	leadID, other := f.newLead(t, "in/example"), f.newLead(t, "in/other")
	late := f.record(t, intentPost(leadID, "urn:li:activity:2", found.Add(time.Hour)))
	early := f.record(t, intentPost(leadID, "urn:li:activity:1", found))
	f.record(t, intentPost(other, "urn:li:activity:3", found))

	sgs, err := f.signals.ListByLead(t.Context(), leadID)
	if err != nil {
		t.Fatalf("ListByLead: %v", err)
	}
	if got, want := ids(sgs), []int64{early, late}; !slices.Equal(got, want) {
		t.Errorf("ListByLead = %v, want %v", got, want)
	}
}

func TestUndraftedOldestFirstAndSetDrafted(t *testing.T) {
	f := newFixture(t)
	leadID := f.newLead(t, "in/example")
	middle := f.record(t, intentPost(leadID, "urn:li:activity:2", found.Add(time.Hour)))
	oldest := f.record(t, intentPost(leadID, "urn:li:activity:1", found))
	newest := f.record(t, intentPost(leadID, "urn:li:activity:3", found.Add(2*time.Hour)))

	if got, want := f.undrafted(t, 2), []int64{oldest, middle}; !slices.Equal(got, want) {
		t.Errorf("Undrafted(2) = %v, want %v", got, want)
	}
	if err := f.setDrafted(t, oldest); err != nil {
		t.Fatalf("SetDrafted: %v", err)
	}
	if got, want := f.undrafted(t, 10), []int64{middle, newest}; !slices.Equal(got, want) {
		t.Errorf("Undrafted after SetDrafted = %v, want %v", got, want)
	}
	if got := f.get(t, oldest).DraftedAt; !got.Equal(f.clk.Now()) {
		t.Errorf("DraftedAt = %v, want the clock's %v", got, f.clk.Now())
	}
}

func TestSetDraftedRollsBackWithItsTransaction(t *testing.T) {
	f := newFixture(t)
	id := f.record(t, intentPost(f.newLead(t, "in/example"), "urn:li:activity:1", found))
	_ = store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		if err := f.signals.SetDrafted(t.Context(), tx, id); err != nil {
			t.Fatalf("SetDrafted: %v", err)
		}
		return sql.ErrTxDone // any error rolls back
	})
	if got := f.get(t, id).DraftedAt; !got.IsZero() {
		t.Errorf("DraftedAt = %v after the rollback, want zero", got)
	}
}

func TestSetDraftedMissingSignalErrors(t *testing.T) {
	f := newFixture(t)
	if err := f.setDrafted(t, 99); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("SetDrafted of a missing signal = %v, want one wrapping sql.ErrNoRows", err)
	}
}
