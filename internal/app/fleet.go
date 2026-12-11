package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
)

// errNoRegistry refuses an agent without its registry client: the guard
// asks the registry before every send (architecture-web §12).
var errNoRegistry = errors.New("an agent needs its registry client (config.Config.Registry); the guard asks it before every send")

// linkedIn returns the agent's LinkedIn channel through the registry f, with
// the options that make the inbox read it and the runner send through it.
func linkedIn(f fleetclient.Client) (*browser.Channel, []inbox.Option, []sequence.Option) {
	c := browser.New("linkedin", f)
	return c, []inbox.Option{inbox.WithFetcher(c)}, []sequence.Option{sequence.WithSender(c)}
}

// scheduleFleetSync registers fleet.sync and runs it at start and every five
// minutes.
func scheduleFleetSync(q *jobs.Queue, g *safety.Guard) {
	q.Register("fleet.sync", func(ctx context.Context, _ json.RawMessage) error { return g.SyncFleet(ctx) })
	q.Schedule("fleet.sync", "fleet.sync", 5*time.Minute)
}
