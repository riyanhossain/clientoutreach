package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// t0 is Thursday 10 December 2026 at 11:44 UTC; every agent's day follows UTC.
var t0 = time.Date(2026, time.December, 10, 11, 44, 0, 0, time.UTC)

// fixture is the API over a real host and registry in a temporary data
// directory. Its agents reach no network: the model is a fake, desktop
// notifications are dropped, and the browser service has nothing to lease.
type fixture struct {
	t    *testing.T
	dir  string
	clk  *clock.Fake
	reg  *fleet.Store
	host *host.Host
	h    http.Handler
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(t0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	browsers := fleetapp.New(fleetapp.Config{}, reg, clk, &http.Client{})
	h := host.New(host.Config{DataDir: dir}, reg, host.Deps{
		Local: fleetclient.LocalDeps{Registry: reg, Browsers: browsers},
		Options: func(string) app.Options {
			return app.Options{Model: llmtest.NewFake(),
				Notify: []notify.Option{notify.WithRunner(func(string, ...string) error { return nil })}}
		},
	}, clk)
	t.Cleanup(func() {
		agents, _ := reg.ListAgents(t.Context())
		for _, a := range agents {
			h.Stop(t.Context(), a.ID)
		}
	})
	f := &fixture{t: t, dir: dir, clk: clk, reg: reg, host: h}
	f.h = New(Deps{Agents: h, Host: h, Registry: reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})
	return f
}

// create adds a running agent through the host, its day in UTC.
func (f *fixture) create(name string) fleet.Agent {
	f.t.Helper()
	a, err := f.host.Create(f.t.Context(), name, "book_calls")
	if err != nil {
		f.t.Fatalf("creating agent %q: %v", name, err)
	}
	err = f.svc(a.ID).Settings.Set(f.t.Context(), "working_hours", settings.WorkingHours{Timezone: "UTC",
		StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday,
			time.Thursday, time.Friday}})
	if err != nil {
		f.t.Fatalf("setting agent %q's working hours: %v", name, err)
	}
	return a
}

func (f *fixture) svc(id string) app.Services {
	f.t.Helper()
	a, ok := f.host.Agent(id)
	if !ok {
		f.t.Fatalf("agent %s is not running", id)
	}
	return a.Services()
}

// do sends a request to the API and returns its answer.
func (f *fixture) do(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// getJSON GETs path, expects 200, and decodes the answer into v.
func (f *fixture) getJSON(path string, v any) {
	f.t.Helper()
	rec := f.do(http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body)
	}
	apitest.JSON(f.t, rec, v)
}

// exec runs a statement in agent id's own database.
func (f *fixture) exec(id, query string, args ...any) int64 {
	f.t.Helper()
	res, err := f.svc(id).DB.Exec(query, args...)
	if err != nil {
		f.t.Fatalf("seeding agent %s: %v\n%s", id, err, query)
	}
	n, err := res.LastInsertId()
	if err != nil {
		f.t.Fatalf("seeding agent %s: %v", id, err)
	}
	return n
}

// lead adds a qualified lead to agent id.
func (f *fixture) lead(id, name string) int64 {
	f.t.Helper()
	return f.exec(id, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, 'https://example.com', ?, 'US', 'Austin',
		'A', 'qualified', '', 'manual', ?, ?, ?)`, name, strings.ToLower(strings.ReplaceAll(name, " ", ""))+".example.com",
		name, store.Ms(t0.Add(-48*time.Hour)), store.Ms(t0.Add(-48*time.Hour)))
}

// message adds a message to lead in agent id and returns its id.
func (f *fixture) message(id string, lead int64, direction, status, class string, step int, at time.Time) int64 {
	f.t.Helper()
	return f.exec(id, `INSERT INTO messages (lead_id, channel, direction, step_no, to_addr, from_addr, subject, body,
		status, external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at, sent_at)
		VALUES (?, 'email', ?, ?, 'info@example.com', 'owner@example.org', 'Hello', 'A message body', ?, '', '', '', 0,
		'', ?, ?, ?)`, lead, direction, step, status, class, store.Ms(at), store.Ms(at))
}

// send records an email to lead confirmed at at.
func (f *fixture) send(id string, lead int64, at time.Time) {
	f.t.Helper()
	msg := f.message(id, lead, "out", "sent", "", 1, at)
	f.exec(id, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at, external_id,
		fail_reason) VALUES (?, 'email', 'first_contact', 'info@example.com', ?, ?, '', '')`,
		msg, store.Ms(at), store.Ms(at))
}

// item adds a pending approval item of kind for lead.
func (f *fixture) item(id string, lead int64, kind string) {
	f.t.Helper()
	f.exec(id, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
		VALUES (?, ?, 0, 'pending', '', ?)`, kind, lead, store.Ms(t0.Add(-time.Hour)))
}

// strategy adds a strategy version in status.
func (f *fixture) strategy(id string, version int, status string) {
	f.t.Helper()
	var decided any
	if status == "approved" {
		decided = store.Ms(t0.Add(-time.Hour))
	}
	f.exec(id, `INSERT INTO strategies (version, status, origin, dictated_text, sections_json, missing_json,
		fail_reason, created_at, decided_at) VALUES (?, ?, 'bot', '', '[]', '[]', '', ?, ?)`,
		version, status, store.Ms(t0.Add(-time.Hour)), decided)
}

// spend records a model call costing micros today.
func (f *fixture) spend(id string, micros int64) {
	f.t.Helper()
	f.exec(id, `INSERT INTO llm_calls (at, task, model, prompt_id, prompt_version, input_tokens, output_tokens,
		cost_micros, duration_ms, status, error) VALUES (?, 'score', 'example/model', 'score', 1, 10, 10, ?, 0, 'ok', '')`,
		store.Ms(t0.Add(-time.Hour)), micros)
}

// flight puts lead name in an active sequence whose first email went out
// yesterday, and returns the lead.
func (f *fixture) flight(id, name string) int64 {
	f.t.Helper()
	campaign := f.exec(id, `INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, 'A', 'osm', '{}', 'email', '[]', 5, 50, 'active', 0)`,
		"Campaign for "+name)
	variant := f.exec(id, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'A', '', 1)`, campaign)
	lead := f.lead(id, name)
	f.exec(id, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at)
		VALUES (?, ?, ?, 'active', '', 0, 0)`, lead, campaign, variant)
	f.message(id, lead, "out", "sent", "", 1, t0.Add(-24*time.Hour))
	return lead
}
