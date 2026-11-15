// Package store opens the SQLite database, applies its migrations, and holds
// the transaction and time helpers every other package uses with it.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// dsnParams are applied by the driver to every connection it opens.
// foreign_keys and busy_timeout belong to a connection, not to the file, so
// setting them once with Exec would cover only one connection in the pool.
const dsnParams = "?_busy_timeout=5000&_foreign_keys=on&_journal_mode=wal"

// Open opens the database file at path in WAL mode with foreign keys on and
// a 5-second busy timeout, and applies pending migrations.
//
// The pool holds one connection, so callers inside InTx must use the tx they
// are given, and must close Rows before running the next statement; either
// mistake waits forever for the connection it already holds.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+dsnParams)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	// Writers queue for the one connection in database/sql, honouring their
	// context, instead of meeting inside SQLite, where a transaction that read
	// before writing fails at once with "database is locked" whatever the busy
	// timeout. The timeout still covers other processes using the file.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// InTx runs fn in a transaction. It commits when fn returns nil, and rolls
// back when fn returns an error or panics; a panic then continues to the
// caller.
func InTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	// Deferred so it also runs when fn panics or calls runtime.Goexit, as
	// t.Fatal does; without it the transaction would hold its connection. After
	// Commit it is a no-op that returns sql.ErrTxDone, which says nothing new.
	defer func() { _ = tx.Rollback() }()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}

// Ms converts t to UTC unix milliseconds, the form every *_at column stores.
// The zero time becomes 0, not its large negative unix value.
func Ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// FromMs converts UTC unix milliseconds to a time in UTC. 0 becomes the zero
// time, so an unset time survives a round trip through Ms.
func FromMs(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}
