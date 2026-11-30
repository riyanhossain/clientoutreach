package posts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const (
	// minCurrentWeekDays is the fewest remaining working days in the current
	// week for which the planner still drafts a batch for this week.
	minCurrentWeekDays = 2
	// comingWeekLeadDays is how many days before next Monday the planner starts
	// drafting the coming week.
	comingWeekLeadDays = 3
	// maxMalformedAttempts is how many consecutive malformed, empty or refused
	// replies for one week happen before the planner raises one needs_review
	// alert and stops retrying that job.
	maxMalformedAttempts = 2
)

// Planner drafts weekly batches of social posts from the bot's identity.
type Planner struct {
	posts    *Service
	model    llm.Client
	settings *settings.Store
	notify   *notify.Notifier
	log      *actionlog.Log
	clock    clock.Clock

	mu        sync.Mutex
	malformed map[string]int // consecutive malformed replies keyed by week_of
}

// NewPlanner returns a Planner for the posts.plan job.
func NewPlanner(s *Service, m llm.Client, st *settings.Store, n *notify.Notifier, l *actionlog.Log, c clock.Clock) *Planner {
	return &Planner{
		posts:     s,
		model:     m,
		settings:  st,
		notify:    n,
		log:       l,
		clock:     c,
		malformed: map[string]int{},
	}
}

// Plan expires ended weeks, then drafts the current week when it has no posts
// and at least two working days are left, and the coming week from three days
// before it starts. Nothing is planned when publish_networks is empty or
// posts_per_week is 0.
func (p *Planner) Plan(ctx context.Context) error {
	if _, err := p.posts.ExpireWeeks(ctx); err != nil {
		return fmt.Errorf("expiring ended weeks: %w", err)
	}
	networks, err := p.settings.PublishNetworks(ctx)
	if err != nil {
		return fmt.Errorf("reading publish networks: %w", err)
	}
	perWeek, err := p.settings.PostsPerWeek(ctx)
	if err != nil {
		return fmt.Errorf("reading posts per week: %w", err)
	}
	if len(networks) == 0 || perWeek <= 0 {
		return nil
	}
	wh, err := p.settings.WorkingHours(ctx)
	if err != nil {
		return fmt.Errorf("reading working hours: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return fmt.Errorf("loading working hours timezone: %w", err)
	}
	now := p.clock.Now().In(loc)
	curWeek, err := p.posts.WeekOf(ctx, now)
	if err != nil {
		return fmt.Errorf("computing current week: %w", err)
	}
	curMonday, err := parseWeekMonday(curWeek, loc)
	if err != nil {
		return fmt.Errorf("parsing current week %q: %w", curWeek, err)
	}

	if left := remainingWorkingDays(curMonday, wh, now); len(left) >= minCurrentWeekDays {
		if err := p.planWeek(ctx, curWeek, left, wh, networks, perWeek); err != nil {
			return err
		}
	}

	nextMonday := time.Date(curMonday.Year(), curMonday.Month(), curMonday.Day()+7, 0, 0, 0, 0, loc)
	startWindow := time.Date(nextMonday.Year(), nextMonday.Month(), nextMonday.Day()-comingWeekLeadDays, 0, 0, 0, 0, loc)
	if !now.Before(startWindow) {
		nextWeek := nextMonday.Format(time.DateOnly)
		nextDays := workingDaysOfWeek(nextMonday, wh)
		if err := p.planWeek(ctx, nextWeek, nextDays, wh, networks, perWeek); err != nil {
			return err
		}
	}
	return nil
}

func (p *Planner) planWeek(ctx context.Context, weekOf string, days []time.Time, wh settings.WorkingHours, networks []string, count int) error {
	if len(days) == 0 {
		return nil
	}
	existing, err := p.posts.Week(ctx, weekOf)
	if err != nil {
		return fmt.Errorf("checking week %s: %w", weekOf, err)
	}
	if len(existing) > 0 {
		return nil
	}

	profile, err := p.settings.Profile(ctx)
	if err != nil {
		return fmt.Errorf("reading owner profile: %w", err)
	}
	drafted, model, err := p.requestBatch(ctx, weekOf, profile, networks, count)
	if err != nil {
		return err
	}

	times := spreadTimes(days, wh, len(drafted))
	batch := make([]Post, len(drafted))
	for i, d := range drafted {
		if problems := Validate(d.Body, networks, profile); len(problems) > 0 {
			slog.WarnContext(ctx, "drafted post has validation problems",
				"week_of", weekOf, "post_index", i, "problems", len(problems))
		}
		batch[i] = Post{
			Body:          d.Body,
			ScheduledAt:   times[i],
			Networks:      slices.Clone(networks),
			Missing:       d.Missing,
			PromptID:      batchPromptID,
			PromptVersion: batchPromptVersion,
			Model:         model,
		}
	}
	return p.posts.InsertDrafts(ctx, weekOf, batch)
}

func (p *Planner) requestBatch(ctx context.Context, weekOf string, profile settings.OwnerProfile, networks []string, count int) ([]draftedPost, string, error) {
	botName, err := p.settings.BotName(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("reading bot name: %w", err)
	}
	botGoal, err := p.settings.BotGoal(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("reading bot goal: %w", err)
	}
	user, err := buildBatchUserMessage(botName, botGoal, profile, networks, count)
	if err != nil {
		return nil, "", err
	}
	resp, err := p.model.Complete(ctx, llm.Request{
		Task:          "draft",
		PromptID:      batchPromptID,
		PromptVersion: batchPromptVersion,
		System:        batchSystemPrompt,
		User:          user,
		JSON:          true,
		MaxTokens:     maxReplyTokens,
	})
	if err != nil {
		if errors.Is(err, llm.ErrEmptyReply) || errors.Is(err, llm.ErrBadJSON) {
			return nil, "", p.handleMalformed(ctx, weekOf, resp.Model, err)
		}
		return nil, "", fmt.Errorf("drafting posts for week %s: %w", weekOf, err)
	}
	drafted, err := parseBatchReply(resp.Text, count)
	if err != nil {
		return nil, "", p.handleMalformed(ctx, weekOf, resp.Model, err)
	}
	p.clearMalformed(weekOf)
	return drafted, resp.Model, nil
}

func (p *Planner) handleMalformed(ctx context.Context, weekOf, model string, cause error) error {
	err := fmt.Errorf("drafting posts for week %s: %w", weekOf, cause)
	p.mu.Lock()
	p.malformed[weekOf]++
	attempts := p.malformed[weekOf]
	if attempts >= maxMalformedAttempts {
		delete(p.malformed, weekOf)
	}
	p.mu.Unlock()

	if attempts < maxMalformedAttempts {
		return err
	}
	if p.log != nil {
		if _, logErr := p.log.Record(ctx, actionlog.Entry{
			Type:          actionlog.DraftEscalated,
			PromptID:      batchPromptID,
			PromptVersion: batchPromptVersion,
			Model:         model,
			Result:        actionlog.ResultFailed,
			Reason:        "malformed_reply",
			Detail:        map[string]any{"week_of": weekOf},
		}); logErr != nil {
			return fmt.Errorf("recording post batch escalation for %s: %w", weekOf, logErr)
		}
	}
	if p.notify != nil {
		title := "Could not draft posts for week of " + weekOf
		body := "The model returned an unusable reply, so no posts were drafted. Check your model settings before the next run."
		if alertErr := p.notify.Alert(ctx, notify.KindNeedsReview, title, body, 0); alertErr != nil {
			return fmt.Errorf("alerting on malformed post batch for %s: %w", weekOf, alertErr)
		}
	}
	return jobs.Permanent(err)
}

func (p *Planner) clearMalformed(weekOf string) {
	p.mu.Lock()
	delete(p.malformed, weekOf)
	p.mu.Unlock()
}

func parseWeekMonday(weekOf string, loc *time.Location) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, weekOf)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc), nil
}

