// Package summary computes an instance's counts and money for the fleet's
// screens from its own database (architecture-fleet §7). A summary never
// carries a lead's name, an address, a domain or message text.
package summary

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Service builds summaries.
type Service struct {
	db        *sql.DB
	settings  *settings.Store
	guard     *safety.Guard
	approvals *approval.Service
	notify    *notify.Notifier
	pool      *pool.Service
	clock     clock.Clock
	// Only whether a value is set is ever read from these two.
	file    config.Secrets // version 1's secrets file, the fallback
	secrets *secrets.Store // what the owner set on screen, which wins
}

// New returns a Service over the instance's database. file is version 1's
// secrets file and sec the secrets store, whose values win over the file's.
func New(db *sql.DB, st *settings.Store, g *safety.Guard, c clock.Clock, file config.Secrets, sec *secrets.Store) *Service {
	log, n := actionlog.New(db, c), notify.New(db, c)
	return &Service{db: db, settings: st, guard: g, clock: c, file: file, secrets: sec,
		approvals: approval.New(db, st, log, c), notify: n, pool: pool.New(db, st, log, n, c)}
}

// Now returns the summary as of now. AgentID and Version are the caller's: the
// database knows neither.
func (s *Service) Now(ctx context.Context) (fleetclient.Summary, error) {
	var sum fleetclient.Summary
	now := s.clock.Now()
	dayStart, err := s.dayStart(ctx, now)
	if err != nil {
		return sum, err
	}
	for _, fill := range []func(context.Context, *fleetclient.Summary, time.Time, time.Time) error{
		s.fillBot, s.fillToday, s.fillNeedsYou, s.fillSpend, s.fillLeadSupply, s.fillSenders, s.fillSetup,
		s.fillStrategy, s.fillLastError,
	} {
		if err := fill(ctx, &sum, now, dayStart); err != nil {
			return fleetclient.Summary{}, fmt.Errorf("building the fleet summary: %w", err)
		}
	}
	return sum, nil
}

// dayStart is midnight of now's day in the working-hours timezone, the
// owner's local day that budgets and caps also follow.
func (s *Service) dayStart(ctx context.Context, now time.Time) (time.Time, error) {
	w, err := s.settings.WorkingHours(ctx)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc), nil
}

func (s *Service) fillBot(ctx context.Context, sum *fleetclient.Summary, _, _ time.Time) error {
	var err error
	if sum.Name, err = s.settings.BotName(ctx); err != nil {
		return err
	}
	if sum.Goal, err = s.settings.BotGoal(ctx); err != nil {
		return err
	}
	paused, err := s.settings.Paused(ctx)
	if err != nil {
		return err
	}
	sum.State = "running"
	if paused {
		sum.State = "paused"
	}
	var started sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(started_at) FROM uptime_spans`).Scan(&started); err != nil {
		return fmt.Errorf("reading the start time: %w", err)
	}
	if started.Valid {
		sum.StartedAt = store.FromMs(started.Int64)
	}
	return nil
}

func (s *Service) fillToday(ctx context.Context, sum *fleetclient.Summary, now, dayStart time.Time) error {
	since, month := store.Ms(dayStart), store.Ms(now.AddDate(0, 0, -30))
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM leads WHERE created_at >= ?),
		(SELECT COUNT(*) FROM send_ledger WHERE channel = 'email' AND confirmed_at >= ?),
		(SELECT COUNT(*) FROM send_ledger WHERE post_target_id IS NOT NULL AND confirmed_at >= ?),
		(SELECT COUNT(*) FROM messages WHERE direction = 'in' AND created_at >= ?),
		(SELECT COUNT(*) FROM messages WHERE direction = 'in' AND classification = 'interested' AND created_at >= ?),
		(SELECT COUNT(*) FROM messages WHERE direction = 'in' AND classification = 'interested' AND created_at >= ?)`,
		since, since, since, since, since, month).Scan(&sum.Today.LeadsFound, &sum.Today.EmailsSent, &sum.Today.Posts,
		&sum.Today.Replies, &sum.Today.Positive, &sum.Positive30d)
	if err != nil {
		return fmt.Errorf("counting today's work: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(action = 'comment'), 0),
		COALESCE(SUM(action = 'connect'), 0),
		COALESCE(SUM(action = 'message'), 0)
		FROM send_ledger WHERE channel != 'email' AND post_target_id IS NULL AND confirmed_at >= ?`,
		since).Scan(&sum.SocialToday.Comments, &sum.SocialToday.Connects, &sum.SocialToday.Messages)
	if err != nil {
		return fmt.Errorf("counting today's browser work: %w", err)
	}
	sum.Today.EmailCapacity, _, err = s.guard.EffectiveCap(ctx, "email", "first_contact")
	return err
}

func (s *Service) fillNeedsYou(ctx context.Context, sum *fleetclient.Summary, now, dayStart time.Time) error {
	var err error
	if sum.NeedsYou.Approvals, sum.NeedsYou.Urgent, err = s.approvals.Counts(ctx); err != nil {
		return err
	}
	// A reply or spot check waits on the owner like Counts' items do:
	// pending, or snoozed until a time that has come.
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(kind = 'reply'), 0), COALESCE(SUM(kind = 'spot_check'), 0)
		FROM approval_items WHERE status = 'pending' OR (status = 'snoozed' AND snoozed_until <= ?)`,
		store.Ms(now)).Scan(&sum.NeedsYou.Replies, &sum.NeedsYou.SpotChecks)
	if err != nil {
		return fmt.Errorf("counting replies and spot checks to look at: %w", err)
	}
	offset := (int(dayStart.Weekday()) + 6) % 7
	curWeek := dayStart.AddDate(0, 0, -offset).Format(time.DateOnly)
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts WHERE status = 'draft' AND week_of >= ?`, curWeek).
		Scan(&sum.NeedsYou.Posts); err != nil {
		return fmt.Errorf("counting post drafts: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suggestions WHERE status = 'open'`).
		Scan(&sum.NeedsYou.Suggestions); err != nil {
		return fmt.Errorf("counting open suggestions: %w", err)
	}
	if sum.NeedsYou.Alerts, err = s.notify.UnreadCount(ctx); err != nil {
		return err
	}
	unresolved, err := s.guard.Unresolved(ctx)
	sum.NeedsYou.UnresolvedSends = len(unresolved)
	return err
}

