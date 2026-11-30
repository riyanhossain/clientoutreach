package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

const testFleetToken = "test-fleet-token"

// fleetAPI is the fleet's internal API in a test server. It accepts every
// suppression and records each with the bearer token it came with.
type fleetAPI struct {
	mu           sync.Mutex
	suppressions []fleetclient.Suppression
	tokens       []string
}

func newFleetAPI(t *testing.T) (*fleetAPI, string) {
	t.Helper()
	f := &fleetAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/suppressions" {
			http.NotFound(w, r)
			return
		}
		var s fleetclient.Suppression
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.suppressions = append(f.suppressions, s)
		f.tokens = append(f.tokens, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

// setFleetEnv sets the three variables that put a bot in a fleet.
func setFleetEnv(t *testing.T, url, token, slot string) {
	t.Helper()
	t.Setenv("OUTREACH_FLEET_URL", url)
	t.Setenv("OUTREACH_FLEET_TOKEN", token)
	t.Setenv("OUTREACH_BOT_SLOT", slot)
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

func buildApp(t *testing.T) *App {
	t.Helper()
	a, err := Build(t.Context(), testConfig(t), testOptions(clock.NewFake(t0)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestNoFleetConfiguredSchedulesNoSync(t *testing.T) {
	setFleetEnv(t, "", "", "")
	a := buildApp(t)

	if s, ok := fleetSchedule(t, a); ok {
		t.Errorf("fleet.sync is scheduled (%+v) for a bot outside a fleet", s)
	}
}

func TestFleetConfiguredSyncsAtStartAndEveryFiveMinutes(t *testing.T) {
	api, url := newFleetAPI(t)
	setFleetEnv(t, url, testFleetToken, "2")
	a := buildApp(t)
	_, err := a.DB().ExecContext(t.Context(), `INSERT INTO suppressions (kind, value, reason, created_at)
		VALUES ('email', 'info@example.com', 'stop', 0)`)
	if err != nil {
		t.Fatalf("adding a suppression: %v", err)
	}

	s, ok := fleetSchedule(t, a)

	if !ok || s.Kind != "fleet.sync" || s.Every != 5*time.Minute {
		t.Errorf("fleet.sync schedule = %+v (stored %v), want fleet.sync every 5m", s, ok)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	want := fleetclient.Suppression{Slot: 2, Kind: "email", Value: "info@example.com", Reason: "stop"}
	if len(api.suppressions) != 1 || api.suppressions[0] != want || api.tokens[0] != "Bearer "+testFleetToken {
		t.Errorf("the fleet received %+v with %q, want %+v with the token", api.suppressions, api.tokens, want)
	}
}

func TestFleetNeedsASlotAndAToken(t *testing.T) {
	cases := []struct{ name, token, slot string }{
		{"no slot", testFleetToken, ""},
		{"slot 0", testFleetToken, "0"},
		{"slot 6", testFleetToken, "6"},
		{"slot not a number", testFleetToken, "two"},
		{"no token", "", "1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setFleetEnv(t, "http://fleet.example.com:7870", c.token, c.slot)

			a, err := Build(t.Context(), testConfig(t), testOptions(clock.NewFake(t0)))

			if err == nil {
				a.Close()
				t.Fatal("Build succeeded, want an error: a bot in a fleet must never run without asking it")
			}
		})
	}
}

func TestFleetClientNilWhenStandalone(t *testing.T) {
	setFleetEnv(t, "", "", "")

	c, err := fleetClient()

	if c != nil || err != nil {
		t.Errorf("fleetClient() = %v, %v; want nil, nil for a bot outside a fleet", c, err)
	}
}
