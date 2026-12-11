package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const (
	costsTestAgentA = "ag_aaaaaaaaaaaa"
	costsTestAgentB = "ag_bbbbbbbbbbbb"
)

var costsTestNow = time.Date(2026, 11, 16, 11, 42, 0, 0, time.UTC)

type costsTestFleet struct{}

func (costsTestFleet) Check(context.Context, fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}
func (costsTestFleet) Suppress(context.Context, fleetclient.Suppression) error { return nil }
func (costsTestFleet) Claim(context.Context, fleetclient.Claim) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}
func (costsTestFleet) PauseServer(context.Context, fleetclient.ServerPause) error  { return nil }
func (costsTestFleet) ResumeServer(context.Context, fleetclient.ServerPause) error { return nil }
func (costsTestFleet) Lease(context.Context) (fleetclient.Lease, error) {
	return fleetclient.Lease{}, nil
}
func (costsTestFleet) Release(context.Context, string) error { return nil }
func (costsTestFleet) Act(context.Context, fleetclient.Act) (fleetclient.ActResult, error) {
	return fleetclient.ActResult{}, nil
}
func (costsTestFleet) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, nil
}
func (costsTestFleet) Accounts(context.Context) ([]fleetclient.Account, error) {
	return nil, nil
}

func buildCostsTestAgent(t *testing.T, id string) *app.App {
	t.Helper()
	dir := t.TempDir()
	a, err := app.Build(t.Context(), config.Config{
		DataDir: dir, DBPath: filepath.Join(dir, "agent.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"), Registry: costsTestFleet{},
	}, app.Options{Clock: clock.NewFake(costsTestNow)})
	if err != nil {
		t.Fatalf("building agent %s: %v", id, err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("closing agent %s: %v", id, err)
		}
	})
	return a
}

func costsTestHandler(agents apitest.Agents) http.Handler {
	return New(Deps{Agents: agents, Gate: pass, Auth: fakeAuth{}, UI: testUI})
}

func costsTestRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	h.ServeHTTP(rec, req)
	return rec
}

