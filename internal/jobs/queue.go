// Package jobs is the durable job queue. All background work runs as rows in
// the jobs table, so nothing is lost when the computer sleeps or the program
// restarts; schedules enqueue recurring work.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// backoff is the wait after each failed attempt; the last value repeats.
var backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

var errNoHandler = errors.New("no handler")

// Handler runs one job of a kind. The queue runs a job at least once, not
// exactly once: a handler may run again after a crash, a restart or a
// failed write of its outcome, so it must be safe to run more than once.
//
// An error with a RetryAt() time.Time method, such as the model budget's,
// is a wait, not a failure: the job runs again at that time, with no attempt
// counted.
type Handler func(ctx context.Context, payload json.RawMessage) error

// Queue stores, claims and runs jobs. Register handlers and schedules before
// calling Run or RunOnce.
type Queue struct {
	db        *sql.DB
	clock     clock.Clock
	log       *actionlog.Log
	handlers  map[string]Handler
	schedules map[string]schedule
	onDead    func(ctx context.Context, kind string, jobID int64)
}

// job is a claimed row.
type job struct {
	id                    int64
	kind                  string
	payload               string
	attempts, maxAttempts int
}

// New returns a Queue over db that takes time from c and records failures in
// l. It handles jobs.prune itself; schedule that kind to run it.
func New(db *sql.DB, c clock.Clock, l *actionlog.Log) *Queue {
	q := &Queue{db: db, clock: c, log: l, handlers: map[string]Handler{}, schedules: map[string]schedule{},
		onDead: func(context.Context, string, int64) {}}
	q.Register("jobs.prune", q.prune)
	return q
}

// OnDead sets fn to be called once for each job that dies, after the
// transaction that stores it as dead commits.
func (q *Queue) OnDead(fn func(ctx context.Context, kind string, jobID int64)) { q.onDead = fn }

// Register sets the handler for jobs of kind.
func (q *Queue) Register(kind string, h Handler) { q.handlers[kind] = h }

// Enqueue stores a job in its own transaction and returns its id. See EnqueueTx.
func (q *Queue) Enqueue(ctx context.Context, kind string, payload any, opts ...Option) (int64, error) {
	var id int64
	err := store.InTx(ctx, q.db, func(tx *sql.Tx) error {
		var err error
		id, err = q.EnqueueTx(ctx, tx, kind, payload, opts...)
		return err
	})
	return id, err
}

