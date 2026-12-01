// Package improve keeps the bot's suggestions for improving its campaigns,
// each stored only with its evidence (R7-3), and the weekly review that
// makes them (architecture-fleet §17). Nothing here changes a campaign or a
// strategy on its own: only the owner's Apply does (R7-1).
package improve

import (
	"database/sql"
	"errors"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// The kinds are a closed list (R7-2), and the thresholds are constants, not
// settings, so nobody can lower one to manufacture a suggestion (R7-4).
const (
	KindRetireVariant = "retire_variant"
	KindTryVariant    = "try_variant"
	KindRewriteStep   = "rewrite_step"
	MinDecided        = 20 // owner-decided sequences of a campaign before a step's edits can make a suggestion (proposal)
	QuietDays         = 28 // a dismissed suggestion is not made again for the same target sooner
	MaxModelCalls     = 3  // model calls per weekly review
)

var (
	// ErrNoEvidence is returned by Save for a suggestion without the evidence
	// its kind needs, or below the minimum sample.
	ErrNoEvidence = errors.New("suggestion lacks the evidence its kind needs")
	// ErrRepeat is returned by Save when the same kind and target has an open
	// suggestion, or had one dismissed less than QuietDays ago.
	ErrRepeat = errors.New("the same suggestion is open or was dismissed recently")
	// ErrNotOpen is returned when deciding a suggestion that is already decided.
	ErrNotOpen = errors.New("suggestion is not open")
)

// Service keeps the suggestions register.
type Service struct {
	db        *sql.DB
	campaigns *campaign.Service
	results   *results.Service
	strategy  *strategy.Service
	model     llm.Client
	settings  *settings.Store
	log       *actionlog.Log
	clock     clock.Clock
	// applying is held for the whole of an Apply, so two tabs pressing
	// Apply at once can't both pass the open check and change twice (R7-6).
	applying sync.Mutex
}

// New returns a Service over the instance's database.
func New(db *sql.DB, cs *campaign.Service, r *results.Service, sv *strategy.Service, lc llm.Client,
	st *settings.Store, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, campaigns: cs, results: r, strategy: sv, model: lc, settings: st, log: l, clock: c}
}
