package app

import (
	"context"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

const testAgentID = "ag_testagent234"

// fakeRegistry is the registry and the browser service in-process. It allows
// every send, keeps every suppression and records the browser calls.
type fakeRegistry struct {
	suppressions []fleetclient.Suppression
	browserCalls []string
}

func (f *fakeRegistry) Check(context.Context, fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (f *fakeRegistry) Suppress(_ context.Context, s fleetclient.Suppression) (bool, error) {
	f.suppressions = append(f.suppressions, s)
	return true, nil
}

func (f *fakeRegistry) Claim(context.Context, fleetclient.Claim) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (f *fakeRegistry) PauseServer(context.Context, fleetclient.ServerPause) error  { return nil }
func (f *fakeRegistry) ResumeServer(context.Context, fleetclient.ServerPause) error { return nil }

func (f *fakeRegistry) Lease(_ context.Context, agentID string) (fleetclient.Lease, error) {
	f.browserCalls = append(f.browserCalls, "lease")
	return fleetclient.Lease{AgentID: agentID, ID: "lease-1", ExpiresAt: t0.Add(2 * time.Minute)}, nil
}

func (f *fakeRegistry) Release(context.Context, string, string) error {
	f.browserCalls = append(f.browserCalls, "release")
	return nil
}

func (f *fakeRegistry) Act(context.Context, fleetclient.Act) (fleetclient.ActResult, error) {
	return fleetclient.ActResult{}, nil
}

func (f *fakeRegistry) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	f.browserCalls = append(f.browserCalls, "read")
	return []fleetclient.ReadItem{{
		Kind: "post", URL: "https://www.linkedin.com/feed/update/urn:li:activity:901",
		AuthorName: "Taylor Example", AuthorHandle: "in/taylor-example",
		Text: "Looking for an engineer.", ExternalID: "urn:li:activity:901", At: t0,
	}}, nil
}

func (f *fakeRegistry) Accounts(context.Context, string) ([]fleetclient.Account, error) {
	return nil, nil
}

// withRegistry is cfg for agent testAgentID, whose registry is f in-process.
func withRegistry(cfg config.Config, f *fakeRegistry) config.Config {
	cfg.AgentID = testAgentID
	cfg.Registry = fleetclient.Local(fleetclient.LocalDeps{Registry: f, Browsers: f}, testAgentID)
	return cfg
}

// fleetSchedule runs a's queue once and returns the stored fleet.sync
// schedule, if there is one.
func fleetSchedule(t *testing.T, a *App) (jobs.ScheduleInfo, bool) {
	t.Helper()
	if _, err := a.Jobs().RunOnce(t.Context()); err != nil {
		t.Fatalf("running the queue: %v", err)
	}
	st, err := a.Jobs().Stats(t.Context())
	if err != nil {
		t.Fatalf("reading queue stats: %v", err)
	}
	for _, s := range st.Schedules {
		if s.Name == "fleet.sync" {
			return s, true
		}
	}
	return jobs.ScheduleInfo{}, false
}

func buildWith(t *testing.T, cfg config.Config) *App {
	t.Helper()
	a, err := Build(t.Context(), cfg, testOptions(clock.NewFake(t0)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestNoRegistrySchedulesNoSync(t *testing.T) {
	a := buildWith(t, testConfig(t))

	if s, ok := fleetSchedule(t, a); ok {
		t.Errorf("fleet.sync is scheduled (%+v) for an agent without a registry", s)
	}
}

func TestRegistrySyncsAtStartAndEveryFiveMinutesAsItsAgent(t *testing.T) {
	f := &fakeRegistry{}
	a := buildWith(t, withRegistry(testConfig(t), f))
	_, err := a.DB().ExecContext(t.Context(), `INSERT INTO suppressions (kind, value, reason, created_at)
		VALUES ('email', 'info@example.com', 'stop', 0)`)
	if err != nil {
		t.Fatalf("adding a suppression: %v", err)
	}

	s, ok := fleetSchedule(t, a)

	if !ok || s.Kind != "fleet.sync" || s.Every != 5*time.Minute {
		t.Errorf("fleet.sync schedule = %+v (stored %v), want fleet.sync every 5m", s, ok)
	}
	want := fleetclient.Suppression{AgentID: testAgentID, Kind: "email", Value: "info@example.com", Reason: "stop"}
	if len(f.suppressions) != 1 || f.suppressions[0] != want {
		t.Errorf("the registry received %+v, want %+v", f.suppressions, want)
	}
}

func TestNoRegistryBuildsNoBrowserChannel(t *testing.T) {
	a := buildWith(t, testConfig(t))

	if a.linkedin != nil {
		t.Fatalf("an agent without a registry built browser channel %+v, want nil", a.linkedin)
	}
	if _, err := a.Jobs().Enqueue(t.Context(), "source.posts.search", map[string]any{"campaign_id": 1, "phrase": "need a site"}); err != nil {
		t.Fatalf("enqueueing source.posts.search: %v", err)
	}
	if _, err := a.Jobs().RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	var status, lastErr string
	if err := a.DB().QueryRowContext(t.Context(),
		`SELECT status, last_error FROM jobs WHERE kind = 'source.posts.search'`).Scan(&status, &lastErr); err != nil {
		t.Fatalf("reading source.posts.search job: %v", err)
	}
	if status != "dead" || lastErr != "no handler" {
		t.Errorf("source.posts.search job = status %q err %q, want dead with no handler", status, lastErr)
	}
}

func TestRegistryBuildsLinkedInChannelAndPostsSource(t *testing.T) {
	f := &fakeRegistry{}
	a := buildWith(t, withRegistry(testConfig(t), f))
	if a.linkedin == nil || a.linkedin.Name() != "linkedin" {
		t.Fatalf("linkedin channel = %v, want linkedin", a.linkedin)
	}

	// Insert an active LinkedIn posts campaign and a local suppression so both
	// campaign.source -> source.posts.search and fleet.sync run against the
	// fake registry through the one client.
	if _, err := a.DB().ExecContext(t.Context(), `INSERT INTO campaigns
		(name, segment, source, source_config_json, channel, countries_json, daily_cap, min_score, status, created_at)
		VALUES ('LinkedIn', 'A', 'posts', '{"phrases":["engineer"]}', 'linkedin', '[]', 10, 0, 'active', 0)`); err != nil {
		t.Fatalf("inserting campaign: %v", err)
	}
	if _, err := a.DB().ExecContext(t.Context(), `INSERT INTO suppressions (kind, value, reason, created_at)
		VALUES ('email', 'info@example.com', 'stop', 0)`); err != nil {
		t.Fatalf("inserting suppression: %v", err)
	}
	if _, err := a.Jobs().RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	if len(f.suppressions) != 1 {
		t.Errorf("suppressions sent to the registry = %d, want 1", len(f.suppressions))
	}
	if len(f.browserCalls) != 3 || f.browserCalls[0] != "lease" || f.browserCalls[1] != "read" || f.browserCalls[2] != "release" {
		t.Errorf("browser calls = %v, want [lease read release]", f.browserCalls)
	}
	var signalCount int
	if err := a.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM signals WHERE kind = 'intent_post'`).Scan(&signalCount); err != nil {
		t.Fatalf("counting signals: %v", err)
	}
	if signalCount != 1 {
		t.Errorf("intent_post signals = %d, want 1", signalCount)
	}
}
