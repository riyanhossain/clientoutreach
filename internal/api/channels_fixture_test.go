package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// Made-up secrets the tests look for in everything the slice answers or logs.
const (
	knownKey      = "sk-or-known-key-5551234"
	knownPassword = "known-mailbox-password-5559876"
	knownToken    = "postiz-known-token-5554321"
)

// noDesktop stands in for osascript so tests never post a real notification.
func noDesktop(string, ...string) error { return nil }

// fakeBrowsers is the browser service. An agent named in accounts has an
// environment holding those accounts; any other agent uses none.
type fakeBrowsers struct {
	mu       sync.Mutex
	accounts map[string][]fleetclient.Account
}

func (b *fakeBrowsers) set(agentID string, accounts ...fleetclient.Account) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.accounts[agentID] = accounts
}

func (b *fakeBrowsers) Accounts(_ context.Context, agentID string) ([]fleetclient.Account, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	accounts, ok := b.accounts[agentID]
	if !ok {
		return nil, fleetclient.ErrNoEnvironment
	}
	return accounts, nil
}

func (b *fakeBrowsers) Lease(context.Context, string) (fleetclient.Lease, error) {
	return fleetclient.Lease{}, fleetclient.ErrNoEnvironment
}

func (b *fakeBrowsers) Release(context.Context, string, string) error { return nil }

func (b *fakeBrowsers) Act(context.Context, fleetclient.Act) (fleetclient.ActResult, error) {
	return fleetclient.ActResult{}, fleetclient.ErrNoEnvironment
}

func (b *fakeBrowsers) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, fleetclient.ErrNoEnvironment
}

// fakeProvider stands in for a model provider. When it refuses, it echoes
// the key it was sent, as a careless provider might.
type fakeProvider struct {
	srv    *httptest.Server
	mu     sync.Mutex
	status int
	auth   []string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	p := &fakeProvider{status: http.StatusOK}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		p.mu.Lock()
		p.auth = append(p.auth, auth)
		status := p.status
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != http.StatusOK {
			fmt.Fprintf(w, `{"error":{"code":%d,"message":"refused %s"}}`, status, strings.TrimPrefix(auth, "Bearer "))
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeProvider) url() string { return p.srv.URL + "/v1" }

func (p *fakeProvider) refuse(status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = status
}

// seen is the Authorization header of every request so far.
func (p *fakeProvider) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.auth...)
}

// channelsFixture is the API over two running agents, A and B, on one host,
// with fake mail servers, a fake publisher and a fake model provider. Each
// agent's model client is the real one, so a test with no key typed goes
// through its ProbeKept; tests only ever point it at the fake provider.
type channelsFixture struct {
	t        *testing.T
	h        http.Handler
	host     *host.Host
	a, b     string
	clk      *clock.Fake
	browsers *fakeBrowsers
	mail     *emailtest.Servers
	postiz   *postiztest.Server
	provider *fakeProvider
	dns      *senderDNS
}

func newChannelsFixture(t *testing.T) *channelsFixture {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(t0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	f := &channelsFixture{t: t, clk: clk, browsers: &fakeBrowsers{accounts: map[string][]fleetclient.Account{}},
		mail: emailtest.NewServers(t), postiz: postiztest.New(t), provider: newFakeProvider(t), dns: &senderDNS{}}
	// No address, so no agent adopts a mailbox, but each trusts the fake servers.
	mailCfg := email.Config{OwnerName: f.mail.Config.OwnerName, RootCAs: f.mail.Config.RootCAs}
	f.host = host.New(host.Config{DataDir: dir, PostizAPI: f.postiz.URL}, reg, host.Deps{
		Local: fleetclient.LocalDeps{Registry: reg, Browsers: f.browsers},
		Options: func(string) app.Options {
			cfg := mailCfg
			return app.Options{Email: &cfg, Notify: []notify.Option{notify.WithRunner(noDesktop)},
				Resolver: f.dns, CompanyDomain: "company.example"}
		},
	}, clk)
	f.a, f.b = f.create("Web clients, Austin"), f.create("Clinics, Leeds")
	f.h = New(Deps{Agents: f.host, Registry: reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})
	return f
}

// create starts an agent working 09:00 to 17:00 UTC, with a model for each
// of two jobs.
func (f *channelsFixture) create(name string) string {
	f.t.Helper()
	a, err := f.host.Create(f.t.Context(), name, "book_calls")
	if err != nil {
		f.t.Fatalf("creating agent %q: %v", name, err)
	}
	f.t.Cleanup(func() { _ = f.host.Stop(context.Background(), a.ID) })
	f.set(a.ID, "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{1, 2, 3, 4, 5}})
	f.set(a.ID, "llm_models", map[string]string{"score": "example/score", "draft": "example/draft"})
	return a.ID
}

func (f *channelsFixture) svc(id string) app.Services {
	f.t.Helper()
	a, ok := f.host.Agent(id)
	if !ok {
		f.t.Fatalf("agent %s is not running", id)
	}
	return a.Services()
}

func (f *channelsFixture) set(id, key string, value any) {
	f.t.Helper()
	if err := f.svc(id).Settings.Set(f.t.Context(), key, value); err != nil {
		f.t.Fatalf("setting %s: %v", key, err)
	}
}

// do sends method to agent id's route path with body as JSON.
func (f *channelsFixture) do(method, id, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var in io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			f.t.Fatalf("encoding %T: %v", body, err)
		}
		in = bytes.NewReader(b)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(method, "/api/agents/"+id+path, in))
	return rec
}

// post sends a POST that answers a test result, and fails the test on any
// other answer.
func (f *channelsFixture) post(id, path string, body any) testResult {
	f.t.Helper()
	rec := f.do(http.MethodPost, id, path, body)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("POST %s = %d %s, want 200", path, rec.Code, rec.Body)
	}
	var res testResult
	apitest.JSON(f.t, rec, &res)
	return res
}

// get answers agent id's route path, decoded into v.
func (f *channelsFixture) get(id, path string, v any) {
	f.t.Helper()
	rec := f.do(http.MethodGet, id, path, nil)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET %s = %d %s, want 200", path, rec.Code, rec.Body)
	}
	apitest.JSON(f.t, rec, v)
}
