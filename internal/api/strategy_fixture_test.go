package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// strategyFixture is the API over agents A and B, where A's planning model
// answers with replies in turn. It reuses the approvals fixture's requests.
type strategyFixture struct {
	approvalsFixture
}

func newStrategyFixture(t *testing.T, replies ...string) strategyFixture {
	t.Helper()
	clk := clock.NewFake(approvalsT0)
	reg, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "registry.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	// Map searches answer 404 here, so nothing reaches the public map services.
	maps := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(maps.Close)
	agents := apitest.Agents{}
	for _, id := range []string{agentA, agentB} {
		model := llmtest.NewFake()
		if id == agentA {
			model = llmtest.NewFake(replies...)
		}
		dir := t.TempDir()
		a, err := app.Build(t.Context(), config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"),
			Registry:    fleetclient.Local(fleetclient.LocalDeps{Registry: reg}, id)},
			app.Options{Clock: clk, Model: model, NominatimURL: maps.URL, OverpassURL: maps.URL,
				Notify: []notify.Option{notify.WithRunner(func(string, ...string) error { return nil })}})
		if err != nil {
			t.Fatalf("building agent %s: %v", id, err)
		}
		t.Cleanup(func() { a.Close() })
		agents[id] = a
	}
	f := strategyFixture{approvalsFixture{t: t, clk: clk, svc: agents[agentA].Services(),
		h: New(Deps{Agents: agents, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})}}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := f.svc.Settings.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := f.svc.Settings.SetProfile(t.Context(), approvalsProfile); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	return f
}

// setBrief gives agent A a brief, which every strategy needs.
func (f strategyFixture) setBrief() {
	f.t.Helper()
	if err := f.svc.Settings.SetBotBrief(f.t.Context(), "Rebuild online booking for independent clinics."); err != nil {
		f.t.Fatalf("SetBotBrief: %v", err)
	}
}

// runJobs runs agent A's queued jobs, as the agent's runner would.
func (f strategyFixture) runJobs() {
	f.t.Helper()
	if _, err := f.svc.Jobs.RunOnce(f.t.Context()); err != nil {
		f.t.Fatalf("RunOnce: %v", err)
	}
}

// page reads agent A's Strategy screen.
func (f strategyFixture) page() strategyPage {
	f.t.Helper()
	var p strategyPage
	f.ok(f.do("GET", agentA, "/strategy", nil), &p)
	return p
}

// started reads the id a propose, dictate or edit answered with.
func (f strategyFixture) started(path string, body any) int64 {
	f.t.Helper()
	var got struct{ ID int64 }
	f.ok(f.do("POST", agentA, path, body), &got)
	return got.ID
}

// proposed proposes a version for agent A and lets the model write it.
func (f strategyFixture) proposed() int64 {
	f.t.Helper()
	id := f.started("/strategy/propose", nil)
	f.runJobs()
	return id
}

func (f strategyFixture) version(id int64) strategy.Version {
	f.t.Helper()
	v, err := f.svc.Strategy.Get(f.t.Context(), id)
	if err != nil {
		f.t.Fatalf("getting version %d: %v", id, err)
	}
	return v
}

// planReply is the planning model's answer with sec and the missing facts.
func planReply(t *testing.T, sec strategy.Section, missing ...string) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Sections []strategy.Section `json:"sections"`
		Missing  []string           `json:"missing"`
	}{[]strategy.Section{sec}, missing})
	if err != nil {
		t.Fatalf("encoding the reply: %v", err)
	}
	return string(b)
}

// clinicSection is a valid email section reaching who.
func clinicSection(who string) strategy.Section {
	return strategy.Section{
		Channel: "email",
		Who:     who,
		Where: strategy.Where{
			Places:     []osm.Area{{Country: "US", Name: "Austin, Texas"}},
			Categories: []string{"healthcare=dentist"},
			Pages:      []string{"https://clinics.example.com/directory"},
		},
		Evidence: campaign.EvidenceQuotes,
		Fit:      "Mentions phone-only booking.",
		Angles:   []string{"Quote their booking line."},
		Steps: []campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: "Quote one line and offer a walkthrough."},
			{StepNo: 2, OffsetDays: 4, Brief: "Offer the smaller fix."},
		},
		DailyVolume: 20,
		StopWhen:    "Any reply or bounce",
		Success:     "Positive replies per 100 contacted",
	}
}
