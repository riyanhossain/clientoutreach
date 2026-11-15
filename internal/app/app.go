// Package app builds every package and runs them until shutdown.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Run takes the data directory's lock, builds the application, and runs the
// job queue and the dashboard until ctx is cancelled. Cancellation is a
// normal shutdown, so it returns nil.
func Run(ctx context.Context, cfg config.Config) error {
	return run(ctx, cfg, clock.Real{})
}

func run(ctx context.Context, cfg config.Config, c clock.Clock, notifyOpts ...notify.Option) error {
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()

	a, err := build(ctx, cfg, c, notifyOpts...)
	if err != nil {
		return fmt.Errorf("building app: %w", err)
	}
	defer a.db.Close()

	if err := a.start(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "outreach started", "addr", cfg.Addr, "data_dir", cfg.DataDir)
	return a.serve(ctx)
}

// start opens this run's uptime span and records system.started in one
// transaction, then tells the owner if the bot had not been running for long.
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

// serve runs the queue and the dashboard until ctx is cancelled or either
// fails, stops the other, and records system.stopped.
func (a *App) serve(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- a.jobs.Run(runCtx) }()
	go func() { done <- a.web.ListenAndServe(runCtx, a.addr) }()
	err := <-done
	cancel()
	err = errors.Join(err, <-done)

	stopped := actionlog.Entry{Type: actionlog.SystemStopped, Result: actionlog.ResultSuccess}
	if err != nil {
		stopped.Result, stopped.Reason = actionlog.ResultFailed, err.Error()
	}
	// ctx is usually cancelled by now, but the stop must still be written.
	if _, recErr := a.log.Record(context.WithoutCancel(ctx), stopped); recErr != nil {
		err = errors.Join(err, fmt.Errorf("recording stop: %w", recErr))
	}
	return err
}
