package storetest_test

import (
	"database/sql"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

func TestNewReturnsMigratedDatabase(t *testing.T) {
	db := storetest.New(t)

	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("reading schema_migrations: %v", err)
	}
	if n == 0 {
		t.Error("no migrations recorded")
	}
}

func TestNewClosesDatabaseAtCleanup(t *testing.T) {
	var db *sql.DB
	t.Run("user", func(t *testing.T) { db = storetest.New(t) })

	if err := db.PingContext(t.Context()); err == nil {
		t.Error("database still open after the test that created it finished")
	}
}
