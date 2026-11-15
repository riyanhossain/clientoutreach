package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestJobRunsOnceAndIsDone(t *testing.T) {
	f := newFixture(t)
	var gotPayload json.RawMessage
	f.q.Register("lead.score", func(_ context.Context, p json.RawMessage) error {
		gotPayload = p
		return nil
	})
	id := f.mustEnqueue(t, "lead.score")

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("first RunOnce ran %d jobs, want 1", n)
	}
	if n := f.mustRunOnce(t); n != 0 {
		t.Errorf("second RunOnce ran %d jobs, want 0", n)
	}
	if string(gotPayload) != `{"lead_id":1}` {
		t.Errorf("handler got payload %s, want {\"lead_id\":1}", gotPayload)
	}
	job := f.mustJob(t, id)
	if job.status != "done" || !job.finishedAt.Equal(t0) {
		t.Errorf("job = %+v, want status done finished at %v", job, t0)
	}
}

func TestRunAtDelaysJob(t *testing.T) {
	f := newFixture(t)
	h := &counter{}
	f.q.Register("inbox.followup", h.handle)
	f.mustEnqueue(t, "inbox.followup", jobs.RunAt(t0.Add(time.Hour)))

	if n := f.mustRunOnce(t); n != 0 {
		t.Fatalf("RunOnce before run_at ran %d jobs, want 0", n)
	}
	f.clk.Advance(59 * time.Minute)
	if n := f.mustRunOnce(t); n != 0 {
		t.Fatalf("RunOnce a minute early ran %d jobs, want 0", n)
	}
	f.clk.Advance(time.Minute)
	if n := f.mustRunOnce(t); n != 1 || h.calls != 1 {
		t.Errorf("RunOnce at run_at ran %d jobs with %d handler calls, want 1 and 1", n, h.calls)
	}
}

func TestFailedJobBacksOffThenDies(t *testing.T) {
	f := newFixture(t)
	h := &counter{err: errors.New("site timed out")}
	f.q.Register("sitecheck.run", h.handle)
	id := f.mustEnqueue(t, "sitecheck.run")

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("first attempt ran %d jobs, want 1", n)
	}
	for i, delay := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour} {
		f.clk.Advance(delay - time.Second)
		if n := f.mustRunOnce(t); n != 0 {
			t.Fatalf("retry %d ran a second before its %v backoff ended", i+1, delay)
		}
		f.clk.Advance(time.Second)
		if n := f.mustRunOnce(t); n != 1 {
			t.Fatalf("retry %d did not run after its %v backoff", i+1, delay)
		}
	}

	job := f.mustJob(t, id)
	if job.status != "dead" || job.attempts != 5 || job.lastError != "site timed out" {
		t.Errorf("job = %+v, want dead after 5 attempts with last error %q", job, "site timed out")
	}
	counts := f.mustCountActions(t)
	if counts[actionlog.JobFailed] != 5 || counts[actionlog.JobDead] != 1 {
		t.Errorf("actions = %v, want 5 job.failed and 1 job.dead", counts)
	}
	f.clk.Advance(24 * time.Hour)
	if n := f.mustRunOnce(t); n != 0 || h.calls != 5 {
		t.Errorf("a dead job ran again: RunOnce=%d, handler calls=%d", n, h.calls)
	}
}

func TestFailedJobRecordsKindAndError(t *testing.T) {
	f := newFixture(t)
	f.q.Register("sitecheck.run", (&counter{err: errors.New("site timed out")}).handle)
	id := f.mustEnqueue(t, "sitecheck.run")
	f.mustRunOnce(t)

	entries, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.JobFailed}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d job.failed entries, want 1", len(entries))
	}
	e := entries[0]
	if e.Result != actionlog.ResultFailed || e.Reason != "site timed out" ||
		e.Detail["kind"] != "sitecheck.run" || e.Detail["job_id"] != float64(id) {
		t.Errorf("entry = %+v, want failed, reason %q, kind sitecheck.run, job_id %d", e, "site timed out", id)
	}
}

func TestMaxAttemptsLimitsRetries(t *testing.T) {
	f := newFixture(t)
	f.q.Register("lead.score", (&counter{err: errors.New("model busy")}).handle)
	id := f.mustEnqueue(t, "lead.score", jobs.MaxAttempts(2))

	f.mustRunOnce(t)
	f.clk.Advance(time.Minute)
	f.mustRunOnce(t)

	if job := f.mustJob(t, id); job.status != "dead" || job.attempts != 2 {
		t.Errorf("job = %+v, want dead after 2 attempts", job)
	}
}

