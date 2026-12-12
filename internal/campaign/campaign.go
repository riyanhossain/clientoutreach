// Package campaign stores campaigns with their sequence steps and variants,
// feeds each active campaign's lead source, and enrols qualified leads. It
// never drafts and never sends.
package campaign

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// Campaign is a named combination of segment, lead source, channel, message
// sequence and daily cap. Source is "osm", "web", "posts" or "manual"; Status
// is "draft", "active" or "paused".
type Campaign struct {
	ID                             int64
	Name, Segment, Source, Channel string
	SourceConfig                   json.RawMessage
	Countries                      []string
	DailyCap, MinScore             int
	Status                         string
	StrategyID                     int64 // the strategy version that last applied it; 0 for none
}

// Step is one message of a campaign's sequence, sent OffsetDays after the first.
type Step struct {
	ID, CampaignID     int64
	StepNo, OffsetDays int
	Brief              string
}

// Variant is an alternative brief for a campaign's messages; enrolment picks
// one of the active ones at random so the dashboard can compare them.
type Variant struct {
	ID, CampaignID int64
	Name, Brief    string
	Active         bool
}

// Enrollment is one lead in one campaign. Status is "drafting",
// "pending_approval", "active", "stopped" or "completed".
type Enrollment struct {
	ID, LeadID, CampaignID, VariantID int64
	Status, StopReason                string
}

// Service stores campaigns and enrols leads in them.
type Service struct {
	db         *sql.DB
	settings   *settings.Store
	leads      *leads.Service
	guard      *safety.Guard
	log        *actionlog.Log
	clock      clock.Clock
	jobs       *jobs.Queue
	intn       func(n int) int    // in [0, n), for the variant choice
	recipients *mailcheck.Checker // nil: no recipient domain is checked
	verdicts   *verify.Service    // nil: only the score meets a campaign's minimum
}

// Option changes how a Service is built.
type Option func(*Service)

// WithRand makes Enroll choose variants from r, so tests can seed it. A
// *rand.Rand is not safe for concurrent use; the job runner enrols from one
// goroutine.
func WithRand(r *rand.Rand) Option {
	return func(s *Service) { s.intn = r.IntN }
}

