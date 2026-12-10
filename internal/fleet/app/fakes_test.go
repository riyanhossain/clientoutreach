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
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

var start = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

// engine plays the Docker Engine API for the containers it is told of and
// the fleet's own. Each answers stats with cpu tenths of a percent.
type engine struct {
	mu     sync.Mutex
	states map[string]string // container name → "running", "exited"
	cpu    map[string]int
	calls  []string // "start bot-2", in order
}

func newEngine() *engine {
	return &engine{states: map[string]string{"fleet": "running"}, cpu: map[string]int{}}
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
		out = append(out, summary{Names: []string{"/" + name}, State: state, Labels: map[string]string{"outreach.role": "fleet"}})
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

// world is the fleet's network: Docker behind docker-proxy:2375, with the
// registry in dir. ids[n] is the ID of the agent tests call agent n.
type world struct {
	t      *testing.T
	clk    *clock.Fake
	dir    string
	engine *engine
	store  *fleet.Store
	addrs  map[string]string // "docker-proxy:2375" → the test server's address
	ids    map[int]string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, clk: clock.NewFake(start), dir: t.TempDir(), engine: newEngine(),
		addrs: map[string]string{}, ids: map[int]string{}}
	w.addrs["docker-proxy:2375"] = w.serve(w.engine)
	st, err := fleet.Open(context.Background(), filepath.Join(w.dir, "fleet.db"), w.clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w.store = st
	return w
}

// serve serves h on a test server until the test ends, and returns its address.
func (w *world) serve(h http.Handler) string {
	srv := httptest.NewServer(h)
	w.t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func (w *world) client() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			real, ok := w.addrs[addr]
			if !ok {
				return nil, fmt.Errorf("dial %s: connection refused", addr)
			}
			var d net.Dialer
			return d.DialContext(ctx, network, real)
		},
	}}
}

func (w *world) config() app.Config { return app.Config{DockerHost: "tcp://docker-proxy:2375"} }

// newApp builds the fleet service against w without running it.
func (w *world) newApp() *app.App { return app.New(w.config(), w.store, w.clk, w.client()) }

// started builds the fleet service with agents 1 to n of ns, then runs its
// start steps, as Run does.
func (w *world) started(ns ...int) *app.App {
	w.t.Helper()
	a := w.newApp()
	for _, n := range ns {
		w.agent(n)
	}
	if err := app.Prepare(context.Background(), a); err != nil {
		w.t.Fatalf("start steps: %v", err)
	}
	return a
}

// agent registers agent n and returns its ID.
func (w *world) agent(n int) string {
	w.t.Helper()
	g, err := w.store.CreateAgent(context.Background(), fmt.Sprintf("Job %d", n), "book_calls")
	if err != nil {
		w.t.Fatalf("CreateAgent: %v", err)
	}
	w.ids[n] = g.ID
	return g.ID
}

// events lists the fleet's events as "kind n", oldest first, with n the
// agent's number and 0 for the fleet's own.
func (w *world) events() []string {
	w.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "fleet.db"))
	if err != nil {
		w.t.Fatalf("opening fleet.db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, COALESCE(agent_id, '') FROM events ORDER BY id`)
	if err != nil {
		w.t.Fatalf("reading events: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			w.t.Fatalf("reading events: %v", err)
		}
		out = append(out, fmt.Sprintf("%s %d", kind, w.number(id)))
	}
	if err := rows.Err(); err != nil {
		w.t.Fatalf("reading events: %v", err)
	}
	return out
}

// number is the agent n whose ID is id, or 0 for none.
func (w *world) number(id string) int {
	for n, got := range w.ids {
		if got == id {
			return n
		}
	}
	return 0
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
