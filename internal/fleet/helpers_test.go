package fleet_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

var start = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// newStore returns a migrated fleet store in t.TempDir() on a fake clock set to
// start, closed when the test ends.
func newStore(t *testing.T) (*fleet.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(start)
	s, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "fleet.db"), clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("closing the fleet store: %v", err)
		}
	})
	return s, clk
}

// event is one row of the events table.
type event struct {
	kind   string
	slot   *int
	detail string
}

// events returns every event in id order.
func events(t *testing.T, s *fleet.Store) []event {
	t.Helper()
	rows, err := fleet.DB(s).QueryContext(t.Context(), `SELECT kind, slot, detail_json FROM events ORDER BY id`)
	if err != nil {
		t.Fatalf("reading events: %v", err)
	}
	defer rows.Close()
	var got []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.kind, &e.slot, &e.detail); err != nil {
			t.Fatalf("scanning an event: %v", err)
		}
		got = append(got, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading events: %v", err)
	}
	return got
}

// count returns the number of rows in table.
func count(t *testing.T, s *fleet.Store, table string) int {
	t.Helper()
	var n int
	if err := fleet.DB(s).QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}
