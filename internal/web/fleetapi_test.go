package web_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/summary"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// fleetToken is the shared token in the fleet fixture.
const fleetToken = "example-fleet-token-0123456789"

// newFleetFixture returns an instance in a fleet: slot 2, with the shared
// token set and the target countries seeded.
func newFleetFixture(t *testing.T) fixture {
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
	log := actionlog.New(db, clk)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk)
	q := jobs.New(db, clk, log)
	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk, Guard: g,
		Approvals: approval.New(db, st, log, clk), Notifier: n, Version: "1.2.3",
		FleetToken: fleetToken, BotSlot: 2, Summary: summary.New(db, st, g, clk, config.Secrets{}, nil)}).Handler())
	t.Cleanup(srv.Close)
	return fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv}
}

// fleetCall sends what the fleet sends: no Origin or Referer, the given
// Authorization header when it is not empty, and a JSON body for a POST. A
// non-empty host replaces the request's Host header.
func (f fixture) fleetCall(t *testing.T, method, path, auth, host, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("building %s %s: %v", method, path, err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := f.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (f fixture) configure(t *testing.T, c fleetclient.Configure) *http.Response {
	t.Helper()
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("encoding Configure: %v", err)
	}
	return f.fleetCall(t, http.MethodPost, "/fleet/v1/configure", "Bearer "+fleetToken, "", string(body))
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}
	return string(b)
}

// fleetRoutes are every /fleet/v1/ call, each with a body it accepts.
var fleetRoutes = []struct{ method, path, body string }{
	{http.MethodGet, "/fleet/v1/summary", ""},
	{http.MethodPost, "/fleet/v1/configure", `{"Name":"Example bot","Goal":"book_calls","Countries":["US"]}`},
	{http.MethodPost, "/fleet/v1/pause", ""},
	{http.MethodPost, "/fleet/v1/resume", ""},
}

func TestFleetRoutesNeedToken(t *testing.T) {
	f := newFleetFixture(t)
	refused := map[string]string{
		"no token":           "",
		"wrong token":        "Bearer not-the-token",
		"token with a tail":  "Bearer " + fleetToken + "x",
		"token, not bearer":  fleetToken,
		"another scheme":     "Basic " + fleetToken,
		"bearer, empty":      "Bearer ",
		"bearer, lower case": "bearer not-the-token",
	}
	for _, r := range fleetRoutes {
		for name, auth := range refused {
			t.Run(r.path+" "+name, func(t *testing.T) {
				resp := f.fleetCall(t, r.method, r.path, auth, "", r.body)
				if resp.StatusCode != http.StatusUnauthorized {
					t.Errorf("status = %d, want 401", resp.StatusCode)
				}
				if body := readAll(t, resp); strings.Contains(body, fleetToken) {
					t.Errorf("the refusal echoes the token: %q", body)
				}
			})
		}
		t.Run(r.path+" right token", func(t *testing.T) {
			resp := f.fleetCall(t, r.method, r.path, "Bearer "+fleetToken, "", r.body)
			if resp.StatusCode/100 != 2 {
				t.Errorf("status = %d, want success; body %s", resp.StatusCode, readAll(t, resp))
			}
		})
	}
	if f.paused(t) {
		t.Error("a refused call changed the pause switch")
	}
}

func TestFleetRoutesAbsentWithoutConfiguredToken(t *testing.T) {
	f := newFixture(t) // a standalone instance: no fleet token
	for _, r := range fleetRoutes {
		for _, auth := range []string{"", "Bearer ", "Bearer " + fleetToken} {
			resp := f.fleetCall(t, r.method, r.path, auth, "", r.body)
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("%s %s with %q: status = %d, want 404", r.method, r.path, auth, resp.StatusCode)
			}
		}
	}
}