// EnqueueTx stores a queued job inside tx, with payload encoded as JSON, and
// returns its id. With DedupeKey it returns the unfinished job holding that
// key instead, if there is one.
func (q *Queue) EnqueueTx(ctx context.Context, tx *sql.Tx, kind string, payload any, opts ...Option) (int64, error) {
	now := q.clock.Now()
	o := enqueueOptions{runAt: now, maxAttempts: defaultMaxAttempts}
	for _, opt := range opts {
		opt(&o)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("enqueueing %s: encoding payload: %w", kind, err)
	}

	var dedupeKey any
	if o.dedupeKey != "" {
		dedupeKey = o.dedupeKey
		// Finishing a job clears its key, so a row that still holds it is
		// queued or running.
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM jobs WHERE dedupe_key = ?`, o.dedupeKey).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("enqueueing %s: checking dedupe key: %w", kind, err)
		}
	}

	res, err := tx.ExecContext(ctx, `INSERT INTO jobs
		(kind, payload_json, status, run_at, attempts, max_attempts, last_error, dedupe_key, created_at)
		VALUES (?, ?, 'queued', ?, 0, ?, '', ?, ?)`,
		kind, string(body), store.Ms(o.runAt), o.maxAttempts, dedupeKey, store.Ms(now))
	if err != nil {
		return 0, fmt.Errorf("enqueueing %s: %w", kind, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("enqueueing %s: reading id: %w", kind, err)
	}
	return id, nil
}

// RunOnce starts like Run, enqueues every due schedule, then runs every due
// job one at a time, oldest run_at first, and returns how many ran. It is
// for tests and must not overlap Run.
func (q *Queue) RunOnce(ctx context.Context) (int, error) {
	if err := q.start(ctx); err != nil {
		return 0, err
	}
	if err := q.enqueueDueSchedules(ctx); err != nil {
		return 0, err
	}
	n := 0
	for {
		j, ok, err := q.claim(ctx)
		if err != nil || !ok {
			return n, err
		}
		n++
		if err := q.execute(ctx, j); err != nil {
			return n, err
		}
	}
}

// start returns every running job to the queue, without counting an
// attempt, and stores the registered schedules. One process holds a data
// directory, so a job still running at start was left by one that stopped.
func (q *Queue) start(ctx context.Context) error {
	_, err := q.db.ExecContext(ctx, `UPDATE jobs SET status = 'queued', locked_at = NULL WHERE status = 'running'`)
	if err != nil {
		return fmt.Errorf("requeueing running jobs: %w", err)
	}
	return q.syncSchedules(ctx)
}

// claim marks the due job with the oldest run_at as running and returns it.
// It is one statement, so two claims never take the same job.
func (q *Queue) claim(ctx context.Context) (job, bool, error) {
	now := store.Ms(q.clock.Now())
	var j job
	err := q.db.QueryRowContext(ctx, `UPDATE jobs SET status = 'running', locked_at = ?
		WHERE id = (SELECT id FROM jobs WHERE status = 'queued' AND run_at <= ? ORDER BY run_at, id LIMIT 1)
		RETURNING id, kind, payload_json, attempts, max_attempts`, now, now).
		Scan(&j.id, &j.kind, &j.payload, &j.attempts, &j.maxAttempts)
	if errors.Is(err, sql.ErrNoRows) {
		return job{}, false, nil
	}
	if err != nil {
		return job{}, false, fmt.Errorf("claiming job: %w", err)
	}
	return j, true, nil
}

// execute runs j's handler and stores the outcome. The returned error is
// about storing the outcome; the handler's own error is in the job row.
func (q *Queue) execute(ctx context.Context, j job) error {
	runErr := Permanent(errNoHandler)
	if h, ok := q.handlers[j.kind]; ok {
		runErr = call(ctx, h, j)
	}
	dead, err := q.finish(ctx, j, runErr)
	if err != nil {
		return fmt.Errorf("finishing job %d (%s): %w", j.id, j.kind, err)
	}
	if dead {
		q.onDead(ctx, j.kind, j.id)
	}
	return nil
}

// call runs h, turning a panic into an error so one bad job cannot stop the
// queue.
func call(ctx context.Context, h Handler, j job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "job panicked", "job_id", j.id, "kind", j.kind, "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, json.RawMessage(j.payload))
}

// finish stores the outcome of one run, with its actions, in one
// transaction, and reports whether the job is now dead.
func (q *Queue) finish(ctx context.Context, j job, runErr error) (dead bool, err error) {
	now := q.clock.Now()
	var wait interface{ RetryAt() time.Time }
	if errors.As(runErr, &wait) {
		_, err = q.db.ExecContext(ctx, `UPDATE jobs SET status = 'queued', last_error = ?, run_at = ?,
			locked_at = NULL WHERE id = ?`, runErr.Error(), store.Ms(wait.RetryAt()), j.id)
		return false, err
	}
	attempts := j.attempts + 1
	var perm *permanentError
	dead = runErr != nil && (attempts >= j.maxAttempts || errors.As(runErr, &perm))
	return dead, store.InTx(ctx, q.db, func(tx *sql.Tx) error {
		if runErr == nil {
			_, err := tx.ExecContext(ctx, `UPDATE jobs SET status = 'done', finished_at = ?,
				locked_at = NULL, dedupe_key = NULL WHERE id = ?`, store.Ms(now), j.id)
			return err
		}

		var err error
		if dead {
			_, err = tx.ExecContext(ctx, `UPDATE jobs SET status = 'dead', attempts = ?, last_error = ?,
				finished_at = ?, locked_at = NULL, dedupe_key = NULL WHERE id = ?`,
				attempts, runErr.Error(), store.Ms(now), j.id)
		} else {
			wait := backoff[min(attempts, len(backoff))-1]
			_, err = tx.ExecContext(ctx, `UPDATE jobs SET status = 'queued', attempts = ?, last_error = ?,
				run_at = ?, locked_at = NULL WHERE id = ?`,
				attempts, runErr.Error(), store.Ms(now.Add(wait)), j.id)
		}
		if err != nil {
			return err
		}

		detail := map[string]any{"job_id": j.id, "kind": j.kind, "attempt": attempts}
		failed := actionlog.Entry{Type: actionlog.JobFailed, Result: actionlog.ResultFailed, Reason: runErr.Error(), Detail: detail}
		if _, err := q.log.RecordTx(ctx, tx, failed); err != nil {
			return err
		}
		if dead {
			failed.Type = actionlog.JobDead
			if _, err := q.log.RecordTx(ctx, tx, failed); err != nil {
				return err
			}
		}
		return nil
	})
}

// permanentError marks a failure that retrying cannot fix.
type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// Permanent wraps err so the job is dead at once instead of retried. A
// handler returns it for failures that retrying cannot fix, such as a
// payload naming a row that no longer exists.
func Permanent(err error) error { return &permanentError{err: err} }
