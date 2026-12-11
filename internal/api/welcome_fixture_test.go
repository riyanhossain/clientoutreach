package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// welcomeFixture is the API over a real host and registry with no agent
// yet, fake mail servers each agent trusts, and a fake model provider.
type welcomeFixture struct {
	*fixture
	mail     *emailtest.Servers
	provider *fakeProvider
}

func newWelcomeFixture(t *testing.T) *welcomeFixture {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(t0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	mail := emailtest.NewServers(t)
	mailCfg := email.Config{OwnerName: mail.Config.OwnerName, RootCAs: mail.Config.RootCAs}
	h := host.New(host.Config{DataDir: dir}, reg, host.Deps{
		Local: fleetclient.LocalDeps{Registry: reg, Browsers: &fakeBrowsers{accounts: map[string][]fleetclient.Account{}}},
		Options: func(string) app.Options {
			cfg := mailCfg
			return app.Options{Email: &cfg, Notify: []notify.Option{notify.WithRunner(noDesktop)}}
		},
	}, clk)
	t.Cleanup(func() {
		agents, _ := reg.ListAgents(t.Context())
		for _, a := range agents {
			h.Stop(t.Context(), a.ID)
		}
	})
	f := &welcomeFixture{fixture: &fixture{t: t, dir: dir, clk: clk, reg: reg, host: h},
		mail: mail, provider: newFakeProvider(t)}
	f.h = New(Deps{Agents: h, Host: h, Registry: reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})
	return f
}

// send sends method to path with body as JSON.
func (f *welcomeFixture) send(method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		f.t.Fatalf("encoding %T: %v", body, err)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(b)))
	return rec
}

// job is a filled-in step 2 for the freelancer starting point.
func job(name string) map[string]any {
	return map[string]any{"start": "freelancer", "name": name, "goal": "book_calls",
		"answers":       []string{"Brand identities for clinics.", "Clinic owners.", "Austin, Texas.", "", ""},
		"identity_name": "Sam Example", "business_name": "Example Studio",
		"business_address": "1 Example Street, Austin, TX", "booking_url": "https://example.com/book",
		"budget": "$2.50", "countries": []string{"US"}}
}

// createJob posts step 2 and returns the new agent's ID.
func (f *welcomeFixture) createJob(j map[string]any) string {
	f.t.Helper()
	rec := f.send(http.MethodPost, "/api/welcome/2", j)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("POST /api/welcome/2 = %d %s, want 201", rec.Code, rec.Body)
	}
	var a agentJSON
	apitest.JSON(f.t, rec, &a)
	return a.ID
}

// welcome answers GET path as a step of the first run.
func (f *welcomeFixture) welcome(path string) welcomeView {
	f.t.Helper()
	var v welcomeView
	f.getJSON(path, &v)
	return v
}