func workingDaysOfWeek(monday time.Time, wh settings.WorkingHours) []time.Time {
	loc := monday.Location()
	var days []time.Time
	for offset := range 7 {
		d := time.Date(monday.Year(), monday.Month(), monday.Day()+offset, 0, 0, 0, 0, loc)
		if slices.Contains(wh.Weekdays, d.Weekday()) {
			days = append(days, d)
		}
	}
	return days
}

func remainingWorkingDays(monday time.Time, wh settings.WorkingHours, now time.Time) []time.Time {
	loc := monday.Location()
	var left []time.Time
	for _, d := range workingDaysOfWeek(monday, wh) {
		end := time.Date(d.Year(), d.Month(), d.Day(), wh.EndHour, 0, 0, 0, loc)
		if now.Before(end) {
			left = append(left, d)
		}
	}
	return left
}

func spreadTimes(days []time.Time, wh settings.WorkingHours, count int) []time.Time {
	if count <= 0 || len(days) == 0 {
		return nil
	}
	midMinutes := (wh.StartHour + wh.EndHour) * 30
	midHour, midMin := midMinutes/60, midMinutes%60
	times := make([]time.Time, count)
	d := len(days)
	for i := range count {
		var idx int
		switch {
		case count == 1:
			idx = 0
		case count <= d:
			idx = i * (d - 1) / (count - 1)
		default:
			idx = i * d / count
		}
		day := days[idx]
		times[i] = time.Date(day.Year(), day.Month(), day.Day(), midHour, midMin, 0, 0, day.Location())
	}
	return times
}