func TestPermanentErrorIsDeadImmediately(t *testing.T) {
	f := newFixture(t)
	h := &counter{err: jobs.Permanent(errors.New("lead not found"))}
	f.q.Register("lead.score", h.handle)
	id := f.mustEnqueue(t, "lead.score")

	f.mustRunOnce(t)
	f.clk.Advance(24 * time.Hour)
	f.mustRunOnce(t)

	job := f.mustJob(t, id)
	if job.status != "dead" || job.attempts != 1 || job.lastError != "lead not found" {
		t.Errorf("job = %+v, want dead after 1 attempt with last error %q", job, "lead not found")
	}
	if h.calls != 1 {
		t.Errorf("handler called %d times, want 1", h.calls)
	}
	if got := f.mustCountActions(t)[actionlog.JobDead]; got != 1 {
		t.Errorf("got %d job.dead actions, want 1", got)
	}
}

func TestPanicIsRecoveredAsFailure(t *testing.T) {
	f := newFixture(t)
	f.q.Register("lead.score", func(context.Context, json.RawMessage) error { panic("nil map") })
	id := f.mustEnqueue(t, "lead.score")

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce ran %d jobs, want 1", n)
	}

	job := f.mustJob(t, id)
	if job.status != "queued" || job.attempts != 1 || !strings.Contains(job.lastError, "nil map") ||
		!job.runAt.Equal(t0.Add(time.Minute)) {
		t.Errorf("job = %+v, want queued for retry at +1m after 1 attempt, error mentioning the panic", job)
	}
	if got := f.mustCountActions(t)[actionlog.JobFailed]; got != 1 {
		t.Errorf("got %d job.failed actions, want 1", got)
	}
}

func TestDedupeKeyReturnsExistingJob(t *testing.T) {
	f := newFixture(t)
	var idWhileRunning int64
	f.q.Register("draft.sequence", func(ctx context.Context, _ json.RawMessage) error {
		var err error
		idWhileRunning, err = f.q.Enqueue(ctx, "draft.sequence", nil, jobs.DedupeKey("enrollment:7"))
		return err
	})

	first := f.mustEnqueue(t, "draft.sequence", jobs.DedupeKey("enrollment:7"))
	whileQueued := f.mustEnqueue(t, "draft.sequence", jobs.DedupeKey("enrollment:7"))
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce ran %d jobs, want 1: the duplicates must not be inserted", n)
	}

	if whileQueued != first || idWhileRunning != first {
		t.Errorf("ids = %d (queued), %d (running), want both %d", whileQueued, idWhileRunning, first)
	}
}

func TestDedupeKeyReusableAfterFinish(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status string
	}{
		{"done", nil, "done"},
		{"dead", jobs.Permanent(errors.New("lead not found")), "dead"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.q.Register("lead.score", (&counter{err: tc.err}).handle)
			first := f.mustEnqueue(t, "lead.score", jobs.DedupeKey("lead:1"))
			f.mustRunOnce(t)

			second := f.mustEnqueue(t, "lead.score", jobs.DedupeKey("lead:1"))

			if second == first {
				t.Fatalf("Enqueue after the job finished returned the finished job %d", first)
			}
			if job := f.mustJob(t, first); job.status != tc.status || job.dedupeKey.Valid {
				t.Errorf("finished job = %+v, want status %s with dedupe key cleared", job, tc.status)
			}
		})
	}
}

func TestUnknownKindIsDead(t *testing.T) {
	f := newFixture(t)
	id := f.mustEnqueue(t, "nobody.handles")

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce ran %d jobs, want 1", n)
	}

	if job := f.mustJob(t, id); job.status != "dead" || job.lastError != "no handler" {
		t.Errorf("job = %+v, want dead with last error %q", job, "no handler")
	}
}

func TestStaleRunningJobIsRequeuedOnStart(t *testing.T) {
	f := newFixture(t)
	h := &counter{}
	f.q.Register("lead.score", h.handle)
	stale := f.mustEnqueue(t, "lead.score")
	fresh := f.mustEnqueue(t, "lead.score")
	f.setRunning(t, stale, t0.Add(-16*time.Minute))
	f.setRunning(t, fresh, t0.Add(-5*time.Minute))

	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce ran %d jobs, want only the stale one", n)
	}

	if job := f.mustJob(t, stale); job.status != "done" || job.attempts != 0 {
		t.Errorf("stale job = %+v, want done with no attempt counted", job)
	}
	if job := f.mustJob(t, fresh); job.status != "running" {
		t.Errorf("recently locked job = %+v, want still running", job)
	}
}

func (f fixture) setRunning(t *testing.T, id int64, lockedAt time.Time) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(),
		`UPDATE jobs SET status = 'running', locked_at = ? WHERE id = ?`, store.Ms(lockedAt), id)
	if err != nil {
		t.Fatalf("marking job %d running: %v", id, err)
	}
}
