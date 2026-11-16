package app

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"),
		Addr:        freeAddr(t),
	}
}

// freeAddr returns a loopback address whose port nothing is listening on.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("finding a free port: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("freeing port: %v", err)
	}
	return addr
}

// running is an app started by startApp. err is set before done is closed.
type running struct {
	cfg    config.Config
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// startApp runs the app on cfg with a fake clock and returns once the
// dashboard answers.
func startApp(t *testing.T, cfg config.Config) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	r := &running{cfg: cfg, cancel: cancel, done: make(chan struct{})}
	go func() {
		r.err = run(ctx, cfg, testOptions(clock.NewFake(t0)))
		close(r.done)
	}()
	t.Cleanup(func() {
		cancel()
		<-r.done
	})
	r.waitFor(t, "/system", "<h1>System</h1>")
	return r
}

// waitFor fetches path until its body contains want. The dashboard listens
// from its own goroutine and gives no signal when it is ready, so this polls,
// failing after five seconds or as soon as the app stops.
func (r *running) waitFor(t *testing.T, path, want string) string {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.After(5 * time.Second)
	for {
		if body, err := fetch(client, "http://"+r.cfg.Addr+path); err == nil && strings.Contains(body, want) {
			return body
		}
		select {
		case <-r.done:
			t.Fatalf("app stopped before %s showed %q: %v", path, want, r.err)
		case <-deadline:
			t.Fatalf("%s did not show %q within 5 s", path, want)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func fetch(client *http.Client, url string) (string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", errors.New(resp.Status)
	}
	return string(body), nil
}

// stop cancels the app and returns what run returned.
func (r *running) stop(t *testing.T) error {
	t.Helper()
	r.cancel()
	select {
	case <-r.done:
		return r.err
	case <-time.After(10 * time.Second):
		t.Fatal("app did not stop within 10 s of cancellation")
		return nil
	}
}

// openDB reopens a stopped app's database.
func openDB(t *testing.T, cfg config.Config) *sql.DB {
	t.Helper()
	db, err := store.Open(t.Context(), cfg.DBPath)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestServeRunsHeartbeatAndShowsItOnSystemPage(t *testing.T) {
	cfg := testConfig(t)
	r := startApp(t, cfg)

	// The queue's first pass runs the new heartbeat schedule at once. Other
	// packages' schedules run then too, so this waits for the heartbeat job
	// itself rather than a count of finished jobs.
	db := openDB(t, cfg)
	deadline := time.After(5 * time.Second)
	for {
		var done bool
		err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = 'system.heartbeat' AND status = 'done')`).Scan(&done)
		if err != nil {
			t.Fatalf("reading heartbeat job: %v", err)
		}
		if done {
			break
		}
		select {
		case <-r.done:
			t.Fatalf("app stopped before system.heartbeat was done: %v", r.err)
		case <-deadline:
			t.Fatal("system.heartbeat was not done within 5 s")
		case <-time.After(10 * time.Millisecond):
		}
	}
	row := `<td class="id">Heartbeat</td><td class="opt"><span class="muted">Every minute</span></td><td class="num">`
	if body := r.waitFor(t, "/system", row); strings.Contains(body, row+"Never<") {
		t.Error("system page shows the heartbeat schedule as never run")
	}
	if err := r.stop(t); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}

	var status string
	err := openDB(t, cfg).QueryRow(`SELECT status FROM jobs WHERE kind = 'system.heartbeat'`).Scan(&status)
	if err != nil {
		t.Fatalf("reading heartbeat job: %v", err)
	}
	if status != "done" {
		t.Errorf("heartbeat job status = %q, want done", status)
	}
}

func TestStartAndStopAreRecorded(t *testing.T) {
	cfg := testConfig(t)
	r := startApp(t, cfg)

	if err := r.stop(t); err != nil {
		t.Fatalf("run returned %v, want nil", err)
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

func TestSecondInstanceIsRefused(t *testing.T) {
	cfg := testConfig(t)
	startApp(t, cfg)

	second := cfg
	second.Addr = freeAddr(t)
	err := run(t.Context(), second, testOptions(clock.NewFake(t0)))

	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second run returned %v, want an \"already running\" error", err)
	}
}

func TestServeStartsWithoutSecretsFile(t *testing.T) {
	cfg := testConfig(t)
	if _, err := os.Stat(cfg.SecretsPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("secrets file should not exist: %v", err)
	}

	r := startApp(t, cfg)

	if err := r.stop(t); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
}
