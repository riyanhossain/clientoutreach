package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const recentFailures = 20

// Stats describes the queue for the system screen.
type Stats struct {
	ByStatus       map[string]int
	OldestQueued   time.Duration // how long the longest-waiting due job has waited; 0 when none is due
	RecentFailures []Failure     // newest first
	Schedules      []ScheduleInfo
}

// Failure is one failed run of a job.
type Failure struct {
	JobID       int64
	Kind, Error string
	At          time.Time
}

// ScheduleInfo is one stored schedule. LastRunAt is zero before its first run.
type ScheduleInfo struct {
	Name, Kind           string
	Every                time.Duration
	LastRunAt, NextRunAt time.Time
}

// Stats returns job counts per status, the wait of the oldest due job, the
// last 20 failed runs and every schedule.
func (q *Queue) Stats(ctx context.Context) (Stats, error) {
	s := Stats{ByStatus: map[string]int{}}
	if err := q.countByStatus(ctx, s.ByStatus); err != nil {
		return Stats{}, err
	}

	now := q.clock.Now()
	var oldest sql.NullInt64
	err := q.db.QueryRowContext(ctx, `SELECT MIN(run_at) FROM jobs WHERE status = 'queued' AND run_at <= ?`,
		store.Ms(now)).Scan(&oldest)
	if err != nil {
		return Stats{}, fmt.Errorf("reading oldest queued job: %w", err)
	}
	if oldest.Valid {
		s.OldestQueued = now.Sub(store.FromMs(oldest.Int64))
	}

	entries, err := q.log.List(ctx, actionlog.Filter{Types: []string{actionlog.JobFailed}, Limit: recentFailures})
	if err != nil {
		return Stats{}, fmt.Errorf("reading recent failures: %w", err)
	}
	for _, e := range entries {
		id, _ := e.Detail["job_id"].(float64) // JSON numbers decode as float64
		kind, _ := e.Detail["kind"].(string)
		s.RecentFailures = append(s.RecentFailures, Failure{JobID: int64(id), Kind: kind, Error: e.Reason, At: e.At})
	}

	if s.Schedules, err = q.listSchedules(ctx); err != nil {
		return Stats{}, err
	}
	return s, nil
}

func (q *Queue) countByStatus(ctx context.Context, counts map[string]int) error {
	rows, err := q.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return fmt.Errorf("counting jobs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return fmt.Errorf("counting jobs: %w", err)
		}
		counts[status] = n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting jobs: %w", err)
	}
	return nil
}

func (q *Queue) listSchedules(ctx context.Context) ([]ScheduleInfo, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT name, kind, every_ms, next_run_at, last_run_at
		FROM schedules ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("listing schedules: %w", err)
	}
	defer rows.Close()
	var infos []ScheduleInfo
	for rows.Next() {
		var si ScheduleInfo
		var everyMs, nextRunAt int64
		var lastRunAt sql.NullInt64
		if err := rows.Scan(&si.Name, &si.Kind, &everyMs, &nextRunAt, &lastRunAt); err != nil {
			return nil, fmt.Errorf("listing schedules: %w", err)
		}
		si.Every = time.Duration(everyMs) * time.Millisecond
		si.NextRunAt, si.LastRunAt = store.FromMs(nextRunAt), store.FromMs(lastRunAt.Int64)
		infos = append(infos, si)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing schedules: %w", err)
	}
	return infos, nil
}
