package posts_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

type planEnv struct {
	*env
	llm      *llmtest.Fake
	notify   *notify.Notifier
	queue    *jobs.Queue
	planner  *posts.Planner
	leadsSvc *leads.Service
}

func newPlanEnv(t *testing.T, at time.Time, replies ...string) *planEnv {
	t.Helper()
	e := newEnv(t)
	e.clock = clock.NewFake(at)
	e.log = actionlog.New(e.db, e.clock)
	e.posts = posts.New(e.db, e.settings, e.log, e.clock)
	model := llmtest.NewFake(replies...)
	notifier := notify.New(e.db, e.clock, notify.WithRunner(func(string, ...string) error { return nil }))
	queue := jobs.New(e.db, e.clock, e.log)
	planner := posts.NewPlanner(e.posts, model, e.settings, notifier, e.log, e.clock)
	queue.Register("posts.plan", func(ctx context.Context, _ json.RawMessage) error {
		return planner.Plan(ctx)
	})
	return &planEnv{
		env:      e,
		llm:      model,
		notify:   notifier,
		queue:    queue,
		planner:  planner,
		leadsSvc: leads.New(e.db, e.log, e.clock),
	}
}

func batchJSON(t *testing.T, bodies ...string) string {
	t.Helper()
	type item struct {
		Body    string   `json:"body"`
		Missing []string `json:"missing"`
	}
	payload := struct {
		Posts []item `json:"posts"`
	}{Posts: make([]item, len(bodies))}
	for i, b := range bodies {
		payload.Posts[i] = item{Body: b, Missing: []string{}}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshaling batch reply: %v", err)
	}
	return string(raw)
}

func TestPlanDraftsTheComingWeekOnce(t *testing.T) {
	// Thursday 2026-12-10 17:30 UTC: after working hours so only 1 working day
	// (Friday) is left in 2026-12-07, and still 4 days before Monday 2026-12-14.
	thuEvening := time.Date(2026, 12, 10, 17, 30, 0, 0, time.UTC)
	pe := newPlanEnv(t, thuEvening, batchJSON(t,
		"First post for next week.",
		"Second post for next week.",
		"Third post for next week.",
	))

	// Before the 3-day window (Thursday evening): nothing drafted yet.
	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Thursday evening: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 0 {
		t.Fatalf("model calls before 3-day window = %d, want 0", n)
	}

	// Friday 2026-12-11 09:00 UTC: 3 days before Monday 2026-12-14.
	pe.clock.Advance(15*time.Hour + 30*time.Minute)
	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Friday: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 1 {
		t.Fatalf("model calls on Friday = %d, want 1", n)
	}
	nextPosts, err := pe.posts.Week(t.Context(), "2026-12-14")
	if err != nil {
		t.Fatalf("Week(2026-12-14): %v", err)
	}
	if len(nextPosts) != 3 {
		t.Fatalf("len(Week(2026-12-14)) = %d, want 3", len(nextPosts))
	}
	for i, p := range nextPosts {
		if p.Status != "draft" || p.PromptID != "post_batch" || p.PromptVersion != 1 || p.Model != "llmtest/fake" {
			t.Errorf("post %d = %+v, want draft from post_batch v1 llmtest/fake", i, p)
		}
		if !slices.Equal(p.Networks, []string{"bluesky", "mastodon"}) {
			t.Errorf("post %d networks = %v, want [bluesky mastodon]", i, p.Networks)
		}
	}

	// Saturday and Sunday runs must NOT draft the coming week again.
	pe.clock.Advance(24 * time.Hour)
	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Saturday: %v", err)
	}
	pe.clock.Advance(24 * time.Hour)
	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Sunday: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 1 {
		t.Errorf("total model calls after Saturday and Sunday = %d, want 1", n)
	}
}

