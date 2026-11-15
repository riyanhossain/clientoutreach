package store_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// recorded lists the applied migrations as "version:applied_at" pairs.
func recorded(t *testing.T, db *sql.DB) string {
	t.Helper()
	var s sql.NullString
	err := db.QueryRowContext(t.Context(),
		`SELECT group_concat(version || ':' || applied_at, ' ' ORDER BY version) FROM schema_migrations`).Scan(&s)
	if err != nil {
		t.Fatalf("reading schema_migrations: %v", err)
	}
	return s.String
}

func openAndClose(t *testing.T, path string) string {
	t.Helper()
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing: %v", err)
		}
	}()
	return recorded(t, db)
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")

	first := openAndClose(t, path)
	second := openAndClose(t, path)

	if !strings.HasPrefix(first, "1:") {
		t.Fatalf("first Open recorded %q, want migration 1", first)
	}
	if second != first {
		t.Errorf("second Open recorded %q, want %q unchanged", second, first)
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	mustExec(t, db, `INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`)
	before := snapshot(t, db)
	if err := db.Close(); err != nil {
		t.Fatalf("closing: %v", err)
	}

	db, err = store.Open(t.Context(), path)
	if err == nil {
		_ = db.Close()
		t.Fatal("Open accepted a database written by a newer binary")
	}
	if !strings.Contains(err.Error(), "9999") {
		t.Errorf("error %q does not name the database's version", err)
	}

	// Read the file through the driver directly, since Open refuses it.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening the file directly: %v", err)
	}
	defer raw.Close()
	if after := snapshot(t, raw); after != before {
		t.Errorf("refused Open changed the database:\nbefore %s\n after %s", before, after)
	}
}

// snapshot describes the schema objects and recorded migrations.
func snapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	var objects string
	err := db.QueryRowContext(t.Context(),
		`SELECT group_concat(type || ' ' || name, ', ' ORDER BY type, name) FROM sqlite_schema`).Scan(&objects)
	if err != nil {
		t.Fatalf("reading sqlite_schema: %v", err)
	}
	return objects + " | " + recorded(t, db)
}
