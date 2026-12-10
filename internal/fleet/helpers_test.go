package fleet_test

import (
	"path/filepath"
	"strings"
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

// openStore opens the fleet store at path on clk, closed when the test ends.
func openStore(t *testing.T, path string, clk clock.Clock) *fleet.Store {
	t.Helper()
	s, err := fleet.Open(t.Context(), path, clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("closing the fleet store: %v", err)
		}
	})
	return s
}

// agent is the ID of test agent n: well formed, as the store checks, and
// distinct for each n from 1 to 25.
func agent(n int) string { return "ag_" + strings.Repeat(string(rune('a'+n)), 12) }

// addAgent registers agent(n), for a test where the agent's row matters.
func addAgent(t *testing.T, s *fleet.Store, n int) {
	t.Helper()
	if _, err := fleet.DB(s).ExecContext(t.Context(), `INSERT INTO agents (id, name, goal, state, created_at)
		VALUES (?, ?, 'book_calls', 'running', ?)`, agent(n), "Job", start.UnixMilli()); err != nil {
		t.Fatalf("adding agent %d: %v", n, err)
	}
}

// event is one row of the events table.
type event struct {
	kind    string
	agentID *string
	detail  string
}

// events returns every event in id order.
func events(t *testing.T, s *fleet.Store) []event {
	t.Helper()
	rows, err := fleet.DB(s).QueryContext(t.Context(), `SELECT kind, agent_id, detail_json FROM events ORDER BY id`)
	if err != nil {
		t.Fatalf("reading events: %v", err)
	}
	defer rows.Close()
	var got []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.kind, &e.agentID, &e.detail); err != nil {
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
