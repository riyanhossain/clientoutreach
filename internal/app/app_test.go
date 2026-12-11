package app

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

var t0 = time.Date(2026, 11, 16, 11, 42, 0, 0, time.UTC)

// noDesktop stands in for osascript so tests never post a real notification.
func noDesktop(string, ...string) error { return nil }

// testOptions runs the app on c, posting no desktop notifications.
func testOptions(c clock.Clock) Options {
	return Options{Clock: c, Notify: []notify.Option{notify.WithRunner(noDesktop)}}
}

// testConfig is an agent on a temporary data directory whose registry is a
// fake that allows everything.
func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return withRegistry(config.Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"),
	}, &fakeRegistry{})
}

// running is an agent's Run in its own goroutine. err is set before done is
// closed.
type running struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// runApp builds the agent on cfg with a fake clock and runs it.
func runApp(t *testing.T, cfg config.Config) *running {
	t.Helper()
	a := buildWith(t, cfg)
	ctx, cancel := context.WithCancel(t.Context())
	r := &running{cancel: cancel, done: make(chan struct{})}
	go func() {
		r.err = a.Run(ctx)
		close(r.done)
	}()
	t.Cleanup(func() {
		cancel()
		<-r.done
	})
	return r
}

// stop cancels the agent and returns what Run returned.
func (r *running) stop(t *testing.T) error {
	t.Helper()
	r.cancel()
	select {
	case <-r.done:
		return r.err
	case <-time.After(10 * time.Second):
		t.Fatal("the agent did not stop within 10 s of cancellation")
		return nil
	}
}

// openDB opens the agent's database a second time.
func openDB(t *testing.T, cfg config.Config) *sql.DB {
	t.Helper()
	db, err := store.Open(t.Context(), cfg.DBPath)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// waitFor polls db until query finds a row, failing after five seconds or as
// soon as the agent stops. The queue runs on real time and gives no signal.
func (r *running) waitFor(t *testing.T, db *sql.DB, what, query string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		var found bool
		if err := db.QueryRow(`SELECT EXISTS (` + query + `)`).Scan(&found); err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if found {
			return
		}
		select {
		case <-r.done:
			t.Fatalf("the agent stopped before %s: %v", what, r.err)
		case <-deadline:
			t.Fatalf("no %s within 5 s", what)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestRunRunsTheHeartbeat(t *testing.T) {
	cfg := testConfig(t)
	r := runApp(t, cfg)

	// The queue's first pass runs the new heartbeat schedule at once.
	r.waitFor(t, openDB(t, cfg), "a done heartbeat",
		`SELECT 1 FROM jobs WHERE kind = 'system.heartbeat' AND status = 'done'`)
	if err := r.stop(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
}

func TestStartAndStopAreRecorded(t *testing.T) {
	cfg := testConfig(t)
	r := runApp(t, cfg)
	r.waitFor(t, openDB(t, cfg), "the start", `SELECT 1 FROM actions WHERE type = 'system.started'`)

	if err := r.stop(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}

	log := actionlog.New(openDB(t, cfg), clock.NewFake(t0))
	counts, err := log.CountByType(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("CountByType: %v", err)
	}
	for _, typ := range []string{actionlog.SystemStarted, actionlog.SystemStopped} {
		if counts[typ] != 1 {
			t.Errorf("%s recorded %d times, want 1", typ, counts[typ])
		}
	}
}