// New returns a Service over db. Without WithRand it draws from
// math/rand/v2's shared source.
func New(db *sql.DB, st *settings.Store, ld *leads.Service, g *safety.Guard, l *actionlog.Log, c clock.Clock, opts ...Option) *Service {
	// The queue here only enqueues, inside this package's transactions; the
	// app's queue claims and runs the jobs from the same table.
	s := &Service{db: db, settings: st, leads: ld, guard: g, log: l, clock: c, jobs: jobs.New(db, c, l), intn: rand.IntN}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// defaultSteps is the PRD §5.3 sequence.
func defaultSteps() []Step {
	return []Step{
		{StepNo: 1, OffsetDays: 0, Brief: "One specific observation about their site, why it costs them customers, " +
			"a one-line offer. Under 90 words, plain text."},
		{StepNo: 2, OffsetDays: 4, Brief: "One additional useful finding or a relevant example of the owner's work."},
		{StepNo: 3, OffsetDays: 10, Brief: "Short closing note; no further contact unless they reply."},
	}
}

// Save creates c, or updates it when c.ID is set, with its steps and
// variants, in one transaction. No steps means the PRD's three; no variants
// means one active "default" with an empty brief. On update the steps are
// replaced and variants are matched by name; a variant left out is made
// inactive rather than deleted, because enrolments refer to it.
func (s *Service) Save(ctx context.Context, c Campaign, steps []Step, variants []Variant) (Campaign, error) {
	c.Name = strings.TrimSpace(c.Name)
	if len(steps) == 0 {
		steps = defaultSteps()
	}
	if len(variants) == 0 {
		variants = []Variant{{Name: "default", Active: true}}
	}
	if len(c.SourceConfig) == 0 {
		c.SourceConfig = json.RawMessage("{}")
	}
	if err := validate(c, steps, variants); err != nil {
		return Campaign{}, err
	}
	for _, code := range c.Countries {
		_, ok, err := s.settings.Country(ctx, code)
		if err != nil {
			return Campaign{}, fmt.Errorf("saving campaign: %w", err)
		}
		if !ok {
			return Campaign{}, fmt.Errorf("unknown country %q", code)
		}
	}
	countries, err := json.Marshal(append([]string{}, c.Countries...))
	if err != nil {
		return Campaign{}, fmt.Errorf("saving campaign: %w", err)
	}
	existed := c.ID != 0

	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var taken bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM campaigns WHERE name = ? AND id != ?)`,
			c.Name, c.ID).Scan(&taken)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("campaign name %q is already used", c.Name)
		}
		if c.ID, err = saveCampaign(ctx, tx, c, string(countries), store.Ms(s.clock.Now())); err != nil {
			return err
		}
		return s.saveSequence(ctx, tx, c.ID, existed, steps, variants)
	})
	if err != nil {
		return Campaign{}, fmt.Errorf("saving campaign %q: %w", c.Name, err)
	}
	return c, nil
}

// validate checks every rule that needs no database.
func validate(c Campaign, steps []Step, variants []Variant) error {
	switch {
	case c.Name == "":
		return fmt.Errorf("campaign name is empty")
	case !slices.Contains([]string{"A", "B", "C"}, c.Segment):
		return fmt.Errorf("segment %q is not A, B or C", c.Segment)
	case !slices.Contains([]string{"osm", "web", "posts", "manual"}, c.Source):
		return fmt.Errorf("source %q is not osm, web, posts or manual", c.Source)
	case c.Source == "posts" && !isBrowserChannel(c.Channel):
		return fmt.Errorf("channel %q is not a browser channel for posts source", c.Channel)
	case c.Source != "posts" && c.Channel != "email":
		return fmt.Errorf("channel %q is not email", c.Channel)
	case !slices.Contains([]string{"draft", "active", "paused"}, c.Status):
		return fmt.Errorf("status %q is not draft, active or paused", c.Status)
	case c.DailyCap < 1 || c.DailyCap > 50:
		return fmt.Errorf("daily cap %d is not from 1 to 50", c.DailyCap)
	case c.MinScore < 0 || c.MinScore > 100:
		return fmt.Errorf("min score %d is not from 0 to 100", c.MinScore)
	case len(steps) > 3:
		return fmt.Errorf("a campaign has one to three steps, not %d", len(steps))
	}
	if err := checkSourceConfig(c); err != nil {
		return err
	}
	if err := checkPostsConfig(c); err != nil {
		return err
	}
	for i, st := range steps {
		switch {
		case st.StepNo != i+1:
			return fmt.Errorf("steps must be numbered from 1 without gaps")
		case i == 0 && st.OffsetDays != 0:
			return fmt.Errorf("step 1 must have offset 0, not %d", st.OffsetDays)
		case i > 0 && st.OffsetDays <= steps[i-1].OffsetDays:
			return fmt.Errorf("step %d offset must be later than step %d's", st.StepNo, i)
		case strings.TrimSpace(st.Brief) == "":
			return fmt.Errorf("step %d brief is empty", st.StepNo)
		}
	}
	names := map[string]bool{}
	active := false
	for _, v := range variants {
		if names[v.Name] {
			return fmt.Errorf("variant name %q is used twice", v.Name)
		}
		names[v.Name] = true
		active = active || v.Active
	}
	if !active {
		return fmt.Errorf("a campaign needs at least one active variant")
	}
	return nil
}

// saveCampaign inserts c, or updates it when c.ID is set, and returns its id.
func saveCampaign(ctx context.Context, tx *sql.Tx, c Campaign, countries string, nowMs int64) (int64, error) {
	strategyID := sql.NullInt64{Int64: c.StrategyID, Valid: c.StrategyID != 0}
	if c.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
			countries_json, daily_cap, min_score, status, strategy_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.Name, c.Segment, c.Source, string(c.SourceConfig), c.Channel, countries, c.DailyCap, c.MinScore, c.Status,
			strategyID, nowMs)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	res, err := tx.ExecContext(ctx, `UPDATE campaigns SET name = ?, segment = ?, source = ?, source_config_json = ?,
		channel = ?, countries_json = ?, daily_cap = ?, min_score = ?, status = ?, strategy_id = ? WHERE id = ?`,
		c.Name, c.Segment, c.Source, string(c.SourceConfig), c.Channel, countries, c.DailyCap, c.MinScore, c.Status,
		strategyID, c.ID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return 0, fmt.Errorf("campaign %d not found: %w", c.ID, sql.ErrNoRows)
	}
	return c.ID, nil
}

// saveStepsAndVariants replaces campaignID's steps and upserts its variants.
func saveStepsAndVariants(ctx context.Context, tx *sql.Tx, campaignID int64, steps []Step, variants []Variant) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM campaign_steps WHERE campaign_id = ?`, campaignID); err != nil {
		return err
	}
	for _, st := range steps {
		_, err := tx.ExecContext(ctx, `INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief)
			VALUES (?, ?, ?, ?)`, campaignID, st.StepNo, st.OffsetDays, st.Brief)
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE variants SET active = 0 WHERE campaign_id = ?`, campaignID); err != nil {
		return err
	}
	for _, v := range variants {
		_, err := tx.ExecContext(ctx, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, ?, ?, ?)
			ON CONFLICT (campaign_id, name) DO UPDATE SET brief = excluded.brief, active = excluded.active`,
			campaignID, v.Name, v.Brief, v.Active)
		if err != nil {
			return err
		}
	}
	return nil
}

