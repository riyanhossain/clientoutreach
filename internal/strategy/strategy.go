// Package strategy holds the bot's strategy: versions the owner asks the bot
// to propose, dictates or edits, and applying the approved one to a campaign.
// Nothing a version describes runs until the owner approves it, and the bot
// never changes its own strategy (invariant 19).
package strategy

import (
	"context"
	"database/sql"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// Section is the strategy for one channel: who to reach, where to find
// them, what to say and how much.
type Section struct {
	Channel     string          `json:"channel"` // "email" in R4
	Who         string          `json:"who"`
	Where       Where           `json:"where"`
	Evidence    string          `json:"evidence"`     // campaign.EvidenceSiteCheck or campaign.EvidenceQuotes
	Fit         string          `json:"fit"`          // the evidence to look for on the lead's own site
	Angles      []string        `json:"angles"`       // one or two; each becomes a variant
	Steps       []campaign.Step `json:"steps"`        // one to three
	DailyVolume int             `json:"daily_volume"` // 1 to 50
	StopWhen    string          `json:"stop_when"`
	Success     string          `json:"success"`
}

// Where is where a section's leads come from.
type Where struct {
	Places             []osm.Area `json:"places"` // OSMAreaID is 0 until strategy.apply resolves it
	Categories         []string   `json:"categories"`
	OvertureCategories []string   `json:"overture_categories"` // Overture basic_category labels
	Phrases            []string   `json:"phrases"`
	Pages              []string   `json:"pages"`
}

// Version is one row of strategies.
type Version struct {
	ID           int64
	Version      int
	Status       string // writing, proposed, approved, superseded, discarded or failed
	Origin       string // "bot", "owner" or "dictated"
	BasedOn      int64  // 0 is NULL
	DictatedText string
	Sections     []Section
	Missing      []string // what the bot needed and didn't have
	FailReason   string
	CreatedAt    time.Time
	DecidedAt    time.Time // zero until approved, superseded or discarded
}

// AreaResolver finds a place's boundary in map data. *osm.Source satisfies
// it.
type AreaResolver interface {
	ResolveArea(ctx context.Context, name, country string) (osm.Area, error)
}

// Service keeps the bot's strategy versions and applies the approved one.
type Service struct {
	db        *sql.DB
	settings  *settings.Store
	model     llm.Client
	campaigns *campaign.Service
	areas     AreaResolver
	jobs      *jobs.Queue
	log       *actionlog.Log
	clock     clock.Clock
	webSearch bool
}

// Option changes how a Service is built.
type Option func(*Service)

// WithWebSearch says the bot can search the web, so a strategy may use
// search phrases.
func WithWebSearch() Option { return func(s *Service) { s.webSearch = true } }

// New returns a Service over db.
func New(db *sql.DB, st *settings.Store, model llm.Client, cs *campaign.Service, areas AreaResolver, q *jobs.Queue,
	l *actionlog.Log, c clock.Clock, opts ...Option) *Service {
	s := &Service{db: db, settings: st, model: model, campaigns: cs, areas: areas, jobs: q, log: l, clock: c}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// jobPayload is the payload of strategy.write and strategy.apply. NextPlace
// is the place a strategy.apply waiting for the place search resumes at.
type jobPayload struct {
	StrategyID int64 `json:"strategy_id"`
	NextPlace  int   `json:"next_place,omitempty"`
}

// emailCountries returns the codes of the countries whose email rule isn't
// off, by tier, then name.
func (s *Service) emailCountries(ctx context.Context) ([]string, error) {
	countries, err := s.settings.Countries(ctx)
	if err != nil {
		return nil, err
	}
	var codes []string
	for _, c := range countries {
		if c.EmailMode != "off" {
			codes = append(codes, c.Code)
		}
	}
	return codes, nil
}
