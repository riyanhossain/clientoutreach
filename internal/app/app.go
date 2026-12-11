// Package app builds one agent's packages on its own data directory and runs
// its job queue. The host runs every agent this way, in one process
// (architecture-web §6.3).
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Run records the agent's start, runs its job queue until ctx is cancelled,
// and records its stop. The queue lets running jobs finish before Run
// returns, so the database can be closed then. Cancellation is a normal
// shutdown, so it returns nil.
func (a *App) Run(ctx context.Context) error {
	if err := a.start(ctx); err != nil {
		if ctx.Err() != nil {
			return nil // shut down before it started
		}
		return err
	}
	err := a.jobs.Run(ctx)
	if ctx.Err() != nil {
		err = nil // shut down while the queue was still starting
	}

	stopped := actionlog.Entry{Type: actionlog.SystemStopped, Result: actionlog.ResultSuccess}
	if err != nil {
		stopped.Result, stopped.Reason = actionlog.ResultFailed, err.Error()
	}
	// ctx is cancelled by now, but the stop must still be written.
	if _, recErr := a.log.Record(context.WithoutCancel(ctx), stopped); recErr != nil {
		err = errors.Join(err, fmt.Errorf("recording stop: %w", recErr))
	}
	return err
}

// start opens this run's uptime span and records system.started in one
// transaction, then tells the owner if the agent had not been running for
// long.
func (a *App) start(ctx context.Context) error {
	now := a.clock.Now()
	var gap time.Duration
	err := store.InTx(ctx, a.db, func(tx *sql.Tx) error {
		var err error
		if a.spanID, gap, err = openSpan(ctx, tx, now); err != nil {
			return err
		}
		_, err = a.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SystemStarted, Result: actionlog.ResultSuccess})
		return err
	})
	if err != nil {
		return fmt.Errorf("recording start: %w", err)
	}
	return a.alertIfNotRunning(ctx, gap)
}