const campaignColumns = `id, name, segment, source, source_config_json, channel, countries_json, daily_cap, min_score,
	status, COALESCE(strategy_id, 0)`

func scanCampaign(scan func(dest ...any) error) (Campaign, error) {
	var c Campaign
	var config, countries string
	err := scan(&c.ID, &c.Name, &c.Segment, &c.Source, &config, &c.Channel, &countries, &c.DailyCap, &c.MinScore, &c.Status,
		&c.StrategyID)
	if err != nil {
		return Campaign{}, err
	}
	c.SourceConfig = json.RawMessage(config)
	if err := json.Unmarshal([]byte(countries), &c.Countries); err != nil {
		return Campaign{}, fmt.Errorf("decoding countries of campaign %d: %w", c.ID, err)
	}
	return c, nil
}

// Get returns campaign id with its steps in order and its variants.
func (s *Service) Get(ctx context.Context, id int64) (Campaign, []Step, []Variant, error) {
	c, err := scanCampaign(s.db.QueryRowContext(ctx, `SELECT `+campaignColumns+` FROM campaigns WHERE id = ?`, id).Scan)
	if err != nil {
		return Campaign{}, nil, nil, fmt.Errorf("getting campaign %d: %w", id, err)
	}
	steps, variants, err := sequenceOf(ctx, s.db, id)
	if err != nil {
		return Campaign{}, nil, nil, err
	}
	return c, steps, variants, nil
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// sequenceOf reads campaignID's steps in order and its variants through q.
func sequenceOf(ctx context.Context, q querier, campaignID int64) ([]Step, []Variant, error) {
	steps, err := listSteps(ctx, q, campaignID)
	if err != nil {
		return nil, nil, err
	}
	variants, err := listVariants(ctx, q, campaignID)
	return steps, variants, err
}

// List returns every campaign, oldest first.
func (s *Service) List(ctx context.Context) ([]Campaign, error) {
	return s.listCampaigns(ctx, "", 0)
}

// listCampaigns returns the campaigns with status, or all when status is "",
// whose id is onlyID unless onlyID is 0.
func (s *Service) listCampaigns(ctx context.Context, status string, onlyID int64) ([]Campaign, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+campaignColumns+` FROM campaigns
		WHERE (? = '' OR status = ?) AND (? = 0 OR id = ?) ORDER BY id`, status, status, onlyID, onlyID)
	if err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	defer rows.Close()
	campaigns := []Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing campaigns: %w", err)
		}
		campaigns = append(campaigns, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	return campaigns, nil
}

func listSteps(ctx context.Context, q querier, campaignID int64) ([]Step, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, campaign_id, step_no, offset_days, brief FROM campaign_steps
		WHERE campaign_id = ? ORDER BY step_no`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing steps of campaign %d: %w", campaignID, err)
	}
	defer rows.Close()
	steps := []Step{}
	for rows.Next() {
		var st Step
		if err := rows.Scan(&st.ID, &st.CampaignID, &st.StepNo, &st.OffsetDays, &st.Brief); err != nil {
			return nil, fmt.Errorf("listing steps of campaign %d: %w", campaignID, err)
		}
		steps = append(steps, st)
	}
	return steps, rows.Err()
}

func listVariants(ctx context.Context, q querier, campaignID int64) ([]Variant, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, campaign_id, name, brief, active FROM variants
		WHERE campaign_id = ? ORDER BY id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing variants of campaign %d: %w", campaignID, err)
	}
	defer rows.Close()
	variants := []Variant{}
	for rows.Next() {
		var v Variant
		if err := rows.Scan(&v.ID, &v.CampaignID, &v.Name, &v.Brief, &v.Active); err != nil {
			return nil, fmt.Errorf("listing variants of campaign %d: %w", campaignID, err)
		}
		variants = append(variants, v)
	}
	return variants, rows.Err()
}

// Counts returns the number of campaignID's enrolments in each status.
func (s *Service) Counts(ctx context.Context, campaignID int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT status, COUNT(*) FROM enrollments WHERE campaign_id = ? GROUP BY status`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("counting enrolments of campaign %d: %w", campaignID, err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, fmt.Errorf("counting enrolments of campaign %d: %w", campaignID, err)
		}
		counts[status] = n
	}
	return counts, rows.Err()
}
