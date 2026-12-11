package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/host"
)

// running is a host's Run in its own goroutine. err is set before done is
// closed.
type running struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (f *fixture) run() *running {
	ctx, cancel := context.WithCancel(f.t.Context())
	r := &running{cancel: cancel, done: make(chan struct{})}
	go func() {
		r.err = f.host.Run(ctx)
		close(r.done)
	}()
	f.t.Cleanup(func() {
		cancel()
		<-r.done
	})
	return r
}

// stop shuts the host down and returns what Run returned.
func (r *running) stop(t *testing.T) error {
	t.Helper()
	r.cancel()
	within(t, "the host's shutdown", r.done)
	return r.err
}

func TestHostRunsTwelveAgentsInOneProcess(t *testing.T) {
	f := newFixture(t)
	// Six are in the registry when the service starts; six more are created
	// from the screens while it runs.
	var ids []string
	for n := range 6 {
		a, err := f.reg.CreateAgent(t.Context(), fmt.Sprintf("Agent %d", n+1), "book_calls")
		if err != nil {
			t.Fatalf("registering an agent: %v", err)
		}
		ids = append(ids, a.ID)
	}
	r := f.run()
	eventually(t, "Run starting the registry's agents", func() bool {
		_, ok := f.host.Agent(ids[5])
		return ok
	})
	for n := 6; n < 12; n++ {
		ids = append(ids, f.create(fmt.Sprintf("Agent %d", n+1)).ID)
	}

	seen := map[any]bool{}
	for _, id := range ids {
		a, ok := f.host.Agent(id)
		if !ok {
			t.Fatalf("agent %s is not running", id)
		}
		seen[a] = true
		eventually(t, "agent "+id+"'s queue starting", func() bool {
			return count(t, a.DB(), `SELECT COUNT(*) FROM actions WHERE type = ?`, actionlog.SystemStarted) == 1
		})
	}
	if len(seen) != 12 {
		t.Fatalf("%d distinct instances for 12 agents", len(seen))
	}
	if err := r.stop(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}

	for _, id := range ids {
		if _, ok := f.host.Agent(id); ok {
			t.Errorf("agent %s is still running after shutdown", id)
		}
		db := f.openAgentDB(id)
		for _, typ := range []string{actionlog.SystemStarted, actionlog.SystemStopped} {
			if n := count(t, db, `SELECT COUNT(*) FROM actions WHERE type = ?`, typ); n != 1 {
				t.Errorf("agent %s recorded %s %d times, want 1", id, typ, n)
			}
		}
	}
}

func TestStopDrainsJobsBeforeClosing(t *testing.T) {
	f := newFixture(t)
	ag := f.create("Slow agent")
	a, _ := f.host.Agent(ag.ID)
	started, release := make(chan struct{}), make(chan struct{})
	a.Jobs().Register("test.slow", func(context.Context, json.RawMessage) error {
		close(started)
		<-release
		return nil
	})
	if _, err := a.Jobs().Enqueue(t.Context(), "test.slow", nil); err != nil {
		t.Fatalf("enqueueing: %v", err)
	}
	f.run()
	within(t, "the slow job starting", started)

	stopped := make(chan error, 1)
	go func() { stopped <- f.host.Stop(t.Context(), ag.ID) }()
	select {
	case err := <-stopped:
		t.Fatalf("Stop returned %v while a job was still running", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := within(t, "Stop", stopped); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if _, ok := f.host.Agent(ag.ID); ok {
		t.Error("the agent is still running after Stop")
	}
	db := f.openAgentDB(ag.ID)
	if n := count(t, db, `SELECT COUNT(*) FROM jobs WHERE kind = 'test.slow' AND status = 'done'`); n != 1 {
		t.Error("the slow job's outcome was not stored before the database closed")
	}
	if n := count(t, db, `SELECT COUNT(*) FROM actions WHERE type = ?`, actionlog.SystemStopped); n != 1 {
		t.Errorf("system.stopped recorded %d times, want 1", n)
	}
}

func TestAgentLogLinesCarryItsID(t *testing.T) {
	var buf syncBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(host.LogHandler(slog.NewTextHandler(&buf, nil))))
	t.Cleanup(func() { slog.SetDefault(old) })
	f := newFixture(t)
	ag := f.create("Talkative agent")
	a, _ := f.host.Agent(ag.ID)
	logged := make(chan struct{})
	a.Jobs().Register("test.log", func(ctx context.Context, _ json.RawMessage) error {
		slog.InfoContext(ctx, "hello from a job")
		close(logged)
		return nil
	})
	if _, err := a.Jobs().Enqueue(t.Context(), "test.log", nil); err != nil {
		t.Fatalf("enqueueing: %v", err)
	}
	f.run()
	within(t, "the job logging", logged)
	slog.InfoContext(t.Context(), "hello from the service")

	var job, service string
	for line := range strings.Lines(buf.String()) {
		switch {
		case strings.Contains(line, "hello from a job"):
			job = line
		case strings.Contains(line, "hello from the service"):
			service = line
		}
	}
	if !strings.Contains(job, "agent="+ag.ID) {
		t.Errorf("the job's line %q does not carry agent=%s", job, ag.ID)
	}
	if service == "" || strings.Contains(service, "agent=") {
		t.Errorf("the service's line %q carries an agent", service)
	}
}

// syncBuffer is a buffer goroutines may log to at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
