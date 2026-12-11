package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/websocket"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// testViewKeys are the browsers' view keys; none may ever reach a response.
var testViewKeys = [5]string{"view-key-one-1f8a", "view-key-two-2b9c", "view-key-three-3c0d",
	"view-key-four-4d1e", "view-key-five-5e2f"}

// envFixture is the API with the browser environments: one fleet service,
// shared by the agents and the API as in outreach serve, over a fake Docker
// engine, a fake LinkedIn and a fake remote view.
type envFixture struct {
	*fixture
	deps    Deps
	network *fakeNetwork
	view    *fakeView
}

func newEnvFixture(t *testing.T) *envFixture {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(t0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	engine := httptest.NewServer(&fakeEngine{states: map[string]string{}})
	t.Cleanup(engine.Close)
	nw := &fakeNetwork{}
	browsers := fleetapp.New(fleetapp.Config{DockerHost: "tcp://" + engine.Listener.Addr().String(),
		Networks: []browser.Network{nw}, Dialer: fakeDialer{}}, reg, clk, &http.Client{})
	if err := browsers.Prepare(t.Context()); err != nil {
		t.Fatalf("listing the fake containers: %v", err)
	}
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
	view := newFakeView(t)
	f := &envFixture{fixture: &fixture{t: t, dir: dir, clk: clk, reg: reg, host: h}, network: nw, view: view}
	f.deps = Deps{Agents: h, Host: h, Registry: reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk,
		Browsers: browsers, BrowserKeys: testViewKeys, ViewTransport: view.transport()}
	f.h = New(f.deps)
	return f
}

// environment creates an environment through the API and returns its slot.
func (f *envFixture) environment(name string) int {
	f.t.Helper()
	rec := f.do(http.MethodPost, "/api/environments", fmt.Sprintf(`{"name":%q}`, name))
	var got createdEnvJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusCreated || err != nil || !got.Started {
		f.t.Fatalf("POST /api/environments %q = %d %s, want 201 and a started browser", name, rec.Code, rec.Body)
	}
	return got.Slot
}

// use links agent id to environment slot through the API.
func (f *envFixture) use(id string, slot int) {
	f.t.Helper()
	if rec := f.do(http.MethodPut, "/api/agents/"+id+"/environment", fmt.Sprintf(`{"slot":%d}`, slot)); rec.Code != http.StatusOK {
		f.t.Fatalf("PUT agent %s's environment %d = %d %s", id, slot, rec.Code, rec.Body)
	}
}

// addLinkedIn adds a signed-out LinkedIn account to environment slot.
func (f *envFixture) addLinkedIn(slot int) {
	f.t.Helper()
	path := fmt.Sprintf("/api/environments/%d/accounts", slot)
	if rec := f.do(http.MethodPost, path, `{"network":"linkedin","accept_terms":true}`); rec.Code != http.StatusNoContent {
		f.t.Fatalf("POST %s = %d %s", path, rec.Code, rec.Body)
	}
}

// env reads environment slot through the API.
func (f *envFixture) env(slot int) envDetailJSON {
	f.t.Helper()
	var got envDetailJSON
	f.getJSON(fmt.Sprintf("/api/environments/%d", slot), &got)
	return got
}

// fakeEngine plays the Docker Engine API for browser-1 … browser-5.
type fakeEngine struct {
	mu     sync.Mutex
	states map[string]string
}

func (e *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.Method == http.MethodGet && r.URL.Path == "/v1.44/containers/json" {
		var out []map[string]any
		for n := 1; n <= 5; n++ {
			name := fmt.Sprintf("browser-%d", n)
			state := e.states[name]
			if state == "" {
				state = "exited"
			}
			out = append(out, map[string]any{"Names": []string{"/" + name}, "State": state,
				"Labels": map[string]string{"outreach.role": "env"}})
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1.44/containers/"), "/")
	if r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "json" {
		fmt.Fprint(w, `{"State": {"StartedAt": "2026-12-10T08:02:00Z"}}`)
		return
	}
	if r.Method != http.MethodPost || len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	e.states[parts[0]] = map[string]string{"start": "running", "stop": "exited"}[parts[1]]
	w.WriteHeader(http.StatusNoContent)
}

// fakeNetwork is LinkedIn as the sign-in check sees it.
type fakeNetwork struct {
	mu       sync.Mutex
	signedIn bool
}

func (n *fakeNetwork) Name() string    { return "linkedin" }
func (n *fakeNetwork) Hosts() []string { return []string{"www.linkedin.example.com"} }
func (n *fakeNetwork) SignedIn(context.Context, browser.Page) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.signedIn, nil
}
func (n *fakeNetwork) Act(context.Context, browser.Page, fleetclient.Act) (string, error) {
	return "", errors.New("the fake network does not act")
}
func (n *fakeNetwork) Read(context.Context, browser.Page, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, errors.New("the fake network does not read")
}

func (n *fakeNetwork) set(signedIn bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.signedIn = signedIn
}

// fakeDialer opens a tab that the fake network never looks at.
type fakeDialer struct{}

func (fakeDialer) Open(context.Context, int, []string) (browser.Page, func(), error) {
	return nil, func() {}, nil
}

// fakeView is every browser's websockify: it answers the websocket, refuses
// the handshake with a cookie of its own when asked to, and records each
// request it was sent.
type fakeView struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []*http.Request // the requests, as the browser container received them
	host []string        // the address the service dialled for each
}

func newFakeView(t *testing.T) *fakeView {
	v := &fakeView{}
	ws := websocket.Handler(func(ws *websocket.Conn) {
		_, _ = ws.Write([]byte("frame"))
		_, _ = ws.Read(make([]byte, 1)) // until the owner's side closes
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/websockify", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("refuse") {
			http.SetCookie(w, &http.Cookie{Name: "novnc", Value: "from-the-browser"})
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		ws.ServeHTTP(w, r)
	})
	v.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		v.seen = append(v.seen, r.Clone(context.Background()))
		v.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(v.srv.Close)
	return v
}

// transport dials the fake view whichever browser is asked for, and records
// the address asked; one connection per request, so each is recorded.
func (v *fakeView) transport() http.RoundTripper {
	return &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		v.mu.Lock()
		v.host = append(v.host, addr)
		v.mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, network, v.srv.Listener.Addr().String())
	}}
}

// last returns the latest request the view received and the address dialled for it.
func (v *fakeView) last(t *testing.T) (*http.Request, string) {
	t.Helper()
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.seen) == 0 {
		t.Fatal("the browser's view received no request")
	}
	return v.seen[len(v.seen)-1], v.host[len(v.host)-1]
}

func (v *fakeView) count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.seen)
}
