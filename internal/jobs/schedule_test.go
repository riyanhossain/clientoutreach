package jobs_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

func TestScheduleRunsEveryInterval(t *testing.T) {
	f := newFixture(t)
	h := &counter{}
	f.q.Register("sequence.tick", h.handle)
	f.q.Schedule("sequence", "sequence.tick", 5*time.Minute)

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("first RunOnce ran %d jobs, want the new schedule to run at once", n)
	}
	f.clk.Advance(5*time.Minute - time.Second)
	if n := f.mustRunOnce(t); n != 0 {
		t.Fatalf("RunOnce before the interval ended ran %d jobs, want 0", n)
	}
	f.clk.Advance(time.Second)
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce after the interval ran %d jobs, want 1", n)
	}
	if h.calls != 2 {
		t.Errorf("handler called %d times, want 2", h.calls)
	}
}

func TestMissedScheduleRunsOnceAfterLongSleep(t *testing.T) {
	f := newFixture(t)
	h := &counter{}
	f.q.Register("sequence.tick", h.handle)
	f.q.Schedule("sequence", "sequence.tick", 5*time.Minute)
	f.mustRunOnce(t)

	f.clk.Advance(3 * 24 * time.Hour)
	n := f.mustRunOnce(t)

	if n != 1 || h.calls != 2 {
		t.Errorf("after a 3-day sleep RunOnce ran %d jobs (handler calls %d), want 1 (2 in total)", n, h.calls)
	}
	if got := f.countJobs(t, "sequence.tick"); got != 2 {
		t.Errorf("%d sequence.tick jobs stored, want 2", got)
	}
	f.clk.Advance(5*time.Minute - time.Second)
	if n := f.mustRunOnce(t); n != 0 {
		t.Errorf("RunOnce within 5 minutes of waking ran %d jobs, want 0: the next run counts from now", n)
	}
}

func TestScheduleKeepsNextRunAcrossRestart(t *testing.T) {
	f := newFixture(t)
	f.q.Register("campaign.source", (&counter{}).handle)
	f.q.Schedule("campaign-source", "campaign.source", 24*time.Hour)
	f.mustRunOnce(t)

	f.clk.Advance(time.Hour)
	restarted := jobs.New(f.db, f.clk, f.log)
	h := &counter{}
	restarted.Register("campaign.source", h.handle)
	restarted.Schedule("campaign-source", "campaign.source", 24*time.Hour)
	n, err := restarted.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("RunOnce after restart: %v", err)
	}

	if n != 0 || h.calls != 0 {
		t.Errorf("after a restart RunOnce ran %d jobs, want 0: next_run_at must be kept", n)
	}
}

func (f fixture) countJobs(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM jobs WHERE kind = ?`, kind).Scan(&n); err != nil {
		t.Fatalf("counting %s jobs: %v", kind, err)
	}
	return n
}

func TestScheduleEnqueuesAgainAfterItsJobWasOrphaned(t *testing.T) {
	f := newFixture(t)
	ctx, kill := context.WithCancel(t.Context())
	f.q.Register("sequence.tick", func(context.Context, json.RawMessage) error {
		kill()
		return nil
	})
	f.q.Schedule("sequence", "sequence.tick", 5*time.Minute)
	f.mustRunKilled(t, ctx)

	f.clk.Advance(time.Second)
	f = f.restart()
	h := &counter{}
	f.q.Register("sequence.tick", h.handle)
	f.q.Schedule("sequence", "sequence.tick", 5*time.Minute)
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce a second after the kill ran %d jobs, want the orphaned job to run again", n)
	}
	f.clk.Advance(5 * time.Minute)
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce after the interval ran %d jobs, want the schedule to enqueue again", n)
	}

	if h.calls != 2 || f.countJobs(t, "sequence.tick") != 2 {
		t.Errorf("handler called %d times over %d jobs, want 2 and 2", h.calls, f.countJobs(t, "sequence.tick"))
	}
}
