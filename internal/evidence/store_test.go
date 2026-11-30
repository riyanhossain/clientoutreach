package evidence_test

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var found = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// newLead inserts a lead and returns its id.
func newLead(t *testing.T, db *sql.DB, sourceRef string) int64 {
	t.Helper()
	res, err := db.ExecContext(t.Context(), `INSERT INTO leads (kind, name, website, domain, country, city,
		segment, stage, score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'found', '', 'osm', ?, 0, 0)`, sourceRef)
	if err != nil {
		t.Fatalf("inserting lead: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading lead id: %v", err)
	}
	return id
}

// add runs evidence.Add in a transaction of its own.
func add(t *testing.T, db *sql.DB, q evidence.Quote) error {
	t.Helper()
	return store.InTx(t.Context(), db, func(tx *sql.Tx) error { return evidence.Add(t.Context(), tx, q) })
}

func quote(leadID int64, text string, at time.Time) evidence.Quote {
	return evidence.Quote{LeadID: leadID, Quote: text, PageURL: "https://example.com/about", BearsOn: "what", FoundAt: at}
}

func forLead(t *testing.T, db *sql.DB, leadID int64) []evidence.Quote {
	t.Helper()
	qs, err := evidence.ForLead(t.Context(), db, leadID)
	if err != nil {
		t.Fatalf("ForLead: %v", err)
	}
	return qs
}

func texts(qs []evidence.Quote) []string {
	var out []string
	for _, q := range qs {
		out = append(out, q.Quote)
	}
	return out
}

func TestForLeadReturnsTheLeadsQuotesOldestFirst(t *testing.T) {
	db := storetest.New(t)
	leadID, other := newLead(t, db, "node/1"), newLead(t, db, "node/2")
	for _, q := range []evidence.Quote{
		quote(leadID, "Families welcome.", found.Add(2*time.Hour)),
		quote(leadID, "We fit crowns in a day.", found),
		quote(other, "Open on Sundays.", found),
		{LeadID: leadID, Quote: "Free parking.", PageURL: "https://example.com/visit", BearsOn: "need", FoundAt: found.Add(time.Hour)},
	} {
		if err := add(t, db, q); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}

	got := forLead(t, db, leadID)

	if want := []string{"We fit crowns in a day.", "Free parking.", "Families welcome."}; !slices.Equal(texts(got), want) {
		t.Fatalf("ForLead quotes = %q, want %q", texts(got), want)
	}
	q := got[1]
	if q.ID == 0 || q.LeadID != leadID || q.PageURL != "https://example.com/visit" || q.BearsOn != "need" ||
		!q.FoundAt.Equal(found.Add(time.Hour)) {
		t.Errorf("ForLead read back %+v", q)
	}
}

func TestForLeadWithoutQuotesIsEmpty(t *testing.T) {
	db := storetest.New(t)

	if got := forLead(t, db, newLead(t, db, "node/1")); got == nil || len(got) != 0 {
		t.Errorf("ForLead = %#v, want an empty slice", got)
	}
}

func TestAddRepeatOfLeadPageAndQuoteIsNoOp(t *testing.T) {
	db := storetest.New(t)
	leadID := newLead(t, db, "node/1")
	if err := add(t, db, quote(leadID, "We fit crowns in a day.", found)); err != nil {
		t.Fatalf("first Add: %v", err)
	}

	again := quote(leadID, "We fit crowns in a day.", found.Add(time.Hour))
	again.BearsOn = "who"
	if err := add(t, db, again); err != nil {
		t.Fatalf("repeated Add: %v", err)
	}

	got := forLead(t, db, leadID)
	if len(got) != 1 || got[0].BearsOn != "what" || !got[0].FoundAt.Equal(found) {
		t.Errorf("after a repeat, ForLead = %+v, want the first quote only", got)
	}
}

func TestAddRefusesAQuoteMissingWhatItNeeds(t *testing.T) {
	db := storetest.New(t)
	leadID := newLead(t, db, "node/1")
	cases := map[string]func(q *evidence.Quote){
		"empty quote":      func(q *evidence.Quote) { q.Quote = "" },
		"blank quote":      func(q *evidence.Quote) { q.Quote = "  \n" },
		"empty page":       func(q *evidence.Quote) { q.PageURL = "" },
		"no bears_on":      func(q *evidence.Quote) { q.BearsOn = "" },
		"unknown bears_on": func(q *evidence.Quote) { q.BearsOn = "price" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			q := quote(leadID, "We fit crowns in a day.", found)
			change(&q)
			if err := add(t, db, q); err == nil {
				t.Error("Add accepted it")
			}
		})
	}
	if got := forLead(t, db, leadID); len(got) != 0 {
		t.Errorf("refused quotes were stored: %+v", got)
	}
}

func TestAddWritesInTheCallersTransaction(t *testing.T) {
	db := storetest.New(t)
	leadID := newLead(t, db, "node/1")
	errLater := errors.New("a later step failed")

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		if err := evidence.Add(t.Context(), tx, quote(leadID, "We fit crowns in a day.", found)); err != nil {
			return fmt.Errorf("Add: %w", err)
		}
		return errLater
	})

	if !errors.Is(err, errLater) {
		t.Fatalf("InTx = %v, want the later step's error", err)
	}
	if got := forLead(t, db, leadID); len(got) != 0 {
		t.Errorf("a rolled-back quote was stored: %+v", got)
	}
}

func TestEvidenceIsAppendOnly(t *testing.T) {
	db := storetest.New(t)
	leadID := newLead(t, db, "node/1")
	if err := add(t, db, quote(leadID, "We fit crowns in a day.", found)); err != nil {
		t.Fatalf("Add: %v", err)
	}

	for _, stmt := range []string{
		`UPDATE evidence SET quote = 'We are the best dentist in town.'`,
		`DELETE FROM evidence`,
	} {
		_, err := db.ExecContext(t.Context(), stmt)
		if err == nil || !strings.Contains(err.Error(), "evidence is append-only") {
			t.Errorf("%s: error %v, want evidence is append-only", stmt, err)
		}
	}
	if got := forLead(t, db, leadID); len(got) != 1 || got[0].Quote != "We fit crowns in a day." {
		t.Errorf("after the refused changes, ForLead = %+v", got)
	}
}
