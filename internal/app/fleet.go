package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// fleetOptions returns the one fleet client (shared by the guard and browser
// channels) and the guard's options for the fleet this bot belongs to: it
// asks the fleet, and checks the signals in sg for its browser channels. A
// bot that runs alone gets nil and no options.
func fleetOptions(sg *signals.Store) (*fleetclient.Client, []safety.Option, error) {
	c, err := fleetClient()
	if c == nil || err != nil {
		return nil, nil, err
	}
	return c, []safety.Option{safety.WithFleet(c), safety.WithSignals(sg)}, nil
}

// linkedIn returns the bot's LinkedIn channel through the fleet f, with the
// options that make the inbox read it and the runner send through it. A bot
// that runs alone (f nil) has none.
func linkedIn(f *fleetclient.Client) (*browser.Channel, []inbox.Option, []sequence.Option) {
	if f == nil {
		return nil, nil, nil
	}
	c := browser.New("linkedin", f)
	return c, []inbox.Option{inbox.WithFetcher(c)}, []sequence.Option{sequence.WithSender(c)}
}

// fleetClient returns the client for the fleet this bot belongs to, named by
// OUTREACH_FLEET_URL, OUTREACH_FLEET_TOKEN and OUTREACH_BOT_SLOT. Without
// OUTREACH_FLEET_URL the bot runs alone and it is nil. With it, a missing
// token or slot is an error rather than a bot that sends without the fleet's
// answer.
func fleetClient() (*fleetclient.Client, error) {
	url := os.Getenv("OUTREACH_FLEET_URL")
	if url == "" {
		return nil, nil
	}
	slot, err := strconv.Atoi(os.Getenv("OUTREACH_BOT_SLOT"))
	if err != nil || slot < 1 || slot > 5 {
		return nil, errors.New("OUTREACH_FLEET_URL is set, so OUTREACH_BOT_SLOT must be 1 to 5")
	}
	token := os.Getenv("OUTREACH_FLEET_TOKEN")
	if token == "" {
		return nil, errors.New("OUTREACH_FLEET_URL is set, so OUTREACH_FLEET_TOKEN must be set too")
	}
	return fleetclient.New(url, token, slot, &http.Client{}), nil
}

// scheduleFleetSync registers fleet.sync and runs it at start and every five
// minutes, for a bot in a fleet.
func scheduleFleetSync(q *jobs.Queue, g *safety.Guard) {
	q.Register("fleet.sync", func(ctx context.Context, _ json.RawMessage) error { return g.SyncFleet(ctx) })
	q.Schedule("fleet.sync", "fleet.sync", 5*time.Minute)
}