func TestPlanDraftsThisWeekWhenTwoWorkingDaysAreLeft(t *testing.T) {
	// Thursday 2026-12-10 09:00 UTC: Thursday and Friday are left (2 working days).
	thuMorning := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	pe := newPlanEnv(t, thuMorning, batchJSON(t,
		"Thursday post.",
		"Second post.",
		"Friday post.",
	))

	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Thursday morning: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 1 {
		t.Fatalf("model calls on Thursday morning = %d, want 1", n)
	}
	thisWeek, err := pe.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week(2026-12-07): %v", err)
	}
	if len(thisWeek) != 3 {
		t.Fatalf("len(Week(2026-12-07)) = %d, want 3", len(thisWeek))
	}
	// Scheduled only on remaining working days (Thu Dec 10 and Fri Dec 11), never Mon-Wed.
	for i, p := range thisWeek {
		day := p.ScheduledAt.UTC().Format(time.DateOnly)
		if day != "2026-12-10" && day != "2026-12-11" {
			t.Errorf("post %d scheduled on %s, want 2026-12-10 or 2026-12-11", i, day)
		}
	}

	// Second call when this week already has posts does nothing.
	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("second Plan: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 1 {
		t.Errorf("model calls after second Plan = %d, want 1", n)
	}

	// Friday 2026-12-11 09:00 UTC in a fresh env: only 1 working day left in
	// 2026-12-07, so current week is NOT drafted (only coming week 2026-12-14 is).
	friMorning := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	peFri := newPlanEnv(t, friMorning, batchJSON(t, "Next 1.", "Next 2.", "Next 3."))
	if err := peFri.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan on Friday morning: %v", err)
	}
	curOnFri, err := peFri.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week(2026-12-07) on Friday: %v", err)
	}
	if len(curOnFri) != 0 {
		t.Errorf("current week posts drafted on Friday = %d, want 0", len(curOnFri))
	}
	nextOnFri, err := peFri.posts.Week(t.Context(), "2026-12-14")
	if err != nil {
		t.Fatalf("Week(2026-12-14) on Friday: %v", err)
	}
	if len(nextOnFri) != 3 {
		t.Errorf("coming week posts drafted on Friday = %d, want 3", len(nextOnFri))
	}
}

func TestPlanSpreadsPostsOverWorkingDays(t *testing.T) {
	// Monday 2026-12-07 08:00 EST (13:00 UTC) with America/New_York working hours 09:00-17:00 Mon-Fri.
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	monNY := time.Date(2026, 12, 7, 8, 0, 0, 0, ny)
	pe := newPlanEnv(t, monNY.UTC(), batchJSON(t, "Post one.", "Post two.", "Post three."))
	pe.setWorkingHours(t, "America/New_York")

	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got, err := pe.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(Week) = %d, want 3", len(got))
	}

	// 3 posts across Mon-Fri should land on Mon, Wed, Fri at 13:00 EST (middle of 09:00-17:00).
	wantTimes := []time.Time{
		time.Date(2026, 12, 7, 13, 0, 0, 0, ny),
		time.Date(2026, 12, 9, 13, 0, 0, 0, ny),
		time.Date(2026, 12, 11, 13, 0, 0, 0, ny),
	}
	for i, want := range wantTimes {
		if !got[i].ScheduledAt.Equal(want) {
			t.Errorf("post %d ScheduledAt = %v (%v), want %v", i, got[i].ScheduledAt.In(ny), got[i].ScheduledAt, want)
		}
	}

	// Custom weekdays (Tue/Thu) with odd working-hour span (09:00-16:00 -> 12:30)
	// and more posts than working days (3 posts over 2 days).
	peCustom := newPlanEnv(t, baseTime, batchJSON(t, "A.", "B.", "C."))
	if err := peCustom.settings.Set(t.Context(), "working_hours", settings.WorkingHours{
		Timezone:  "UTC",
		StartHour: 9,
		EndHour:   16,
		Weekdays:  []time.Weekday{time.Tuesday, time.Thursday},
	}); err != nil {
		t.Fatalf("setting custom working_hours: %v", err)
	}
	if err := peCustom.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan custom working_hours: %v", err)
	}
	gotCustom, err := peCustom.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week custom: %v", err)
	}
	wantCustom := []time.Time{
		time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC),
	}
	if len(gotCustom) != len(wantCustom) {
		t.Fatalf("len(custom Week) = %d, want %d", len(gotCustom), len(wantCustom))
	}
	for i, want := range wantCustom {
		if !gotCustom[i].ScheduledAt.Equal(want) {
			t.Errorf("custom post %d ScheduledAt = %v, want %v", i, gotCustom[i].ScheduledAt, want)
		}
	}
}

