package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

type schedule struct {
	kind  string
	every time.Duration
}

// Schedule makes the queue enqueue one job of kind every interval. The row
// is stored when Run or RunOnce starts; a new schedule runs at once, and an
// existing one keeps its next run time.
//
// The next run is measured from when the schedule last ran, not from when it
// was due, so a schedule missed while the computer slept runs once on wake.
func (q *Queue) Schedule(name, kind string, every time.Duration) {
	q.schedules[name] = schedule{kind: kind, every: every}
}

func (q *Queue) syncSchedules(ctx context.Context) error {
	now := store.Ms(q.clock.Now())
	for name, s := range q.schedules {
		_, err := q.db.ExecContext(ctx, `INSERT INTO schedules (name, kind, every_ms, next_run_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET kind = excluded.kind, every_ms = excluded.every_ms`,
			name, s.kind, s.every.Milliseconds(), now)
		if err != nil {
			return fmt.Errorf("storing schedule %s: %w", name, err)
		}
	}
	return nil
}

// enqueueDueSchedules enqueues one job for each due schedule and moves its
// next run to now plus its interval, in one transaction per schedule. The
// dedupe key skips the job while the previous one is unfinished.
func (q *Queue) enqueueDueSchedules(ctx context.Context) error {
	now := q.clock.Now()
	for name, s := range q.schedules {
		err := store.InTx(ctx, q.db, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `UPDATE schedules SET next_run_at = ?, last_run_at = ?
				WHERE name = ? AND next_run_at <= ?`,
				store.Ms(now.Add(s.every)), store.Ms(now), name, store.Ms(now))
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return err
			}
			_, err = q.EnqueueTx(ctx, tx, s.kind, nil, DedupeKey("schedule:"+name))
			return err
		})
		if err != nil {
			return fmt.Errorf("running schedule %s: %w", name, err)
		}
	}
	return nil
}
