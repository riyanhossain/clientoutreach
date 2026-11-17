package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const (
	pollInterval = 30 * time.Second
	// unreachableAfter failed reads in a row mark an instance unreachable.
	unreachableAfter = 3
)

// Slot is what the fleet knows about one registered bot.
type Slot struct {
	Bot fleet.Bot
	// ContainerState is Docker's state of the bot's container ("running",
	// "exited", …), empty when Docker did not list it.
	ContainerState string
	Summary        *fleetclient.Summary // the newest summary read; nil until one is
	SummaryAge     time.Duration        // how long ago Summary was read
	Unreachable    bool                 // the last three reads failed
	Resources      *fleet.Sample        // the latest resource reading; nil until one is
}

type instanceState struct {
	summary     *fleetclient.Summary
	readAt      time.Time
	failures    int
	unreachable bool
}

// Snapshot returns one Slot per registered bot, in slot order.
func (a *App) Snapshot(ctx context.Context) ([]Slot, error) {
	bots, err := a.store.Bots(ctx)
	if err != nil {
		return nil, err
	}
	latest := a.sampler.Latest()
	now := a.clock.Now()

	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Slot, 0, len(bots))
	for _, b := range bots {
		s := Slot{Bot: b, ContainerState: a.containers[b.Container]}
		if st, ok := a.instances[b.Slot]; ok {
			s.Unreachable = st.unreachable
			if st.summary != nil {
				sum := *st.summary
				s.Summary, s.SummaryAge = &sum, now.Sub(st.readAt)
			}
		}
		if sample, ok := latest[b.Container]; ok {
			s.Resources = &sample
		}
		out = append(out, s)
	}
	return out, nil
}

// Samples returns the resource samples of container taken since since,
// oldest first.
func (a *App) Samples(ctx context.Context, container string, since time.Time) ([]fleet.Sample, error) {
	return a.store.Samples(ctx, container, since)
}

// Refresh runs one poll round and one sampler round, as Run's tickers do, so
// a test can drive the fleet without waiting for them.
func (a *App) Refresh(ctx context.Context) {
	a.pollRound(ctx)
	a.sampler.RunOnce(ctx)
}

func (a *App) poll(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		a.pollRound(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// pollRound refreshes the containers' states and reads the summary of every
// registered bot whose container is running.
func (a *App) pollRound(ctx context.Context) {
	if err := a.listContainers(ctx); err != nil {
		slog.WarnContext(ctx, "listing containers", "err", err)
		return
	}
	bots, err := a.store.Bots(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "reading the bot register", "err", err)
		return
	}
	for _, b := range bots {
		if a.containerState(b.Container) != "running" {
			continue
		}
		sum, err := a.readSummary(ctx, b.Slot)
		a.recordRead(ctx, b.Slot, sum, err)
	}
}

// recordRead keeps a good summary, or counts a failure, and records the
// instance.unreachable and instance.reachable events as the state changes.
func (a *App) recordRead(ctx context.Context, slot int, sum fleetclient.Summary, readErr error) {
	a.mu.Lock()
	st, ok := a.instances[slot]
	if !ok {
		st = &instanceState{}
		a.instances[slot] = st
	}
	event := ""
	if readErr != nil {
		st.failures++
		if st.failures >= unreachableAfter && !st.unreachable {
			st.unreachable, event = true, "instance.unreachable"
		}
	} else {
		st.summary, st.readAt, st.failures = &sum, a.clock.Now(), 0
		if st.unreachable {
			st.unreachable, event = false, "instance.reachable"
		}
	}
	a.mu.Unlock()

	if event == "" {
		return
	}
	if readErr != nil {
		slog.WarnContext(ctx, "a bot stopped answering", "slot", slot, "err", readErr)
	}
	if err := a.store.RecordEvent(ctx, event, slot, nil); err != nil {
		slog.ErrorContext(ctx, "recording "+event, "slot", slot, "err", err)
	}
}

// forget drops what the poller heard from slot, so a bot created in a slot
// never shows the summary of the bot archived from it.
func (a *App) forget(slot int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.instances, slot)
}