func TestNothingPlannedWithoutNetworks(t *testing.T) {
	// 1. Empty publish_networks plans nothing and makes no model call,
	//    while still expiring ended weeks.
	pe := newPlanEnv(t, baseTime)
	oldPost, _ := pe.insertOne(t, "2026-11-30", draftPost("Last week's draft.", time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC), "bluesky"))
	if err := pe.settings.SetPublishNetworks(t.Context(), nil); err != nil {
		t.Fatalf("SetPublishNetworks(nil): %v", err)
	}

	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan without networks: %v", err)
	}
	if n := len(pe.llm.Requests()); n != 0 {
		t.Errorf("model calls without networks = %d, want 0", n)
	}
	if cur, err := pe.posts.Week(t.Context(), "2026-12-07"); err != nil || len(cur) != 0 {
		t.Errorf("current week posts = %d (err=%v), want 0", len(cur), err)
	}
	expired, _, err := pe.posts.Get(t.Context(), oldPost.ID)
	if err != nil {
		t.Fatalf("Get expired post: %v", err)
	}
	if expired.Status != "cancelled" {
		t.Errorf("old week post status = %q, want cancelled (ExpireWeeks runs first)", expired.Status)
	}

	// 2. posts_per_week = 0 plans nothing and makes no model call.
	peZero := newPlanEnv(t, baseTime)
	if err := peZero.settings.SetPostsPerWeek(t.Context(), 0); err != nil {
		t.Fatalf("SetPostsPerWeek(0): %v", err)
	}
	if err := peZero.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan with posts_per_week=0: %v", err)
	}
	if n := len(peZero.llm.Requests()); n != 0 {
		t.Errorf("model calls with posts_per_week=0 = %d, want 0", n)
	}
}

func TestSpentBudgetWaitsWithoutAlert(t *testing.T) {
	pe := newPlanEnv(t, baseTime, batchJSON(t, "After budget reset 1.", "After budget reset 2.", "After budget reset 3."))
	pe.llm.FailNext(llm.ErrBudgetExceeded)

	err := pe.planner.Plan(t.Context())
	if !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("Plan err = %v, want ErrBudgetExceeded", err)
	}
	if got, err := pe.posts.Week(t.Context(), "2026-12-07"); err != nil || len(got) != 0 {
		t.Errorf("posts inserted on budget error = %d (err=%v), want 0", len(got), err)
	}
	alerts, err := pe.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("notify.List: %v", err)
	}
	if len(alerts) != 0 {
		t.Errorf("alerts on budget error = %d, want 0", len(alerts))
	}

	// Via the job queue, a spent budget retries instead of dying and succeeds once budget is available.
	pe.llm.FailNext(llm.ErrBudgetExceeded)
	if _, err := pe.queue.Enqueue(t.Context(), "posts.plan", nil); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("first RunOnce = (%d, %v), want (1, nil)", n, err)
	}
	pe.clock.Advance(2 * time.Minute)
	if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("second RunOnce = (%d, %v), want (1, nil)", n, err)
	}
	got, err := pe.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week after budget recovery: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("posts after budget recovery = %d, want 3", len(got))
	}
}

func TestTransientMalformedReplySucceedsOnRetryWithoutAlert(t *testing.T) {
	pe := newPlanEnv(t, baseTime,
		"not json",
		batchJSON(t, "Recovered post 1.", "Recovered post 2.", "Recovered post 3."),
	)
	if _, err := pe.queue.Enqueue(t.Context(), "posts.plan", nil); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("first RunOnce = (%d, %v), want (1, nil)", n, err)
	}
	pe.clock.Advance(2 * time.Minute)
	if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
		t.Fatalf("second RunOnce = (%d, %v), want (1, nil)", n, err)
	}

	got, err := pe.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("posts after recovery = %d, want 3", len(got))
	}
	alerts, err := pe.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("notify.List: %v", err)
	}
	if len(alerts) != 0 {
		t.Errorf("alerts after successful retry = %d, want 0", len(alerts))
	}
}
