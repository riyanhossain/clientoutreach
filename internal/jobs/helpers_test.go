package jobs_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

type fixture struct {
	q   *jobs.Queue
	db  *sql.DB
	clk *clock.Fake
	log *actionlog.Log
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	log := actionlog.New(db, clk)
	return fixture{q: jobs.New(db, clk, log), db: db, clk: clk, log: log}
}

// counter is a handler that counts its calls and returns err.
type counter struct {
	calls int
	err   error
}

func (c *counter) handle(context.Context, json.RawMessage) error {
	c.calls++
	return c.err
}

func (f fixture) mustEnqueue(t *testing.T, kind string, opts ...jobs.Option) int64 {
	t.Helper()
	id, err := f.q.Enqueue(t.Context(), kind, map[string]int64{"lead_id": 1}, opts...)
	if err != nil {
		t.Fatalf("Enqueue(%q): %v", kind, err)
	}
	return id
}

func (f fixture) mustRunOnce(t *testing.T) int {
	t.Helper()
	n, err := f.q.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	return n
}

// mustRunKilled runs due jobs as a process killed mid-job: a handler calls
// the cancel of ctx, so the run stops before that job's outcome is stored and
// the job is left running.
func (f fixture) mustRunKilled(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := f.q.RunOnce(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("killed RunOnce = %v, want it stopped before storing the outcome", err)
	}
}

// restart is a new queue over the same database, as after the process is
// started again.
func (f fixture) restart() fixture {
	f.q = jobs.New(f.db, f.clk, f.log)
	return f
}

// jobRow is the stored state of one job, read directly because status,
// attempts and run_at are not otherwise exposed per job.
type jobRow struct {
	status     string
	attempts   int
	runAt      time.Time
	lastError  string
	dedupeKey  sql.NullString
	finishedAt time.Time
}

func (f fixture) mustJob(t *testing.T, id int64) jobRow {
	t.Helper()
	var r jobRow
	var runAt int64
	var finishedAt sql.NullInt64
	err := f.db.QueryRowContext(t.Context(),
		`SELECT status, attempts, run_at, last_error, dedupe_key, finished_at FROM jobs WHERE id = ?`, id).
		Scan(&r.status, &r.attempts, &runAt, &r.lastError, &r.dedupeKey, &finishedAt)
	if err != nil {
		t.Fatalf("reading job %d: %v", id, err)
	}
	r.runAt = store.FromMs(runAt)
	r.finishedAt = store.FromMs(finishedAt.Int64)
	return r
}

func (f fixture) mustCountActions(t *testing.T) map[string]int {
	t.Helper()
	counts, err := f.log.CountByType(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("CountByType: %v", err)
	}
	return counts
}