func (s *Service) fillSpend(ctx context.Context, sum *fleetclient.Summary, now, dayStart time.Time) error {
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0)
		FROM llm_calls WHERE at >= ?`, store.Ms(dayStart)).Scan(&sum.TokensToday.In, &sum.TokensToday.Out)
	if err != nil {
		return fmt.Errorf("counting today's tokens: %w", err)
	}
	if sum.CostTodayMicros, err = llm.SpendSince(ctx, s.db, dayStart); err != nil {
		return err
	}
	if sum.Cost30dMicros, err = llm.SpendSince(ctx, s.db, now.AddDate(0, 0, -30)); err != nil {
		return err
	}
	sum.BudgetMicros, err = s.settings.DailyBudgetMicros(ctx)
	return err
}

func (s *Service) fillLeadSupply(ctx context.Context, sum *fleetclient.Summary, now, _ time.Time) error {
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM leads WHERE stage = 'qualified'
		AND NOT EXISTS (SELECT 1 FROM enrollments WHERE enrollments.lead_id = leads.id)`).
		Scan(&sum.LeadSupply.QualifiedWaiting)
	if err != nil {
		return fmt.Errorf("counting qualified leads: %w", err)
	}
	sum.LeadSupply.CapacityTomorrow, _, err = s.guard.EffectiveCapAt(ctx, "email", "first_contact",
		now.Add(24*time.Hour))
	return err
}

// fillSenders counts the pool's mailboxes: the paused ones, and the
// sendable ones by whether their own ramp still climbs. A mailbox not yet
// Ready is neither, and a removed one is no longer in the pool.
func (s *Service) fillSenders(ctx context.Context, sum *fleetclient.Summary, now, _ time.Time) error {
	all, err := s.pool.List(ctx)
	if err != nil {
		return err
	}
	for _, m := range all {
		if m.Status == "paused" {
			sum.Senders.Paused++
		}
	}
	sendable, err := s.pool.Sendable(ctx)
	if err != nil {
		return err
	}
	for _, m := range sendable {
		_, ramping, err := s.guard.MailboxCap(ctx, m.ID, "first_contact", now)
		if err != nil {
			return err
		}
		if ramping {
			sum.Senders.Ramping++
		} else {
			sum.Senders.Healthy++
		}
	}
	return nil
}

// fillSetup reports a model connection when a model is chosen for scoring
// and for drafting and the provider can be called: a key is kept, or the
// provider is not OpenRouter, as a model on the owner's own machine needs no
// key. It reports a sender when a mailbox in the pool has a password kept
// for its address.
func (s *Service) fillSetup(ctx context.Context, sum *fleetclient.Summary, _, _ time.Time) error {
	mailboxes, err := s.pool.List(ctx)
	if err != nil {
		return err
	}
	for _, m := range mailboxes {
		if s.secrets.Has(secrets.Name("mailbox:"+m.Address)) ||
			m.Address == s.file.EmailAddress && s.file.EmailAppPassword != "" {
			sum.Setup.Sender = true
		}
	}

	var baseURL string
	if err := s.settings.Get(ctx, "llm_base_url", &baseURL); err != nil {
		return err
	}
	u, err := url.Parse(baseURL)
	keyed := s.secrets.Has("model_key") || s.file.OpenRouterAPIKey != ""
	if !keyed && (err != nil || u.Hostname() == "openrouter.ai") {
		return nil
	}
	for _, task := range []string{"score", "draft"} {
		_, err := s.settings.ModelFor(ctx, task)
		if errors.Is(err, settings.ErrNoModel) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	sum.Setup.Model = true
	return nil
}

func (s *Service) fillStrategy(ctx context.Context, sum *fleetclient.Summary, _, _ time.Time) error {
	var approved int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(status = 'approved'), 0), COALESCE(SUM(status = 'proposed'), 0)
		FROM strategies`).Scan(&approved, &sum.Strategy.Waiting)
	if err != nil {
		return fmt.Errorf("counting strategies: %w", err)
	}
	sum.Strategy.Approved = approved > 0
	return nil
}
