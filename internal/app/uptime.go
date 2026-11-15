package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// notRunningAfter is the longest gap since the last heartbeat that a start
// passes over silently. Overnight sleep stays under it; a day off does not.
const notRunningAfter = 6 * time.Hour

// openSpan inserts this run's uptime span inside tx and returns its id and
// the time since the previous span was last seen, or 0 on the first run.
func openSpan(ctx context.Context, tx *sql.Tx, now time.Time) (int64, time.Duration, error) {
	var lastSeen sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(last_seen_at) FROM uptime_spans`).Scan(&lastSeen); err != nil {
		return 0, 0, fmt.Errorf("reading the last uptime span: %w", err)
	}
	var gap time.Duration
	if lastSeen.Valid {
		gap = now.Sub(store.FromMs(lastSeen.Int64))
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO uptime_spans (started_at, last_seen_at) VALUES (?, ?)`,
		store.Ms(now), store.Ms(now))
	if err != nil {
		return 0, 0, fmt.Errorf("opening uptime span: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, 0, fmt.Errorf("opening uptime span: %w", err)
	}
	return id, gap, nil
}

// alertIfNotRunning raises a not_running alert when gap is longer than
// notRunningAfter. The gap is in the title, so each long gap gets its own
// alert instead of being merged with an earlier unread one.
func (a *App) alertIfNotRunning(ctx context.Context, gap time.Duration) error {
	if gap <= notRunningAfter {
		return nil
	}
	length := hoursMinutes(gap)
	return a.notify.Alert(ctx, notify.KindNotRunning, "Outreach was not running for "+length,
		"No heartbeat was recorded for "+length+" before outreach started again, so nothing ran in that time.", 0)
}

// heartbeat is the system.heartbeat handler. It marks this run as alive and
// checks the day's model spend.
func (a *App) heartbeat(ctx context.Context, _ json.RawMessage) error {
	now := a.clock.Now()
	if _, err := a.db.ExecContext(ctx, `UPDATE uptime_spans SET last_seen_at = ? WHERE id = ?`,
		store.Ms(now), a.spanID); err != nil {
		return fmt.Errorf("extending uptime span: %w", err)
	}
	return a.checkBudget(ctx, now)
}

// checkBudget raises a budget_reached alert once today's model spend reaches
// the daily budget. The title never changes, so the notifier keeps it to one
// alert while it is unread. "Today" starts at midnight in the working-hours
// timezone, the same day the llm package's budget uses.
func (a *App) checkBudget(ctx context.Context, now time.Time) error {
	wh, err := a.settings.WorkingHours(ctx)
	if err != nil {
		return fmt.Errorf("checking budget: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return fmt.Errorf("checking budget: %w", err)
	}
	y, m, d := now.In(loc).Date()
	spent, err := llm.SpendSince(ctx, a.db, time.Date(y, m, d, 0, 0, 0, 0, loc))
	if err != nil {
		return fmt.Errorf("checking budget: %w", err)
	}
	budget, err := a.settings.DailyBudgetMicros(ctx)
	if err != nil {
		return fmt.Errorf("checking budget: %w", err)
	}
	if spent < budget {
		return nil
	}
	return a.notify.Alert(ctx, notify.KindBudgetReached, "Daily model budget reached",
		fmt.Sprintf("Model calls today cost %s, which reaches the daily budget of %s. No more model calls are made until tomorrow.",
			dollars(spent), dollars(budget)), 0)
}

// hoursMinutes is d rounded down to the minute, as "8 h 0 min".
func hoursMinutes(d time.Duration) string {
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}

func dollars(micros int64) string {
	return fmt.Sprintf("$%.2f", float64(micros)/1e6)
}