func TestCostsSumsAsToday(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	svc := a.Services()
	if err := svc.Settings.Set(t.Context(), "working_hours", settings.WorkingHours{
		Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{time.Monday},
	}); err != nil {
		t.Fatalf("setting UTC working hours: %v", err)
	}
	for _, call := range []struct {
		at    time.Time
		task  string
		model string
		cost  int64
	}{
		{costsTestNow.Add(-time.Hour), "draft", "example/writer", 100_000},
		{costsTestNow.Add(-2 * time.Hour), "score", "example/sorter", 40_000},
		{costsTestNow.Add(-24 * time.Hour), "draft", "example/writer", 500_000},
	} {
		if _, err := a.DB().ExecContext(t.Context(), `INSERT INTO llm_calls
			(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens, cost_micros, duration_ms, status, error)
			VALUES (?, ?, ?, '', 0, 0, 0, ?, 0, 'ok', '')`,
			call.at.UnixMilli(), call.task, call.model, call.cost); err != nil {
			t.Fatalf("inserting model call: %v", err)
		}
	}

	rec := costsTestRequest(costsTestHandler(apitest.Agents{costsTestAgentA: a}), http.MethodGet,
		"/api/agents/"+costsTestAgentA+"/costs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET costs = %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		TodayMicros    int64 `json:"today_micros"`
		BudgetMicros   int64 `json:"budget_micros"`
		Spent30dMicros int64 `json:"spent_30d_micros"`
		Calls          int   `json:"calls"`
		Tasks          []struct {
			Task       string `json:"task"`
			Calls      int    `json:"calls"`
			CostMicros int64  `json:"cost_micros"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding costs: %v", err)
	}
	if got.TodayMicros != 140_000 || got.BudgetMicros != 1_000_000 ||
		got.Spent30dMicros != 640_000 || got.Calls != 3 {
		t.Errorf("cost totals = %+v, want today 140000, budget 1000000, 30 days 640000, 3 calls", got)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].Task != "draft" || got.Tasks[0].Calls != 2 || got.Tasks[0].CostMicros != 600_000 {
		t.Errorf("task totals = %+v, want draft 2 calls / 600000 micros first", got.Tasks)
	}
}

func TestCostsAndSystemReturnEmptyCollectionsAsArrays(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	h := costsTestHandler(apitest.Agents{costsTestAgentA: a})
	type response struct {
		Tasks     []json.RawMessage `json:"tasks"`
		Models    []json.RawMessage `json:"models"`
		Schedules []json.RawMessage `json:"schedules"`
		Failures  []json.RawMessage `json:"failures"`
		Gaps      []json.RawMessage `json:"gaps"`
		Days      []struct {
			Spans []json.RawMessage `json:"spans"`
		} `json:"days"`
	}
	for _, path := range []string{"costs", "system"} {
		rec := costsTestRequest(h, http.MethodGet, "/api/agents/"+costsTestAgentA+"/"+path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body)
		}
		var got response
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decoding %s: %v", path, err)
		}
		if path == "costs" && (got.Tasks == nil || got.Models == nil) {
			t.Errorf("%s task/model collections = %v/%v, want arrays", path, got.Tasks, got.Models)
		}
		if path == "system" {
			if got.Schedules == nil || got.Failures == nil || got.Gaps == nil {
				t.Errorf("%s collections = %+v, want arrays", path, got)
			}
			for i, day := range got.Days {
				if day.Spans == nil {
					t.Errorf("%s day %d spans = nil, want array", path, i)
				}
			}
		}
	}
}

func TestCountryChangeAsToday(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	h := costsTestHandler(apitest.Agents{costsTestAgentA: a})

	rec := costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentA+"/settings/countries/DE",
		`{"email_mode":"published_only","note":"Example regulator guidance"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH country = %d: %s", rec.Code, rec.Body)
	}
	country, ok, err := a.Services().Settings.Country(t.Context(), "DE")
	if err != nil || !ok {
		t.Fatalf("reading DE: found=%v err=%v", ok, err)
	}
	if country.EmailMode != "published_only" || country.Note != "Example regulator guidance" || country.VerifiedAt.IsZero() {
		t.Errorf("DE = %+v, want published_only with evidence and verified time", country)
	}

	rec = costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentA+"/settings/countries/GB",
		`{"email_mode":"on"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("PATCH country without evidence = %d, want 422: %s", rec.Code, rec.Body)
	}
}

func TestNoRouteTurnsOffAGuardrail(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	h := costsTestHandler(apitest.Agents{costsTestAgentA: a})
	svc := a.Services()

	for _, tc := range []struct{ path, body string }{
		{"/api/agents/" + costsTestAgentA + "/settings", `{"auto_mode":{"email/first_contact":true}}`},
		{"/api/agents/" + costsTestAgentA + "/settings", `{"opt_out_line":""}`},
		{"/api/agents/" + costsTestAgentA + "/settings", `{"stop_on_challenge":false}`},
	} {
		rec := costsTestRequest(h, http.MethodPatch, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PATCH %s with %s = %d, want 400", tc.path, tc.body, rec.Code)
		}
	}
	if enabled, err := svc.Settings.AutoMode(t.Context(), "email", "first_contact"); err != nil || enabled {
		t.Errorf("email first-contact auto mode = %v, %v; want false", enabled, err)
	}

	rec := costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentA+"/settings/countries/GB",
		`{"email_mode":"on"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("turning on an unchecked country = %d, want 422", rec.Code)
	}
}

func TestSettingsCapsUpdateOnlyExistingPairs(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	h := costsTestHandler(apitest.Agents{costsTestAgentA: a})
	svc := a.Services()
	var before []settings.Cap
	if err := svc.Settings.Get(t.Context(), "caps", &before); err != nil {
		t.Fatal(err)
	}

	rec := costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentA+"/settings",
		`{"caps":[{"channel":"email","action":"first_contact","per_day":0}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH caps to zero = %d: %s", rec.Code, rec.Body)
	}
	var after []settings.Cap
	if err := svc.Settings.Get(t.Context(), "caps", &after); err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("caps count = %d, want unchanged count %d", len(after), len(before))
	}
	foundFirstContact := false
	for i := range before {
		want := before[i].PerDay
		if before[i].Channel == "email" && before[i].Action == "first_contact" {
			want = 0
			foundFirstContact = true
		}
		if after[i].Channel != before[i].Channel || after[i].Action != before[i].Action || after[i].PerDay != want {
			t.Errorf("cap[%d] = %+v, want same pair with per_day %d", i, after[i], want)
		}
	}
	if !foundFirstContact {
		t.Fatal("default caps do not contain email/first_contact")
	}

	for _, body := range []string{
		`{"caps":[{"channel":"email","action":"unconfigured","per_day":12}]}`,
		`{"caps":[{"channel":"email","action":"first_contact","per_day":-1}]}`,
	} {
		rec = costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentA+"/settings", body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("PATCH caps %s = %d, want 422", body, rec.Code)
		}
	}
	var unchanged []settings.Cap
	if err := svc.Settings.Get(t.Context(), "caps", &unchanged); err != nil {
		t.Fatal(err)
	}
	for i := range after {
		if unchanged[i] != after[i] {
			t.Errorf("cap[%d] after invalid updates = %+v, want %+v", i, unchanged[i], after[i])
		}
	}
}

func buildAgentIsolationTest(t *testing.T) (*app.App, *app.App, http.Handler) {
	t.Helper()
	a := buildCostsTestAgent(t, costsTestAgentA)
	b := buildCostsTestAgent(t, costsTestAgentB)
	agents := apitest.Agents{costsTestAgentA: a, costsTestAgentB: b}
	if err := a.Services().Settings.SetProfile(t.Context(), settings.OwnerProfile{Name: "agent-a-profile-marker"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Services().Settings.Set(t.Context(), "llm_models", map[string]string{"draft": "agent-a-settings-marker"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB().ExecContext(t.Context(), `UPDATE countries SET note = 'agent-a-countries-marker' WHERE code = 'US'`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB().ExecContext(t.Context(), `INSERT INTO llm_calls
		(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens, cost_micros, duration_ms, status, error)
		VALUES (?, 'draft', 'example/writer', '', 0, 0, 0, 123456, 0, 'ok', '')`, costsTestNow.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Services().Log.Record(t.Context(), actionlog.Entry{
		At: costsTestNow, Type: actionlog.JobFailed, Reason: "agent-a-system-marker",
		Detail: map[string]any{"kind": "sitecheck.run", "job_id": int64(1)},
	}); err != nil {
		t.Fatal(err)
	}
	return a, b, costsTestHandler(agents)
}

func TestAgentReadsKeepAgentsApart(t *testing.T) {
	_, _, h := buildAgentIsolationTest(t)
	for _, route := range []struct{ path, marker string }{
		{"costs", "123456"},
		{"system", "agent-a-system-marker"},
		{"settings", "agent-a-settings-marker"},
		{"settings/profile", "agent-a-profile-marker"},
		{"settings/countries", "agent-a-countries-marker"},
	} {
		apitest.CrossAgent(t, h, "/api/agents/{id}/"+route.path, costsTestAgentA, costsTestAgentB, route.marker)
	}
}

func TestAgentWritesKeepAgentsApart(t *testing.T) {
	a, b, h := buildAgentIsolationTest(t)
	for _, update := range []struct{ path, body string }{
		{"settings", `{"llm_models":{"draft":"example/agent-b-writer"}}`},
		{"settings/profile", `{"name":"agent-b-profile-marker","services":[]}`},
		{"settings/countries/US", `{"email_mode":"published_only","note":"Example official guidance"}`},
	} {
		rec := costsTestRequest(h, http.MethodPatch, "/api/agents/"+costsTestAgentB+"/"+update.path, update.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH agent B %s = %d: %s", update.path, rec.Code, rec.Body)
		}
	}

	var agentBModels map[string]string
	if err := b.Services().Settings.Get(t.Context(), "llm_models", &agentBModels); err != nil {
		t.Fatal(err)
	}
	if agentBModels["draft"] != "example/agent-b-writer" {
		t.Errorf("agent B draft model = %q, want its new setting", agentBModels["draft"])
	}
	var agentAModels map[string]string
	if err := a.Services().Settings.Get(t.Context(), "llm_models", &agentAModels); err != nil {
		t.Fatal(err)
	}
	if agentAModels["draft"] != "agent-a-settings-marker" {
		t.Errorf("agent A draft model = %q, want its marker", agentAModels["draft"])
	}
	agentAProfile, err := a.Services().Settings.Profile(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if agentAProfile.Name != "agent-a-profile-marker" {
		t.Errorf("agent A profile name = %q, want its marker", agentAProfile.Name)
	}
	agentACountry, ok, err := a.Services().Settings.Country(t.Context(), "US")
	if err != nil || !ok {
		t.Fatalf("reading agent A US country: found=%v err=%v", ok, err)
	}
	if agentACountry.Note != "agent-a-countries-marker" {
		t.Errorf("agent A US country note = %q, want its marker", agentACountry.Note)
	}
}
