package posts_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type env struct {
	db       *sql.DB
	clock    *clock.Fake
	log      *actionlog.Log
	settings *settings.Store
	posts    *posts.Service
}

// baseTime is Monday 2026-12-07 12:00 UTC.
var baseTime = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(baseTime)
	l := actionlog.New(db, c)
	st := settings.New(db)
	e := &env{
		db:       db,
		clock:    c,
		log:      l,
		settings: st,
		posts:    posts.New(db, st, l, c),
	}
	e.setWorkingHours(t, "UTC")
	e.setProfile(t, sampleProfile())
	if err := st.SetPublishNetworks(t.Context(), []string{"bluesky", "mastodon"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	return e
}

func (e *env) setWorkingHours(t *testing.T, tz string) {
	t.Helper()
	wh := settings.WorkingHours{
		Timezone:  tz,
		StartHour: 9,
		EndHour:   17,
		Weekdays:  []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}
	if err := e.settings.Set(t.Context(), "working_hours", wh); err != nil {
		t.Fatalf("setting working_hours: %v", err)
	}
}

func (e *env) setProfile(t *testing.T, p settings.OwnerProfile) {
	t.Helper()
	if err := e.settings.SetProfile(t.Context(), p); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
}

func sampleProfile() settings.OwnerProfile {
	return settings.OwnerProfile{
		Name:       "Alex Example",
		BookingURL: "https://cal.example.org/alex",
		Portfolio: []settings.PortfolioItem{
			{Title: "Clinic redesign", URL: "https://www.work.example.net/clinic"},
		},
	}
}

func draftPost(body string, scheduledAt time.Time, networks ...string) posts.Post {
	return posts.Post{
		Body:          body,
		ScheduledAt:   scheduledAt,
		Networks:      networks,
		PromptID:      "post_batch",
		PromptVersion: 1,
		Model:         "example/model",
	}
}

func (e *env) insertOne(t *testing.T, weekOf string, p posts.Post) (posts.Post, []posts.Target) {
	t.Helper()
	if err := e.posts.InsertDrafts(t.Context(), weekOf, []posts.Post{p}); err != nil {
		t.Fatalf("InsertDrafts: %v", err)
	}
	all, err := e.posts.Week(t.Context(), weekOf)
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	last := all[len(all)-1]
	got, targets, err := e.posts.Get(t.Context(), last.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return got, targets
}

func (e *env) actions(t *testing.T, types ...string) []actionlog.Entry {
	t.Helper()
	got, err := e.log.List(t.Context(), actionlog.Filter{Types: types})
	if err != nil {
		t.Fatalf("actionlog.List: %v", err)
	}
	return got
}
