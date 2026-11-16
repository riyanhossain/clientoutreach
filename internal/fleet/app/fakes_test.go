package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// tokenOf is the token of the bot in slot. Each bot's differs, so a call
// with another bot's token is refused as a stranger's would be.
func tokenOf(slot int) string { return fmt.Sprintf("test-bot-%d-token", slot) }

var start = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

// engine plays the Docker Engine API for the five bot containers and the
// fleet's own. Each bot's container answers stats with cpu tenths of a percent.
type engine struct {
	mu     sync.Mutex
	states map[string]string // container name → "running", "exited"
	cpu    map[string]int
	calls  []string // "start bot-2", in order
}

func newEngine() *engine {
	e := &engine{states: map[string]string{"fleet": "running"}, cpu: map[string]int{}}
	for slot := 1; slot <= 5; slot++ {
		e.states[fmt.Sprintf("bot-%d", slot)] = "exited"
	}
	return e
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", e.list)
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"State": {"StartedAt": "2026-11-16T08:00:00Z"}}`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		cpu := e.cpu[r.PathValue("name")]
		e.mu.Unlock()
		fmt.Fprintf(w, `{"read": "2026-11-16T09:00:00Z",
			"cpu_stats": {"cpu_usage": {"total_usage": %d}, "system_cpu_usage": 2000, "online_cpus": 1},
			"precpu_stats": {"cpu_usage": {"total_usage": 0}, "system_cpu_usage": 1000, "online_cpus": 1},
			"memory_stats": {"usage": 1000}}`, cpu)
	})
	mux.HandleFunc("POST /v1.44/containers/{name}/{action}", e.control)
	mux.ServeHTTP(w, r)
}

func (e *engine) list(w http.ResponseWriter, _ *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	type summary struct {
		Names  []string
		State  string
		Labels map[string]string
	}
	var out []summary
	for name, state := range e.states {
		labels := map[string]string{"outreach.role": "fleet"}
		if slot, ok := strings.CutPrefix(name, "bot-"); ok {
			labels = map[string]string{"outreach.role": "bot", "outreach.slot": slot}
		}
		out = append(out, summary{Names: []string{"/" + name}, State: state, Labels: labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Names[0] < out[j].Names[0] })
	_ = json.NewEncoder(w).Encode(out)
}

func (e *engine) control(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, action+" "+name)
	switch action {
	case "start":
		e.states[name] = "running"
	case "stop":
		e.states[name] = "exited"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *engine) set(name, state string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.states[name] = state
}

func (e *engine) state(name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.states[name]
}

func (e *engine) controlCalls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.calls...)
}

// instance plays one bot's /healthz and /fleet/v1/ routes. It accepts only
// its own token and counts the calls that carry another.
type instance struct {
	token      string
	mu         sync.Mutex
	summary    fleetclient.Summary
	failing    bool // the summary answers 500
	unhealthy  bool // /healthz answers 503
	paused     bool
	configured []fleetclient.Configure
	badTokens  int
}

func (in *instance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if r.URL.Path == "/healthz" {
		if in.unhealthy {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"version":"test"}`))
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+in.token {
		in.badTokens++
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /fleet/v1/summary":
		if in.failing {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(in.summary)
	case "POST /fleet/v1/configure":
		var c fleetclient.Configure
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		in.configured = append(in.configured, c)
		w.WriteHeader(http.StatusNoContent)
	case "POST /fleet/v1/pause":
		in.paused = true
		w.WriteHeader(http.StatusNoContent)
	case "POST /fleet/v1/resume":
		in.paused = false
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (in *instance) setSummary(s fleetclient.Summary) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.summary = s
}

func (in *instance) setFailing(failing bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.failing = failing
}

func (in *instance) isPaused() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.paused
}

