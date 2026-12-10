package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// fleetOptions returns the guard's options for the registry r this agent
// belongs to: it asks r, and checks the signals in sg for its browser
// channels. An agent without a registry works alone and gets none.
func fleetOptions(r fleetclient.Client, sg *signals.Store) []safety.Option {
	if r == nil {
		return nil
	}
	return []safety.Option{safety.WithFleet(r), safety.WithSignals(sg)}
}

// linkedIn returns the agent's LinkedIn channel through the registry f, with
// the options that make the inbox read it and the runner send through it. An
// agent without a registry (f nil) has none.
func linkedIn(f fleetclient.Client) (*browser.Channel, []inbox.Option, []sequence.Option) {
	if f == nil {
		return nil, nil, nil
	}
	c := browser.New("linkedin", f)
	return c, []inbox.Option{inbox.WithFetcher(c)}, []sequence.Option{sequence.WithSender(c)}
}

// scheduleFleetSync registers fleet.sync and runs it at start and every five
// minutes, for an agent with a registry.
func scheduleFleetSync(q *jobs.Queue, g *safety.Guard) {
	q.Register("fleet.sync", func(ctx context.Context, _ json.RawMessage) error { return g.SyncFleet(ctx) })
	q.Schedule("fleet.sync", "fleet.sync", 5*time.Minute)
}
