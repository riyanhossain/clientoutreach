package store_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// atPreviousVersion writes, at path, a database holding every migration but
// the newest and a marker row, so Open finds one migration waiting. It returns
// the version the database holds.
func atPreviousVersion(t *testing.T, path string) int {
	t.Helper()
	names, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(names) < 2 {
		t.Fatalf("listing migrations: %v %v", names, err)
	}
	slices.Sort(names)
	db, err := sql.Open("sqlite", path+"?_journal_mode=wal")
	if err != nil {
		t.Fatalf("opening %s: %v", path, err)
	}
	defer db.Close()
	mustExec(t, db, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`)
	for i, name := range names[:len(names)-1] {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		mustExec(t, db, string(body))
		mustExec(t, db, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, 0)`, i+1)
	}
	mustExec(t, db, `CREATE TABLE marker (note TEXT) STRICT`)
	mustExec(t, db, `INSERT INTO marker (note) VALUES ('kept')`)
	return len(names) - 1
}

func TestAWaitingMigrationCopiesADatabaseThatHoldsData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "outreach.db")
	version := atPreviousVersion(t, path)

	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	db.Close()

	got := copies(t, dir, fmt.Sprintf("outreach-v%04d-*.db", version))
	if len(got) != 1 {
		t.Fatalf("copies %v, want one named for version %d", got, version)
	}
	var note string
	if err := openCopy(t, got[0]).QueryRowContext(t.Context(), `SELECT note FROM marker`).Scan(&note); err != nil {
		t.Fatalf("reading the copy: %v", err)
	}
	if note != "kept" {
		t.Errorf("the copy holds %q, want kept", note)
	}
}

func TestAnEmptyDatabaseIsMigratedWithoutACopy(t *testing.T) {
	dir := t.TempDir()

	openAndClose(t, filepath.Join(dir, "outreach.db"))

	if got := copies(t, dir, "outreach-v*.db"); len(got) != 0 {
		t.Errorf("an empty database was copied: %v", got)
	}
}

func TestOnlyTheNewestTwoMigrationCopiesAreKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "outreach.db")
	version := atPreviousVersion(t, path)
	db := openCopy(t, path)
	for range 3 {
		if err := store.BackupBeforeMigration(t.Context(), db, version); err != nil {
			t.Fatalf("BackupBeforeMigration: %v", err)
		}
	}

	if got := copies(t, dir, "outreach-v*.db"); len(got) != 2 {
		t.Errorf("%d copies beside the database, want 2", len(got))
	}
}

func TestAFailedCopyStopsTheMigration(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "outreach.db")
	atPreviousVersion(t, path)
	// An open connection keeps the -wal and -shm files, so the database still
	// opens once its directory refuses new files, and only the copy fails.
	held := openCopy(t, path)
	before := snapshot(t, held)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("making the directory read-only: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	db, err := store.Open(t.Context(), path)
	if err == nil {
		db.Close()
		t.Fatal("Open migrated a database it could not copy first")
	}
	if !strings.Contains(err.Error(), "copy") {
		t.Errorf("error %q does not say the copy failed", err)
	}
	if after := snapshot(t, held); after != before {
		t.Errorf("the database changed:\nbefore %s\n after %s", before, after)
	}
}
