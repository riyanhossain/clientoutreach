package inbox_test

import (
	"context"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// The person on LinkedIn the browser tests read from, and the post of theirs
// the bot commented on.
const (
	alexHandle  = "in/alex-example"
	alexPostURN = "urn:li:activity:7001"
)

// fakeBrowser is a LinkedIn channel whose every read gives items, or err. It
// notes the time each read was from.
type fakeBrowser struct {
	items []channel.Inbound
	err   error
	since []time.Time
}

func (b *fakeBrowser) Name() string { return "linkedin" }

func (b *fakeBrowser) Health(context.Context) channel.Health { return channel.Health{Status: "ok"} }

func (b *fakeBrowser) Fetch(_ context.Context, since time.Time) ([]channel.Inbound, error) {
	b.since = append(b.since, since)
	return b.items, b.err
}

// sharedList is a fleet that allows every send and keeps what is shared with
// it: the do-not-contact list every bot reads.
type sharedList struct {
	suppressions []fleetclient.Suppression
}

func (f *sharedList) Check(context.Context, fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (f *sharedList) Suppress(_ context.Context, s fleetclient.Suppression) error {
	f.suppressions = append(f.suppressions, s)
	return nil
}

func (f *sharedList) Claim(context.Context, fleetclient.Claim) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (f *sharedList) PauseServer(context.Context, fleetclient.ServerPause) error { return nil }

func (f *sharedList) ResumeServer(context.Context, fleetclient.ServerPause) error { return nil }

// withBrowser rebuilds e's guard and inbox as a bot of fleet fl that reads
// LinkedIn through b as well as its mailboxes. LinkedIn stays off.
func (e *env) withBrowser(t *testing.T, b *fakeBrowser, fl safety.Fleet) {
	t.Helper()
	n := notify.New(e.db, e.clock, notify.WithRunner(func(string, ...string) error { return nil }))
	e.guard = safety.New(e.db, e.settings, e.log, n, e.clock, safety.WithFleet(fl),
		safety.WithSignals(signals.New(e.db, e.log, e.clock)))
	cfg := e.srv.Config
	cfg.Clock, cfg.Pool, cfg.Secrets = e.clock, e.pool, e.secrets
	cfg.IsBotThread = func(ctx context.Context, ids []string) bool { return e.inbox.IsBotThread(ctx, ids) }
	e.inbox = inbox.New(e.db, email.New(cfg), e.pool, e.messages, e.leads,
		campaign.New(e.db, e.settings, e.leads, e.guard, e.log, e.clock), e.guard, e.approvals, e.model, e.settings, n,
		jobs.New(e.db, e.clock, e.log), e.log, e.clock, inbox.WithFetcher(b))
}

// browserEnv is newEnv as a bot of fleet fl that reads LinkedIn through b,
// with LinkedIn on and Alex Example, contacted there, as lead alex.
func browserEnv(t *testing.T, b *fakeBrowser, fl safety.Fleet, replies ...string) (e *env, alex int64) {
	t.Helper()
	e = newEnv(t, replies...)
	e.withBrowser(t, b, fl)
	if err := e.guard.ResumeChannel(t.Context(), "linkedin"); err != nil {
		t.Fatalf("turning LinkedIn on: %v", err)
	}
	l, _, err := e.leads.Upsert(t.Context(), leads.NewLead{Kind: "person", Name: "Alex Example", Source: "posts",
		SourceRef:  "linkedin:" + alexHandle,
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: alexHandle, Published: true}}})
	if err != nil {
		t.Fatalf("storing the person: %v", err)
	}
	if err := e.leads.SetStage(t.Context(), l.ID, leads.StageContacted, "comment"); err != nil {
		t.Fatalf("contacting the person: %v", err)
	}
	return e, l.ID
}

// browserPoll runs inbox.browser and fails the test on error.
func (e *env) browserPoll(t *testing.T) {
	t.Helper()
	if err := e.inbox.HandleBrowserPoll(t.Context(), nil); err != nil {
		t.Fatalf("inbox.browser: %v", err)
	}
}

// cursor returns network's inbox cursor from browser_cursors.
func (e *env) cursor(t *testing.T, network string) time.Time {
	t.Helper()
	var cursors map[string]time.Time
	if err := e.settings.Get(t.Context(), "browser_cursors", &cursors); err != nil {
		t.Fatalf("reading browser_cursors: %v", err)
	}
	return cursors[network]
}

// signalsOf returns lead leadID's signals.
func (e *env) signalsOf(t *testing.T, leadID int64) []signals.Signal {
	t.Helper()
	sgs, err := signals.New(e.db, e.log, e.clock).ListByLead(t.Context(), leadID)
	if err != nil {
		t.Fatalf("listing signals: %v", err)
	}
	return sgs
}
