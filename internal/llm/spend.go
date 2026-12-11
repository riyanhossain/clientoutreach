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

// budgetError is ErrBudgetExceeded with the time the budget's next day
// starts.
type budgetError struct{ retryAt time.Time }

func (e budgetError) Error() string { return ErrBudgetExceeded.Error() }
func (e budgetError) Unwrap() error { return ErrBudgetExceeded }

// RetryAt is when the budget's next day starts, so the job queue can wait
// for it instead of counting the call as a failure.
func (e budgetError) RetryAt() time.Time { return e.retryAt }

// overBudget returns a budgetError once the spend since local midnight has
// reached the daily budget, and nil before. "Local" is the working-hours
// timezone, so the budget resets when the owner's day starts, not at UTC
// midnight.
func (o *openRouter) overBudget(ctx context.Context) (*budgetError, error) {
	wh, err := o.settings.WorkingHours(ctx)
	if err != nil {
		return nil, fmt.Errorf("checking llm budget: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return nil, fmt.Errorf("checking llm budget: %w", err)
	}
	y, m, d := o.clock.Now().In(loc).Date()
	spent, err := SpendSince(ctx, o.db, time.Date(y, m, d, 0, 0, 0, 0, loc))
	if err != nil {
		return nil, fmt.Errorf("checking llm budget: %w", err)
	}
	budget, err := o.settings.DailyBudgetMicros(ctx)
	if err != nil {
		return nil, fmt.Errorf("checking llm budget: %w", err)
	}
	if spent < budget {
		return nil, nil
	}
	return &budgetError{retryAt: time.Date(y, m, d+1, 0, 0, 0, 0, loc)}, nil
}
