// Package storetest gives tests a fresh, migrated database.
package storetest

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// New returns a migrated database in t.TempDir(), closed when the test ends.
func New(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "outreach.db"))
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing test database: %v", err)
		}
	})
	return db
}
