package actionlog_test

import (
	"database/sql"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)

func newLog(t *testing.T) (*actionlog.Log, *sql.DB, *clock.Fake) {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	return actionlog.New(db, c), db, c
}

func countRows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM actions`).Scan(&n); err != nil {
		t.Fatalf("counting actions: %v", err)
	}
	return n
}

func mustRecord(t *testing.T, l *actionlog.Log, e actionlog.Entry) int64 {
	t.Helper()
	id, err := l.Record(t.Context(), e)
	if err != nil {
		t.Fatalf("recording %+v: %v", e, err)
	}
	return id
}

func TestRecordDefaultsAtAndResult(t *testing.T) {
	l, _, _ := newLog(t)

	id := mustRecord(t, l, actionlog.Entry{Type: actionlog.SystemStarted})

	got, err := l.List(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1", len(got))
	}
	e := got[0]
	if e.ID != id {
		t.Errorf("ID = %d, want %d", e.ID, id)
	}
	if !e.At.Equal(t0) {
		t.Errorf("At = %v, want the clock's now %v", e.At, t0)
	}
	if e.Result != actionlog.ResultSuccess {
		t.Errorf("Result = %q, want %q", e.Result, actionlog.ResultSuccess)
	}
}

func TestRecordKeepsGivenAtAndResult(t *testing.T) {
	l, _, _ := newLog(t)
	at := t0.Add(-time.Hour)

	mustRecord(t, l, actionlog.Entry{Type: actionlog.SendBlocked, At: at, Result: actionlog.ResultSkipped, Reason: "suppressed"})

	got, err := l.List(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	if !got[0].At.Equal(at) || got[0].Result != actionlog.ResultSkipped || got[0].Reason != "suppressed" {
		t.Errorf("got %+v, want At %v, Result skipped, Reason suppressed", got[0], at)
	}
}

func TestRecordRejectsUnknownType(t *testing.T) {
	l, db, _ := newLog(t)

	for _, typ := range []string{"", "lead.deleted", "System.Started"} {
		if _, err := l.Record(t.Context(), actionlog.Entry{Type: typ}); err == nil {
			t.Errorf("Record(Type %q) succeeded, want an error", typ)
		}
	}
	if n := countRows(t, db); n != 0 {
		t.Errorf("actions has %d rows, want 0", n)
	}
}

func TestRecordStoresZeroIDsAsNull(t *testing.T) {
	l, db, _ := newLog(t)

	id := mustRecord(t, l, actionlog.Entry{Type: actionlog.LeadFound, LeadID: 7})

	var campaignID, leadID, variantID sql.NullInt64
	err := db.QueryRowContext(t.Context(),
		`SELECT campaign_id, lead_id, variant_id FROM actions WHERE id = ?`, id,
	).Scan(&campaignID, &leadID, &variantID)
	if err != nil {
		t.Fatalf("reading row: %v", err)
	}
	if campaignID.Valid || variantID.Valid {
		t.Errorf("campaign_id = %v, variant_id = %v, want both NULL", campaignID, variantID)
	}
	if !leadID.Valid || leadID.Int64 != 7 {
		t.Errorf("lead_id = %v, want 7", leadID)
	}
}

func TestRecordStoresNilDetailAsEmptyObject(t *testing.T) {
	l, db, _ := newLog(t)

	id := mustRecord(t, l, actionlog.Entry{Type: actionlog.SystemStarted})

	var detail string
	if err := db.QueryRowContext(t.Context(), `SELECT detail_json FROM actions WHERE id = ?`, id).Scan(&detail); err != nil {
		t.Fatalf("reading row: %v", err)
	}
	if detail != "{}" {
		t.Errorf("detail_json = %q, want {}", detail)
	}
}

func TestRecordRoundTripsEveryField(t *testing.T) {
	l, _, _ := newLog(t)
	want := actionlog.Entry{
		At:            t0.Add(-time.Minute),
		Type:          actionlog.LeadStageChanged,
		Channel:       "email",
		CampaignID:    3,
		LeadID:        4,
		VariantID:     5,
		PromptID:      "draft.first_contact",
		PromptVersion: 2,
		Model:         "example/model",
		Result:        actionlog.ResultFailed,
		Reason:        "timeout",
		Duration:      1500 * time.Millisecond,
		CostMicros:    42,
		Detail:        map[string]any{"from": "new", "to": "contacted", "cause": "send"},
	}

	want.ID = mustRecord(t, l, want)

	got, err := l.List(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	g := got[0]
	if !g.At.Equal(want.At) {
		t.Errorf("At = %v, want %v", g.At, want.At)
	}
	g.At = want.At
	if g.Detail["from"] != "new" || g.Detail["to"] != "contacted" || g.Detail["cause"] != "send" || len(g.Detail) != 3 {
		t.Errorf("Detail = %v, want %v", g.Detail, want.Detail)
	}
	g.Detail, want.Detail = nil, nil
	if !reflect.DeepEqual(g, want) {
		t.Errorf("got  %+v\nwant %+v", g, want)
	}
}

func TestRecordTxRollsBackWithTransaction(t *testing.T) {
	l, db, _ := newLog(t)
	errBoom := errors.New("boom")

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		if _, err := l.RecordTx(t.Context(), tx, actionlog.Entry{Type: actionlog.LeadFound}); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("InTx error = %v, want %v", err, errBoom)
	}
	if n := countRows(t, db); n != 0 {
		t.Errorf("actions has %d rows, want 0", n)
	}
}

func TestRecordTxCommitsWithTransaction(t *testing.T) {
	l, db, _ := newLog(t)

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		_, err := l.RecordTx(t.Context(), tx, actionlog.Entry{Type: actionlog.LeadFound})
		return err
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	if n := countRows(t, db); n != 1 {
		t.Errorf("actions has %d rows, want 1", n)
	}
}

// seed records the entries one minute apart, oldest first, and returns their
// ids in the same order.
func seed(t *testing.T, l *actionlog.Log, entries []actionlog.Entry) []int64 {
	t.Helper()
	ids := make([]int64, len(entries))
	for i, e := range entries {
		e.At = t0.Add(time.Duration(i) * time.Minute)
		ids[i] = mustRecord(t, l, e)
	}
	return ids
}

func ids(entries []actionlog.Entry) []int64 {
	out := make([]int64, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

func TestListFiltersAndOrders(t *testing.T) {
	l, db, _ := newLog(t)
	id := seed(t, l, []actionlog.Entry{
		{Type: actionlog.LeadFound, LeadID: 1, CampaignID: 10},
		{Type: actionlog.SendSucceeded, Channel: "email", LeadID: 1, CampaignID: 10},
		{Type: actionlog.SendFailed, Channel: "email", LeadID: 2, CampaignID: 20},
		{Type: actionlog.ReplyReceived, Channel: "email", LeadID: 2, CampaignID: 20},
		{Type: actionlog.SystemStarted},
		{Type: actionlog.SendSucceeded, Channel: "linkedin", LeadID: 3, CampaignID: 10},
	})

	for _, c := range []struct {
		name   string
		filter actionlog.Filter
		want   []int64
	}{
		{"no filter, newest first", actionlog.Filter{}, []int64{id[5], id[4], id[3], id[2], id[1], id[0]}},
		{"one type", actionlog.Filter{Types: []string{actionlog.SendSucceeded}}, []int64{id[5], id[1]}},
		{"several types", actionlog.Filter{Types: []string{actionlog.SendFailed, actionlog.LeadFound}}, []int64{id[2], id[0]}},
		{"channel", actionlog.Filter{Channel: "email"}, []int64{id[3], id[2], id[1]}},
		{"lead", actionlog.Filter{LeadID: 2}, []int64{id[3], id[2]}},
		{"campaign", actionlog.Filter{CampaignID: 10}, []int64{id[5], id[1], id[0]}},
		{"since is inclusive", actionlog.Filter{Since: t0.Add(4 * time.Minute)}, []int64{id[5], id[4]}},
		{"until is exclusive", actionlog.Filter{Until: t0.Add(2 * time.Minute)}, []int64{id[1], id[0]}},
		{"window", actionlog.Filter{Since: t0.Add(time.Minute), Until: t0.Add(3 * time.Minute)}, []int64{id[2], id[1]}},
		{"combined", actionlog.Filter{Types: []string{actionlog.SendSucceeded}, Channel: "email", CampaignID: 10}, []int64{id[1]}},
		{"limit and offset", actionlog.Filter{Limit: 2, Offset: 1}, []int64{id[4], id[3]}},
		{"nothing matches", actionlog.Filter{LeadID: 99}, []int64{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := l.List(t.Context(), c.filter)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if g := ids(got); !slices.Equal(g, c.want) {
				t.Errorf("ids = %v, want %v", g, c.want)
			}
		})
	}

	t.Run("newest first when times tie", func(t *testing.T) {
		l, _, _ := newLog(t)
		first := mustRecord(t, l, actionlog.Entry{Type: actionlog.LeadFound})
		second := mustRecord(t, l, actionlog.Entry{Type: actionlog.LeadFound})
		got, err := l.List(t.Context(), actionlog.Filter{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if g := ids(got); !slices.Equal(g, []int64{second, first}) {
			t.Errorf("ids = %v, want %v", g, []int64{second, first})
		}
	})

	t.Run("limit defaults to 100 and is capped at 1000", func(t *testing.T) {
		err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
			for range 1001 {
				if _, err := l.RecordTx(t.Context(), tx, actionlog.Entry{Type: actionlog.LLMCall}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("seeding: %v", err)
		}
		for _, c := range []struct{ limit, want int }{{0, 100}, {-1, 100}, {5000, 1000}, {1000, 1000}} {
			got, err := l.List(t.Context(), actionlog.Filter{Limit: c.limit})
			if err != nil {
				t.Fatalf("List(Limit %d): %v", c.limit, err)
			}
			if len(got) != c.want {
				t.Errorf("List(Limit %d) returned %d entries, want %d", c.limit, len(got), c.want)
			}
		}
	})
}

func TestCountByType(t *testing.T) {
	l, _, _ := newLog(t)
	seed(t, l, []actionlog.Entry{
		{Type: actionlog.LeadFound, LeadID: 1},
		{Type: actionlog.SendSucceeded, Channel: "email", LeadID: 1},
		{Type: actionlog.SendSucceeded, Channel: "email", LeadID: 2},
		{Type: actionlog.SendFailed, Channel: "email", LeadID: 2},
		{Type: actionlog.LeadFound, LeadID: 3},
	})
	all := map[string]int{actionlog.LeadFound: 2, actionlog.SendSucceeded: 2, actionlog.SendFailed: 1}

	for _, c := range []struct {
		name   string
		filter actionlog.Filter
		want   map[string]int
	}{
		{"all", actionlog.Filter{}, all},
		{"ignores limit and offset", actionlog.Filter{Limit: 1, Offset: 3}, all},
		{"types", actionlog.Filter{Types: []string{actionlog.SendFailed}}, map[string]int{actionlog.SendFailed: 1}},
		{"channel and lead", actionlog.Filter{Channel: "email", LeadID: 2}, map[string]int{actionlog.SendSucceeded: 1, actionlog.SendFailed: 1}},
		{"window", actionlog.Filter{Since: t0.Add(time.Minute), Until: t0.Add(4 * time.Minute)}, map[string]int{actionlog.SendSucceeded: 2, actionlog.SendFailed: 1}},
		{"nothing matches", actionlog.Filter{LeadID: 99}, map[string]int{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := l.CountByType(t.Context(), c.filter)
			if err != nil {
				t.Fatalf("CountByType: %v", err)
			}
			if !maps.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