func TestFleetRoutesAnswerForContainerHost(t *testing.T) {
	f := newFleetFixture(t)

	summaryResp := f.fleetCall(t, http.MethodGet, "/fleet/v1/summary", "Bearer "+fleetToken, "bot-1:7878", "")
	pauseResp := f.fleetCall(t, http.MethodPost, "/fleet/v1/pause", "Bearer "+fleetToken, "bot-1:7878", "")
	page := f.fleetCall(t, http.MethodGet, "/", "Bearer "+fleetToken, "bot-1:7878", "")

	if summaryResp.StatusCode != http.StatusOK {
		t.Errorf("summary for Host bot-1:7878: status %d, want 200", summaryResp.StatusCode)
	}
	if pauseResp.StatusCode != http.StatusNoContent {
		t.Errorf("pause for Host bot-1:7878: status %d, want 204", pauseResp.StatusCode)
	}
	if page.StatusCode != http.StatusForbidden {
		t.Errorf("dashboard for Host bot-1:7878: status %d, want 403", page.StatusCode)
	}
}

func TestFleetSummaryCarriesSlotVersionAndBot(t *testing.T) {
	f := newFleetFixture(t)
	if err := f.settings.SetBot(t.Context(), "Dentists in Austin", "get_signups"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}

	resp := f.fleetCall(t, http.MethodGet, "/fleet/v1/summary", "Bearer "+fleetToken, "", "")
	var got fleetclient.Summary
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decoding the summary: %v", err)
	}

	if got.Slot != 2 || got.Version != "1.2.3" || got.Name != "Dentists in Austin" || got.Goal != "get_signups" ||
		got.State != "running" {
		t.Errorf("summary = slot %d, version %q, name %q, goal %q, state %q", got.Slot, got.Version, got.Name, got.Goal, got.State)
	}
}

