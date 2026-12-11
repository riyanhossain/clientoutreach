package fleet_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

func TestAWaitingMigrationCopiesADatabaseThatHoldsData(t *testing.T) {
	names, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(names) < 2 {
		t.Fatalf("listing migrations: %v %v", names, err)
	}
	slices.Sort(names)
	dir := t.TempDir()
	path := filepath.Join(dir, "outreach.db")
	// The registry as an older binary left it: every migration but the
	// newest, and a row of data.
	raw, err := sql.Open("sqlite", path+"?_journal_mode=wal")
	if err != nil {
		t.Fatalf("opening %s: %v", path, err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := raw.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`)
	for i, name := range names[:len(names)-1] {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		exec(string(body))
		exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, 0)`, i+1)
	}
	exec(`CREATE TABLE marker (note TEXT) STRICT`)
	exec(`INSERT INTO marker (note) VALUES ('kept')`)
	raw.Close()
	version := len(names) - 1

	openStore(t, path, clock.NewFake(start))

	copies, err := filepath.Glob(filepath.Join(dir, fmt.Sprintf("outreach-v%04d-*.db", version)))
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies %v (%v), want one named for version %d", copies, err, version)
	}
	copied, err := sql.Open("sqlite", copies[0])
	if err != nil {
		t.Fatalf("opening the copy: %v", err)
	}
	defer copied.Close()
	var note string
	if err := copied.QueryRowContext(t.Context(), `SELECT note FROM marker`).Scan(&note); err != nil || note != "kept" {
		t.Errorf("the copy holds %q (%v), want kept", note, err)
	}
}
