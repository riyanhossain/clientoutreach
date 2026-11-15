package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	maxRunning    = 4
	shutdownGrace = 30 * time.Second
)

// Run starts the queue, then every second enqueues due schedules and runs
// due jobs, up to four at once, until ctx is cancelled. It then waits up to
// 30 seconds for running handlers and returns nil. A handler still running
// after that keeps its job running; the next start requeues it once its lock
// is stale.
func (q *Queue) Run(ctx context.Context) error {
	if err := q.start(ctx); err != nil {
		return err
	}
	// Handlers outlive ctx so a shutdown lets them finish and store their
	// outcome; they are cancelled only when the grace period ends.
	runCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()

	slots := make(chan struct{}, maxRunning)
	var wg sync.WaitGroup
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := q.dispatch(runCtx, slots, &wg); err != nil {
			slog.ErrorContext(ctx, "running jobs", "err", err)
		}
		select {
		case <-ctx.Done():
			waitFor(&wg, shutdownGrace)
			return nil
		case <-ticker.C:
		}
	}
}

// dispatch enqueues due schedules, then starts due jobs while a slot is free.
func (q *Queue) dispatch(ctx context.Context, slots chan struct{}, wg *sync.WaitGroup) error {
	if err := q.enqueueDueSchedules(ctx); err != nil {
		return err
	}
	for {
		select {
		case slots <- struct{}{}:
		default:
			return nil
		}
		j, ok, err := q.claim(ctx)
		if err != nil || !ok {
			<-slots
			return err
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := q.execute(ctx, j); err != nil {
				slog.ErrorContext(ctx, "storing job outcome", "job_id", j.id, "kind", j.kind, "err", err)
			}
		})
	}
}

func waitFor(wg *sync.WaitGroup, limit time.Duration) {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}
