// Package results computes the counts, rates and how sure they are that
// every improvement screen and suggestion stands on (architecture-fleet
// §17.2), and draft quality. It only reads.
package results

import (
	"database/sql"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The thresholds are constants, not settings, so nobody can lower one to
// manufacture a finding (R7-4).
const (
	SettleDays   = 14  // a contact counts in a rate once its first message is this many days old
	MinCounted   = 100 // counted contacts each arm needs before arms are compared (proposal)
	MinPositive  = 10  // positive replies the compared arms need between them (proposal)
	ShowRateFrom = 20  // below this denominator a rate is shown as counts and "too few to say"
)

// Service reads the instance's database.
type Service struct {
	db       *sql.DB
	settings *settings.Store
	clock    clock.Clock
}

// New returns a Service over the instance's database.
func New(db *sql.DB, st *settings.Store, c clock.Clock) *Service {
	return &Service{db: db, settings: st, clock: c}
}

// window turns [from, to) into milliseconds: a zero from is the start of
// time and a zero to is now.
func (s *Service) window(from, to time.Time) (int64, int64) {
	if to.IsZero() {
		to = s.clock.Now()
	}
	return store.Ms(from), store.Ms(to)
}
