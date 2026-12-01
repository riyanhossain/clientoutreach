package posts_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/sources/posts"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

type fakeSearcher struct {
	name    string
	phrases []string
	fn      func(ctx context.Context, phrase string) ([]fleetclient.ReadItem, error)
}

func (f *fakeSearcher) Name() string { return f.name }

func (f *fakeSearcher) Search(ctx context.Context, phrase string) ([]fleetclient.ReadItem, error) {
	f.phrases = append(f.phrases, phrase)
	return f.fn(ctx, phrase)
}

type env struct {
	db        *sql.DB
	clock     *clock.Fake
	log       *actionlog.Log
	queue     *jobs.Queue
	leads     *leads.Service
	signals   *signals.Store
	campaigns *campaign.Service
	searcher  *fakeSearcher
	source    *posts.Source
}

func newEnv(t *testing.T, fn func(context.Context, string) ([]fleetclient.ReadItem, error)) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	if err := st.Set(t.Context(), "working_hours", settings.WorkingHours{
		Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	l := actionlog.New(db, c)
	q := jobs.New(db, c, l)
	ld := leads.New(db, l, c)
	sg := signals.New(db, l, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, l, n, c)
	cs := campaign.New(db, st, ld, g, l, c)
	sr := &fakeSearcher{name: "linkedin", fn: fn}
	src := posts.New(ld, sg, cs, q, l, c, sr)
	q.Register("source.posts.search", src.HandleSearch)
	return env{db: db, clock: c, log: l, queue: q, leads: ld, signals: sg, campaigns: cs, searcher: sr, source: src}
}

func (e env) postsCampaign(t *testing.T, name string, phrases ...string) campaign.Campaign {
	t.Helper()
	cfg, err := json.Marshal(map[string][]string{"phrases": phrases})
	if err != nil {
		t.Fatalf("marshalling phrases: %v", err)
	}
	c, err := e.campaigns.Save(t.Context(), campaign.Campaign{
		Name: name, Segment: "B", Source: "posts", Channel: "linkedin",
		SourceConfig: cfg, DailyCap: 10, Status: "active",
	}, nil, nil)
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	return c
}

func payloadOf(t *testing.T, campaignID int64, phrase string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]any{"campaign_id": campaignID, "phrase": phrase})
	if err != nil {
		t.Fatalf("marshalling payload: %v", err)
	}
	return b
}
