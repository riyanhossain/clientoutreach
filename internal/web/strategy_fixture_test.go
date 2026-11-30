package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

type fakeAreaResolver struct{}

func (fakeAreaResolver) ResolveArea(_ context.Context, name, country string) (osm.Area, error) {
	return osm.Area{Name: name, Country: country, OSMAreaID: austinAreaID}, nil
}

type strategyFixture struct {
	fixture
	strategy  *strategy.Service
	campaigns *campaign.Service
	model     *llmtest.Fake
	ownerKey  string
}

func newStrategyFixture(t *testing.T, webSearch bool, ownerKey string, replies ...string) strategyFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := st.Set(t.Context(), "llm_models", map[string]string{"plan": "example/planner"}); err != nil {
		t.Fatalf("setting plan model: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk)
	ld := leads.New(db, log, clk)
	cs := campaign.New(db, st, ld, g, log, clk)
	model := llmtest.NewFake(replies...)

	var opts []strategy.Option
	if webSearch {
		opts = append(opts, strategy.WithWebSearch())
	}
	strat := strategy.New(db, st, model, cs, fakeAreaResolver{}, q, log, clk, opts...)
	q.Register("strategy.write", strat.HandleWrite)
	q.Register("strategy.apply", strat.HandleApply)

	srv := httptest.NewServer(web.New(web.Deps{
		DB:        db,
		Settings:  st,
		Log:       log,
		Jobs:      q,
		Clock:     clk,
		Leads:     ld,
		Guard:     g,
		Approvals: approval.New(db, st, log, clk),
		Campaigns: cs,
		Messages:  message.New(db, clk),
		Model:     model,
		Strategy:  strat,
		OwnerKey:  ownerKey,
	}).Handler())
	t.Cleanup(srv.Close)

	return strategyFixture{
		fixture:   fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		strategy:  strat,
		campaigns: cs,
		model:     model,
		ownerKey:  ownerKey,
	}
}

func strategyReplyJSON(t *testing.T, sec strategy.Section, missing ...string) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Sections []strategy.Section `json:"sections"`
		Missing  []string           `json:"missing"`
	}{Sections: []strategy.Section{sec}, Missing: missing})
	if err != nil {
		t.Fatalf("encoding strategy reply: %v", err)
	}
	return string(b)
}

func sampleSection(phrases ...string) strategy.Section {
	return strategy.Section{
		Channel: "email",
		Who:     "Owner-run dental and physiotherapy practices in Austin",
		Where: strategy.Where{
			Places:     []osm.Area{{Country: "US", Name: "Austin, Texas"}},
			Categories: []string{"healthcare=dentist", "healthcare=physiotherapist"},
			Phrases:    phrases,
			Pages:      []string{"https://austinclinics.example/directory"},
		},
		Evidence: campaign.EvidenceQuotes,
		Fit:      "Mentions phone-only booking or manual appointment requests.",
		Angles:   []string{"Open with the booking line quoted from their contact page."},
		Steps: []campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: "Quote one line from their site and offer a short walkthrough."},
			{StepNo: 2, OffsetDays: 4, Brief: "Offer the smaller booking-page fix."},
		},
		DailyVolume: 20,
		StopWhen:    "Any reply, a stop request, or a bounce",
		Success:     "Positive replies per 100 practices contacted",
	}
}

func (f strategyFixture) postFrom(t *testing.T, path, fromPath string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin(fromPath)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if f.ownerKey != "" {
		req.AddCookie(&http.Cookie{Name: web.OwnerCookie, Value: f.ownerKey})
	}
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}