// world is the fleet's network: Docker behind docker-proxy:2375 and each
// bot-N:7878 played by an instance. A bot without an instance refuses
// connections, as a stopped container would.
type world struct {
	t       *testing.T
	clk     *clock.Fake
	dir     string
	engine  *engine
	mu      sync.Mutex
	addrs   map[string]string // "bot-1:7878" → the test server's address
	bots    map[int]*instance
	servers []*httptest.Server
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, clk: clock.NewFake(start), dir: t.TempDir(), engine: newEngine(),
		addrs: map[string]string{}, bots: map[int]*instance{}}
	w.addrs["docker-proxy:2375"] = w.serve(w.engine)
	t.Cleanup(func() {
		for _, s := range w.servers {
			s.Close()
		}
	})
	return w
}

func (w *world) serve(h http.Handler) string {
	s := httptest.NewServer(h)
	w.servers = append(w.servers, s)
	return s.Listener.Addr().String()
}

// bot gives slot an instance answering on bot-<slot>:7878.
func (w *world) bot(slot int) *instance {
	in := &instance{token: tokenOf(slot), summary: fleetclient.Summary{Slot: slot, State: "running"}}
	addr := w.serve(in)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bots[slot] = in
	w.addrs[fmt.Sprintf("bot-%d:7878", slot)] = addr
	return in
}

func (w *world) client() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			w.mu.Lock()
			real, ok := w.addrs[addr]
			w.mu.Unlock()
			if !ok {
				return nil, fmt.Errorf("dial %s: connection refused", addr)
			}
			var d net.Dialer
			return d.DialContext(ctx, network, real)
		},
	}}
}

func (w *world) config() app.Config {
	cfg := app.Config{Addr: "127.0.0.1:0", APIAddr: "127.0.0.1:0", DataDir: w.dir, DockerHost: "tcp://docker-proxy:2375"}
	for i := range cfg.Tokens {
		cfg.Tokens[i] = tokenOf(i + 1)
	}
	return cfg
}

// newApp builds the fleet service against w without running it.
func (w *world) newApp() *app.App {
	w.t.Helper()
	a, err := app.New(context.Background(), w.config(), w.clk, w.client())
	if err != nil {
		w.t.Fatalf("New: %v", err)
	}
	app.SetHealthWait(a, 200*time.Millisecond, 5*time.Millisecond)
	w.t.Cleanup(func() { _ = a.Close() })
	return a
}

// started builds the fleet service with bots registered in slots, then runs
// its start steps, as Run does.
func (w *world) started(slots ...int) *app.App {
	w.t.Helper()
	a := w.newApp()
	for _, slot := range slots {
		w.saveBot(a, slot)
	}
	if err := app.Prepare(context.Background(), a); err != nil {
		w.t.Fatalf("start steps: %v", err)
	}
	return a
}

// saveBot registers a bot in slot, straight into the fleet's database.
func (w *world) saveBot(a *app.App, slot int) {
	w.t.Helper()
	b := fleet.Bot{Slot: slot, Slug: fmt.Sprintf("job-%d", slot), Name: fmt.Sprintf("Job %d", slot), Goal: "book_calls"}
	if err := app.Store(a).SaveBot(context.Background(), b); err != nil {
		w.t.Fatalf("SaveBot: %v", err)
	}
}

// events lists the fleet's events as "kind slot", oldest first.
func (w *world) events() []string {
	w.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "fleet.db"))
	if err != nil {
		w.t.Fatalf("opening fleet.db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, COALESCE(slot, 0) FROM events ORDER BY id`)
	if err != nil {
		w.t.Fatalf("reading events: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind string
		var slot int
		if err := rows.Scan(&kind, &slot); err != nil {
			w.t.Fatalf("reading events: %v", err)
		}
		out = append(out, fmt.Sprintf("%s %d", kind, slot))
	}
	if err := rows.Err(); err != nil {
		w.t.Fatalf("reading events: %v", err)
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

func slotOf(t *testing.T, snap []app.Slot, slot int) app.Slot {
	t.Helper()
	for _, s := range snap {
		if s.Bot.Slot == slot {
			return s
		}
	}
	t.Fatalf("snapshot has no slot %d: %+v", slot, snap)
	return app.Slot{}
}
