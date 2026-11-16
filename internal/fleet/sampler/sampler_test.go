package sampler_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/sampler"
)

var start = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// engine plays the Docker Engine API: bot-1 and fleet run, bot-2 is exited,
// and stranger runs without an outreach.role label. Each running container's
// CPU reading is cpu[name] tenths of a percent; a name in failing answers 500.
type engine struct {
	mu      sync.Mutex
	cpu     map[string]int
	failing map[string]bool
	statted []string
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"Names": ["/bot-1"], "State": "running", "Labels": {"outreach.role": "bot"}},
			{"Names": ["/bot-2"], "State": "exited", "Labels": {"outreach.role": "bot"}},
			{"Names": ["/fleet"], "State": "running", "Labels": {"outreach.role": "fleet"}},
			{"Names": ["/stranger"], "State": "running", "Labels": {}}]`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"State": {"StartedAt": "2026-11-16T08:00:00Z"}}`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		e.mu.Lock()
		defer e.mu.Unlock()
		e.statted = append(e.statted, name)
		if e.failing[name] {
			http.Error(w, `{"message":"engine trouble"}`, http.StatusInternalServerError)
			return
		}
		// A system delta of 1000 on one cpu makes the cpu delta tenths of a percent.
		fmt.Fprintf(w, `{"read": "2026-11-16T09:00:00Z",
			"cpu_stats": {"cpu_usage": {"total_usage": %d}, "system_cpu_usage": 2000, "online_cpus": 1},
			"precpu_stats": {"cpu_usage": {"total_usage": 0}, "system_cpu_usage": 1000, "online_cpus": 1},
			"memory_stats": {"usage": 4096},
			"networks": {"eth0": {"rx_bytes": 10, "tx_bytes": 20}}}`, e.cpu[name])
	})
	mux.ServeHTTP(w, r)
}

func (e *engine) set(name string, cpu int, failing bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cpu[name] = cpu
	e.failing[name] = failing
}

type fixture struct {
	s     *sampler.Sampler
	store *fleet.Store
	clock *clock.Fake
	eng   *engine
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	clk := clock.NewFake(start)
	st, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "fleet.db"), clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	eng := &engine{cpu: map[string]int{"bot-1": 125, "fleet": 30}, failing: map[string]bool{}}
	srv := httptest.NewServer(eng)
	t.Cleanup(srv.Close)
	dc := docker.New("tcp://"+strings.TrimPrefix(srv.URL, "http://"), srv.Client())
	return &fixture{s: sampler.New(st, dc, clk), store: st, clock: clk, eng: eng}
}

func (f *fixture) samples(t *testing.T, container string) []fleet.Sample {
	t.Helper()
	got, err := f.store.Samples(t.Context(), container, start.Add(-30*day))
	if err != nil {
		t.Fatalf("Samples(%s): %v", container, err)
	}
	return got
}

// captureLog sends the default logger to a buffer for the rest of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func TestSamplerStoresOneSamplePerRunningContainer(t *testing.T) {
	f := newFixture(t)

	f.s.Round(t.Context())

	want := map[string]fleet.Sample{
		"bot-1": {At: start, Container: "bot-1", CPUMilli: 125, MemBytes: 4096, RxBytes: 10, TxBytes: 20},
		"fleet": {At: start, Container: "fleet", CPUMilli: 30, MemBytes: 4096, RxBytes: 10, TxBytes: 20},
	}
	for name, w := range want {
		got := f.samples(t, name)
		if len(got) != 1 || got[0] != w {
			t.Errorf("samples of %s = %+v, want [%+v]", name, got, w)
		}
	}
	for _, name := range []string{"bot-2", "stranger"} {
		if got := f.samples(t, name); len(got) != 0 {
			t.Errorf("samples of %s = %+v, want none", name, got)
		}
	}
	for _, name := range f.eng.statted {
		if name != "bot-1" && name != "fleet" {
			t.Errorf("stats read for %s, want only running labelled containers", name)
		}
	}
}

func TestSamplerSurvivesAFailingContainer(t *testing.T) {
	f := newFixture(t)
	logs := captureLog(t)
	f.eng.set("fleet", 0, true)

	f.s.Round(t.Context())
	f.clock.Advance(15 * time.Second)
	f.s.Round(t.Context())

	if got := f.samples(t, "bot-1"); len(got) != 2 {
		t.Errorf("bot-1 has %d samples after two rounds beside a failing container, want 2", len(got))
	}
	if got := f.samples(t, "fleet"); len(got) != 0 {
		t.Errorf("failing container has samples %+v, want none", got)
	}
	if n := strings.Count(logs.String(), "container=fleet"); n != 1 {
		t.Errorf("failure logged %d times in 15 seconds, want once:\n%s", n, logs)
	}

	f.clock.Advance(time.Minute)
	f.s.Round(t.Context())
	if n := strings.Count(logs.String(), "container=fleet"); n != 2 {
		t.Errorf("failure logged %d times after a minute, want twice:\n%s", n, logs)
	}
}

func TestSamplerPrunesAfterSevenDays(t *testing.T) {
	f := newFixture(t)
	old := fleet.Sample{At: start.Add(-7*day - time.Minute), Container: "bot-9"}
	recent := fleet.Sample{At: start.Add(-6 * day), Container: "bot-9"}
	if err := f.store.AddSamples(t.Context(), []fleet.Sample{old, recent}); err != nil {
		t.Fatal(err)
	}

	f.s.Round(t.Context())
	if got := f.samples(t, "bot-9"); len(got) != 1 || !got[0].At.Equal(recent.At) {
		t.Fatalf("after the first round bot-9 has %+v, want only the 6-day-old sample", got)
	}

	// The next prune waits an hour.
	stale := fleet.Sample{At: start.Add(-8 * day), Container: "bot-9"}
	if err := f.store.AddSamples(t.Context(), []fleet.Sample{stale}); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(15 * time.Second)
	f.s.Round(t.Context())
	if got := f.samples(t, "bot-9"); len(got) != 2 {
		t.Errorf("15 seconds later bot-9 has %d samples, want 2: pruning runs hourly", len(got))
	}
	f.clock.Advance(time.Hour)
	f.s.Round(t.Context())
	if got := f.samples(t, "bot-9"); len(got) != 1 {
		t.Errorf("an hour later bot-9 has %d samples, want 1", len(got))
	}
}

func TestLatestReturnsNewestReading(t *testing.T) {
	f := newFixture(t)
	if got := f.s.Latest(); len(got) != 0 {
		t.Fatalf("Latest before any round = %+v, want empty", got)
	}

	f.s.Round(t.Context())
	f.clock.Advance(15 * time.Second)
	f.eng.set("bot-1", 400, false)
	f.eng.set("fleet", 0, true)
	f.s.Round(t.Context())

	got := f.s.Latest()
	if b := got["bot-1"]; b.CPUMilli != 400 || !b.At.Equal(start.Add(15*time.Second)) {
		t.Errorf("Latest bot-1 = %+v, want the second reading", b)
	}
	// A failed reading keeps the container's previous one.
	if fl := got["fleet"]; fl.CPUMilli != 30 || !fl.At.Equal(start) {
		t.Errorf("Latest fleet = %+v, want the first reading", fl)
	}
	if len(got) != 2 {
		t.Errorf("Latest has %d containers, want 2", len(got))
	}
}

func TestRunSamplesUntilCancelled(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		f.s.Run(ctx)
		close(done)
	}()

	deadline := time.After(10 * time.Second)
	for len(f.s.Latest()) < 2 {
		select {
		case <-deadline:
			t.Fatal("Run did not take a first reading")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
}
