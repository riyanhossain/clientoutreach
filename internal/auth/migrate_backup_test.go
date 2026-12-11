package auth

import (
	"database/sql"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestAWaitingMigrationCopiesADatabaseThatHoldsData(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "auth.db")+dsnParams)
	if err != nil {
		t.Fatalf("opening auth.db: %v", err)
	}
	defer db.Close()
	first := &fstest.MapFile{Data: []byte(`CREATE TABLE marker (note TEXT) STRICT; INSERT INTO marker VALUES ('kept');`)}
	if err := migrateFrom(t.Context(), db, fstest.MapFS{"migrations/0001_a.sql": first}); err != nil {
		t.Fatalf("migrating to version 1: %v", err)
	}

	err = migrateFrom(t.Context(), db, fstest.MapFS{"migrations/0001_a.sql": first,
		"migrations/0002_b.sql": {Data: []byte(`CREATE TABLE later (x INTEGER) STRICT;`)}})
	if err != nil {
		t.Fatalf("migrating to version 2: %v", err)
	}

	copies, err := filepath.Glob(filepath.Join(dir, "auth-v0001-*.db"))
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies %v (%v), want one named for version 1", copies, err)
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
	if got, _ := filepath.Glob(filepath.Join(dir, "auth-v*.db")); len(got) != 1 {
		t.Errorf("copies %v, want only the one before version 2", got)
	}
}
