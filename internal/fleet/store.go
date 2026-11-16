// Package fleet keeps fleet.db: the register of bots, the do-not-contact list
// and contact register every bot shares, resource samples, and the fleet's
// events (architecture-fleet §5). It never opens a bot's own database.
package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// dsnParams are applied by the driver to every connection it opens, as in the
// instance database.
const dsnParams = "?_busy_timeout=5000&_foreign_keys=on&_journal_mode=wal"

// ErrInvalid is returned for a request the fleet cannot act on: an unknown
// kind, a slot outside 1 to 5, a claim without a time, or a required address
// or domain that does not normalise.
var ErrInvalid = errors.New("invalid request")

// Store is fleet.db.
type Store struct {
	db    *sql.DB
	clock clock.Clock
}

// Open opens the fleet database at path in WAL mode with a 5-second busy
// timeout, and applies pending migrations. Every time the store records or
// compares comes from c.
func Open(ctx context.Context, path string, c clock.Clock) (*Store, error) {
	db, err := sql.Open("sqlite", path+dsnParams)
	if err != nil {
		return nil, fmt.Errorf("opening the fleet database: %w", err)
	}
	// One connection makes concurrent checks and claims queue in database/sql,
	// so a claim's read and write can never interleave with another's, and a
	// transaction that reads before it writes never fails with "database is
	// locked".
	db.SetMaxOpenConns(1)
	s := &Store{db: db, clock: c}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// inTx runs fn in a transaction. It commits when fn returns nil, and rolls back
// when fn returns an error or panics.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	// After Commit this is a no-op that returns sql.ErrTxDone.
	defer func() { _ = tx.Rollback() }()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}

// ms converts t to UTC unix milliseconds, the form every *_at column stores.
func ms(t time.Time) int64 { return t.UnixMilli() }

// fromMs converts UTC unix milliseconds to a time in UTC.
func fromMs(v int64) time.Time { return time.UnixMilli(v).UTC() }

// maxBots is how many bots the fleet runs at once; their slots are 1 to
// maxBots.
const maxBots = 5

// validSlot reports whether slot is one of the fleet's bot slots.
func validSlot(slot int) bool { return slot >= 1 && slot <= maxBots }