func TestConfigureSetsNameGoalIdentityBudget(t *testing.T) {
	f := newFleetFixture(t)
	identity := settings.OwnerProfile{Name: "Example Owner", BusinessName: "Example Studio",
		BusinessAddress: "1 Example Street, Example City", Services: []string{"Websites"}}

	resp := f.configure(t, fleetclient.Configure{Name: "Dentists in Austin", Goal: "get_signups",
		Identity: identity, BudgetMicros: 2_500_000, Countries: []string{"US"}})

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", resp.StatusCode, readAll(t, resp))
	}
	ctx := t.Context()
	name, _ := f.settings.BotName(ctx)
	goal, _ := f.settings.BotGoal(ctx)
	profile, _ := f.settings.Profile(ctx)
	budget, _ := f.settings.DailyBudgetMicros(ctx)
	if name != "Dentists in Austin" || goal != "get_signups" || budget != 2_500_000 {
		t.Errorf("name %q, goal %q, budget %d", name, goal, budget)
	}
	if !reflect.DeepEqual(profile, identity) {
		t.Errorf("profile = %+v, want %+v", profile, identity)
	}
	var changes int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM actions WHERE type = ?`, actionlog.SettingsChanged).Scan(&changes); err != nil || changes == 0 {
		t.Errorf("settings.changed actions = %d, %v; want the change recorded", changes, err)
	}
}

func TestConfigureStoresBriefAndHint(t *testing.T) {
	f := newFleetFixture(t)
	brief := "What you do: Websites for dental clinics.\n\nNever say: Guaranteed rankings."
	hint := "Typical first channel: email to businesses with a visible need."

	resp := f.configure(t, fleetclient.Configure{Name: "Example bot", Goal: "book_calls", Countries: []string{"US"},
		Brief: brief, StartHint: hint})

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", resp.StatusCode, readAll(t, resp))
	}
	gotBrief, err := f.settings.BotBrief(t.Context())
	if err != nil || gotBrief != brief {
		t.Errorf("BotBrief = %q, %v; want %q", gotBrief, err, brief)
	}
	gotHint, err := f.settings.BotStartHint(t.Context())
	if err != nil || gotHint != hint {
		t.Errorf("BotStartHint = %q, %v; want %q", gotHint, err, hint)
	}
	rows, err := f.db.Query(`SELECT detail_json FROM actions WHERE type = ?`, actionlog.SettingsChanged)
	if err != nil {
		t.Fatalf("reading actions: %v", err)
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatalf("scanning an action: %v", err)
		}
		if strings.Contains(detail, "dental") || strings.Contains(detail, "visible need") {
			t.Errorf("an action carries the owner's words: %s", detail)
		}
		var d struct{ Key, By string }
		if err := json.Unmarshal([]byte(detail), &d); err != nil {
			t.Fatalf("decoding %s: %v", detail, err)
		}
		keys[d.Key+" by "+d.By] = true
	}
	if !keys["bot_brief by fleet"] || !keys["bot_start_hint by fleet"] {
		t.Errorf("settings.changed keys = %v, want bot_brief and bot_start_hint by fleet", keys)
	}
}

func TestConfigureNarrowsCountriesOnly(t *testing.T) {
	f := newFleetFixture(t)

	resp := f.configure(t, fleetclient.Configure{Name: "Example bot", Goal: "book_calls", Countries: []string{"US", "CA"}})

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", resp.StatusCode, readAll(t, resp))
	}
	countries, err := f.settings.Countries(t.Context())
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	want := map[string]settings.EmailMode{"US": "on", "CA": "published_only"}
	for _, c := range countries {
		if mode, listed := want[c.Code]; listed && c.EmailMode != mode {
			t.Errorf("listed %s: email mode %q, want it kept as %q", c.Code, c.EmailMode, mode)
		}
		if _, listed := want[c.Code]; !listed && (c.EmailMode != "off" || c.Note != "Not one of this bot's countries") {
			t.Errorf("unlisted %s: email mode %q, note %q; want off, not one of this bot's countries", c.Code, c.EmailMode, c.Note)
		}
	}
}

func TestConfigureRejectsUnknownGoal(t *testing.T) {
	f := newFleetFixture(t)

	resp := f.configure(t, fleetclient.Configure{Name: "Example bot", Goal: "sell_everything", BudgetMicros: 5,
		Countries: []string{"US"}, Brief: "What you do: Websites.", StartHint: "Typical first channel: email."})

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	f.checkUnconfigured(t)
}

func TestConfigureRejectsUnknownOrNoCountries(t *testing.T) {
	for name, countries := range map[string][]string{"unknown code": {"US", "ZZ"}, "empty list": {}} {
		t.Run(name, func(t *testing.T) {
			f := newFleetFixture(t)

			resp := f.configure(t, fleetclient.Configure{Name: "Example bot", Goal: "book_calls", BudgetMicros: 5,
				Countries: countries, Brief: "What you do: Websites.", StartHint: "Typical first channel: email."})

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", resp.StatusCode)
			}
			f.checkUnconfigured(t)
			if c, _, err := f.settings.Country(t.Context(), "IE"); err != nil || c.EmailMode != "on" {
				t.Errorf("IE after a refused configure: %+v, %v; want it untouched", c, err)
			}
		})
	}
}

// checkUnconfigured fails if a refused configure saved anything.
func (f fixture) checkUnconfigured(t *testing.T) {
	t.Helper()
	name, _ := f.settings.BotName(t.Context())
	budget, _ := f.settings.DailyBudgetMicros(t.Context())
	brief, _ := f.settings.BotBrief(t.Context())
	hint, _ := f.settings.BotStartHint(t.Context())
	if name != "" || budget != 1_000_000 || brief != "" || hint != "" {
		t.Errorf("after a refused configure: name %q, budget %d, brief %q, hint %q; want nothing saved", name, budget, brief, hint)
	}
}

func TestPauseAndResume(t *testing.T) {
	f := newFleetFixture(t)

	pause := f.fleetCall(t, http.MethodPost, "/fleet/v1/pause", "Bearer "+fleetToken, "", "")
	pausedAfterPause := f.paused(t)
	resume := f.fleetCall(t, http.MethodPost, "/fleet/v1/resume", "Bearer "+fleetToken, "", "")

	if pause.StatusCode != http.StatusNoContent || resume.StatusCode != http.StatusNoContent {
		t.Errorf("statuses = %d, %d; want 204, 204", pause.StatusCode, resume.StatusCode)
	}
	if !pausedAfterPause || f.paused(t) {
		t.Errorf("paused after pause = %v, after resume = %v; want true, false", pausedAfterPause, f.paused(t))
	}
}
