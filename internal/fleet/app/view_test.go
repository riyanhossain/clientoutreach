package app_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// The view's events say which environment and nothing of what the owner did
// there (architecture-fleet §16.6, R6-8).
func TestViewEventsCarryTheEnvironmentOnly(t *testing.T) {
	f := newBrowserFleet(t, "signed_out", 1)
	release, err := f.app.OpenView(context.Background(), 1)
	if err != nil {
		t.Fatalf("OpenView: %v", err)
	}
	if got := viewEvents(t, f.world); len(got) != 1 || got[0] != `view.opened fleet {"env":1}` {
		t.Errorf("events after opening = %q, want one view.opened for the fleet with the environment only", got)
	}
	release()
	release()
	want := []string{`view.opened fleet {"env":1}`, `view.closed fleet {"env":1}`}
	if got := viewEvents(t, f.world); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events after closing = %q, want %q", got, want)
	}
}

// viewEvents returns the fleet's view events as "kind agent detail".
func viewEvents(t *testing.T, w *world) []string {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "fleet.db"))
	if err != nil {
		t.Fatalf("opening fleet.db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, COALESCE(agent_id, 'fleet'), detail_json FROM events WHERE kind LIKE 'view.%' ORDER BY id`)
	if err != nil {
		t.Fatalf("reading events: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, who, detail string
		if err := rows.Scan(&kind, &who, &detail); err != nil {
			t.Fatalf("reading events: %v", err)
		}
		out = append(out, fmt.Sprintf("%s %s %s", kind, who, detail))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading events: %v", err)
	}
	return out
}
