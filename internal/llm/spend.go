package llm

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// SpendSince returns the total cost, in millionths of a US dollar, of the
// model calls made at or after since.
func SpendSince(ctx context.Context, db *sql.DB, since time.Time) (int64, error) {
	var total int64
	err := db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(cost_micros), 0) FROM llm_calls WHERE at >= ?`, store.Ms(since)).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("summing llm spend: %w", err)
	}
	return total, nil
}

// overBudget reports whether the spend since local midnight has reached the
// daily budget. "Local" is the working-hours timezone, so the budget resets
// when the owner's day starts, not at UTC midnight.
func (o *openRouter) overBudget(ctx context.Context) (bool, error) {
	wh, err := o.settings.WorkingHours(ctx)
	if err != nil {
		return false, fmt.Errorf("checking llm budget: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return false, fmt.Errorf("checking llm budget: %w", err)
	}
	y, m, d := o.clock.Now().In(loc).Date()
	spent, err := SpendSince(ctx, o.db, time.Date(y, m, d, 0, 0, 0, 0, loc))
	if err != nil {
		return false, fmt.Errorf("checking llm budget: %w", err)
	}
	budget, err := o.settings.DailyBudgetMicros(ctx)
	if err != nil {
		return false, fmt.Errorf("checking llm budget: %w", err)
	}
	return spent >= budget, nil
}
