package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// suggestionsStart is Monday 30 Nov 2026 at 11:42 UTC, right after the
// full Monday-to-Sunday week of 23–29 Nov 2026.
var suggestionsStart = time.Date(2026, 11, 30, 11, 42, 0, 0, time.UTC)

type suggestionsFixture struct {
	fixture
	campaigns   *campaign.Service
	results     *results.Service
	experiments *experiment.Service
	improve     *improve.Service
	strategies  *strategy.Service
	approvals   *approval.Service
}

func newSuggestionsFixture(t *testing.T) *suggestionsFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(suggestionsStart)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{
		Timezone:  "UTC",
		StartHour: 9,
		EndHour:   17,
		Weekdays:  []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk)
	ld := leads.New(db, log, clk)
	cs := campaign.New(db, st, ld, g, log, clk)
	ap := approval.New(db, st, log, clk)
	res := results.New(db, st, clk)
	exp := experiment.New(db, res, log, clk)
	model := llmtest.NewFake()
	sv := strategy.New(db, st, model, cs, nil, q, log, clk)
	imp := improve.New(db, cs, res, sv, model, st, log, clk)

	q.Register("experiment.watch", exp.HandleWatch)
	q.Register("improve.weekly", imp.HandleWeekly(exp))

	srv := httptest.NewServer(web.New(web.Deps{
		DB:          db,
		Settings:    st,
		Log:         log,
		Jobs:        q,
		Clock:       clk,
		Leads:       ld,
		Guard:       g,
		Approvals:   ap,
		Notifier:    n,
		Messages:    message.New(db, clk),
		Campaigns:   cs,
		Strategy:    sv,
		Results:     res,
		Experiments: exp,
		Improve:     imp,
	}).Handler())
	t.Cleanup(srv.Close)

	return &suggestionsFixture{
		fixture:     fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		campaigns:   cs,
		results:     res,
		experiments: exp,
		improve:     imp,
		strategies:  sv,
		approvals:   ap,
	}
}

func (f *suggestionsFixture) saveCampaign(t *testing.T, name string, steps []campaign.Step, variants []campaign.Variant) (campaign.Campaign, []campaign.Step, []campaign.Variant) {
	t.Helper()
	if len(steps) == 0 {
		steps = []campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: "One specific problem found on their site and a short offer."},
			{StepNo: 2, OffsetDays: 4, Brief: "Follow up briefly on the first note."},
		}
	}
	saved, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name:      name,
		Segment:   "A",
		Source:    "manual",
		Channel:   "email",
		Countries: []string{"US"},
		DailyCap:  10,
		MinScore:  50,
		Status:    "active",
	}, steps, variants)
	if err != nil {
		t.Fatalf("saving campaign %q: %v", name, err)
	}
	got, gotSteps, gotVariants, err := f.campaigns.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatalf("getting campaign %q: %v", name, err)
	}
	return got, gotSteps, gotVariants
}

func (f *suggestionsFixture) postAction(t *testing.T, path string) string {
	t.Helper()
	resp := f.post(t, path, f.sameOrigin("/suggestions"), "")
	loc := redirectTo(t, resp)
	return f.get(t, loc)
}

func (f *suggestionsFixture) getStatus(t *testing.T, method, path string, header http.Header) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.srv.URL+path, nil)
	if err != nil {
		t.Fatalf("building %s %s: %v", method, path, err)
	}
	if header != nil {
		req.Header = header
	}
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s %s: %v", method, path, err)
	}
	return resp.StatusCode, string(body)
}

func (f *suggestionsFixture) writeRawReview(t *testing.T, rev improve.Review) int64 {
	t.Helper()
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = f.clk.Now()
	}
	raw, err := storeReviewJSON(rev)
	if err != nil {
		t.Fatalf("encoding review: %v", err)
	}
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO reviews (week_at, body_json, created_at) VALUES (?, ?, ?)`,
		store.Ms(rev.WeekAt), raw, store.Ms(rev.CreatedAt))
	if err != nil {
		t.Fatalf("inserting review: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading review id: %v", err)
	}
	return id
}

func (f *suggestionsFixture) setTrusted(t *testing.T, campaignID int64) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), `UPDATE campaigns SET trust = 'trusted', trust_since_at = ? WHERE id = ?`,
		store.Ms(f.clk.Now().AddDate(0, 0, -5)), campaignID); err != nil {
		t.Fatalf("setting campaign %d trusted: %v", campaignID, err)
	}
}

func (f *suggestionsFixture) campaignTrustLevel(t *testing.T, campaignID int64) string {
	t.Helper()
	level, _, err := f.approvals.Trust(t.Context(), campaignID)
	if err != nil {
		t.Fatalf("reading trust of campaign %d: %v", campaignID, err)
	}
	return level
}

func stringsJoinCheck(t *testing.T, haystack string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(haystack, want) {
			t.Errorf("missing %q in:\n%s", want, haystack)
		}
	}
}
