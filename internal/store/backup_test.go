package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// copies lists the files in dir matching pattern, oldest first.
func copies(t *testing.T, dir, pattern string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatalf("listing copies: %v", err)
	}
	slices.Sort(names)
	return names
}

// openCopy opens a backup file directly, closed when the test ends.
func openCopy(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening the copy: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestBackupOpensAndHoldsTheSameRows(t *testing.T) {
	db := storetest.New(t)
	mustExec(t, db, `CREATE TABLE marker (note TEXT) STRICT`)
	mustExec(t, db, `INSERT INTO marker (note) VALUES ('first'), ('second')`)
	dir := filepath.Join(t.TempDir(), "backups")

	if err := store.Backup(t.Context(), db, dir, 7); err != nil {
		t.Fatalf("Backup: %v", err)
	}

	got := copies(t, dir, "outreach-*.db")
	if len(got) != 1 {
		t.Fatalf("copies %v, want one outreach-<time>.db", got)
	}
	info, err := os.Stat(got[0])
	if err != nil {
		t.Fatalf("reading the copy: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the copy's mode is %o, want 600", mode)
	}
	if want, have := snapshot(t, db), snapshot(t, openCopy(t, got[0])); have != want {
		t.Errorf("the copy's schema is\n%s\nwant\n%s", have, want)
	}
	var notes string
	if err := openCopy(t, got[0]).QueryRowContext(t.Context(),
		`SELECT group_concat(note, ',' ORDER BY note) FROM marker`).Scan(&notes); err != nil {
		t.Fatalf("reading the copy: %v", err)
	}
	if notes != "first,second" {
		t.Errorf("the copy holds %q, want first,second", notes)
	}
}

func TestTheEighthNightlyCopyRemovesTheOldest(t *testing.T) {
	db := storetest.New(t)
	dir := filepath.Join(t.TempDir(), "backups")
	var oldest string
	for n := range 8 {
		if err := store.Backup(t.Context(), db, dir, 7); err != nil {
			t.Fatalf("Backup %d: %v", n+1, err)
		}
		if n == 0 {
			oldest = copies(t, dir, "outreach-*.db")[0]
		}
	}

	got := copies(t, dir, "outreach-*.db")
	if len(got) != 7 {
		t.Fatalf("%d copies after the eighth, want 7", len(got))
	}
	if slices.Contains(got, oldest) {
		t.Errorf("the oldest copy %s is still there", filepath.Base(oldest))
	}
}
