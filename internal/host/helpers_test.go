package host_test

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

var t0 = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

// noDesktop stands in for osascript so tests never post a real notification.
func noDesktop(string, ...string) error { return nil }

// fixture is a host over a registry in a temporary data directory. Its agents
// reach no network: the model is a fake, and the browser service has no
// environment to lease.
type fixture struct {
	t    *testing.T
	dir  string
	reg  *fleet.Store
	host *host.Host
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
			return app.Options{Model: llmtest.NewFake(), Notify: []notify.Option{notify.WithRunner(noDesktop)}}
		},
	}, clk)
	return &fixture{t: t, dir: dir, reg: reg, host: h}
}

// create adds a running agent through the host.
func (f *fixture) create(name string) fleet.Agent {
	f.t.Helper()
	a, err := f.host.Create(f.t.Context(), name, "book_calls")
	if err != nil {
		f.t.Fatalf("creating agent %q: %v", name, err)
	}
	return a
}

// agentDir is where agent id's data lives.
func (f *fixture) agentDir(id string) string { return filepath.Join(f.dir, "agents", id) }

// openAgentDB opens a stopped agent's database again.
func (f *fixture) openAgentDB(id string) *sql.DB {
	f.t.Helper()
	db, err := store.Open(f.t.Context(), filepath.Join(f.agentDir(id), "outreach.db"))
	if err != nil {
		f.t.Fatalf("opening agent %s's database: %v", id, err)
	}
	f.t.Cleanup(func() { db.Close() })
	return db
}

// count runs a COUNT query on db.
func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("counting: %v", err)
	}
	return n
}

// eventually waits up to ten seconds for ok. The host's queues run on real
// time and say nothing when they reach a point, so this polls.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !ok() {
		select {
		case <-deadline:
			t.Fatalf("%s did not happen within 10 s", what)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// within waits up to ten seconds for ch.
func within[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not happen within 10 s", what)
		var zero T
		return zero
	}
}
