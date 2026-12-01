package sequence_test

import (
	"context"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// The person on LinkedIn the browser tests contact, and the post of theirs
// the bot comments on.
const (
	alexHandle  = "in/alex-example"
	alexPostURN = "urn:li:activity:7001"
	alexPost    = "https://www.linkedin.com/feed/update/" + alexPostURN
	commentBody = "A calmer booking flow would help here."
)

// browserFleet is an in-process fleet for a bot with a LinkedIn account. It
// answers the guard's checks with check and accepts its claims, and gives the
// browser channel a lease, or leaseErr, and the act result, or actErr. Every
// call is noted in order.
type browserFleet struct {
	check    fleetclient.CheckResult
	leaseErr error
	result   fleetclient.ActResult
	actErr   error

	calls  []string
	acts   []fleetclient.Act
	claims []fleetclient.Claim
}

func newBrowserFleet() *browserFleet {
	return &browserFleet{check: fleetclient.CheckResult{Allowed: true},
		result: fleetclient.ActResult{ExternalID: alexPostURN}}
}

func (f *browserFleet) Check(context.Context, fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	f.calls = append(f.calls, "check")
	return f.check, nil
}

func (f *browserFleet) Suppress(context.Context, fleetclient.Suppression) error { return nil }

func (f *browserFleet) Claim(_ context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error) {
	f.calls = append(f.calls, "claim")
	f.claims = append(f.claims, c)
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (f *browserFleet) PauseServer(context.Context, fleetclient.ServerPause) error { return nil }

func (f *browserFleet) ResumeServer(context.Context, fleetclient.ServerPause) error { return nil }

func (f *browserFleet) Lease(context.Context) (fleetclient.Lease, error) {
	f.calls = append(f.calls, "lease")
	if f.leaseErr != nil {
		return fleetclient.Lease{}, f.leaseErr
	}
	return fleetclient.Lease{ID: "lease-1"}, nil
}

func (f *browserFleet) Release(context.Context, string) error {
	f.calls = append(f.calls, "release")
	return nil
}

func (f *browserFleet) Act(_ context.Context, a fleetclient.Act) (fleetclient.ActResult, error) {
	f.calls = append(f.calls, "act")
	f.acts = append(f.acts, a)
	if f.actErr != nil {
		return fleetclient.ActResult{}, f.actErr
	}
	return f.result, nil
}

func (f *browserFleet) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, nil
}

func (f *browserFleet) Accounts(context.Context) ([]fleetclient.Account, error) { return nil, nil }

// joinBrowserFleet rebuilds e as a bot of fleet f with a LinkedIn account:
// the guard asks f and checks signals, the runner sends LinkedIn's messages
// through a browser channel over f and email's as before, and LinkedIn is on.
func (e *env) joinBrowserFleet(t *testing.T, f *browserFleet) {
	t.Helper()
	e.build(safety.WithFleet(f), safety.WithSignals(signals.New(e.db, e.log, e.clock)))
	cfg := e.mail.Config
	cfg.Clock, cfg.Pool, cfg.Secrets = e.clock, e.pool, e.secrets
	e.runner = sequence.New(e.db, e.settings, e.messages, e.campaigns, e.leads, e.guard, email.New(cfg), e.jobs,
		e.notify, e.log, e.clock, e.refresher, e.pool, sequence.WithSender(browser.New("linkedin", f)))
	if err := e.guard.ResumeChannel(t.Context(), "linkedin"); err != nil {
		t.Fatalf("turning LinkedIn on: %v", err)
	}
}

// person stores Alex Example, a person on LinkedIn with the handle
// alexHandle, and returns the lead's id.
func (e *env) person(t *testing.T) int64 {
	t.Helper()
	l, _, err := e.leads.Upsert(t.Context(), leads.NewLead{Kind: "person", Name: "Alex Example", Source: "posts",
		SourceRef:  "linkedin:" + alexHandle,
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: alexHandle, Published: true}}})
	if err != nil {
		t.Fatalf("storing the person: %v", err)
	}
	return l.ID
}

// approvedComment stores the person, the intent_post signal of their post
// unless noSignal, and an approved comment on that post, as approving a
// social draft leaves it. It returns the lead's and the message's ids.
func (e *env) approvedComment(t *testing.T, noSignal bool) (leadID, id int64) {
	t.Helper()
	ctx := t.Context()
	leadID = e.person(t)
	if !noSignal {
		_, _, err := signals.New(e.db, e.log, e.clock).Record(ctx, signals.Signal{LeadID: leadID, Channel: "linkedin",
			Kind: "intent_post", URL: alexPost, Text: "Our booking flow loses people.", ExternalID: alexPostURN,
			At: e.clock.Now()})
		if err != nil {
			t.Fatalf("recording the signal: %v", err)
		}
	}
	id, err := e.messages.Insert(ctx, message.Message{LeadID: leadID, Channel: "linkedin",
		Direction: message.DirectionOut, Action: "comment", To: alexPost, Body: commentBody,
		Status: message.StatusApproved})
	if err != nil {
		t.Fatalf("inserting the comment: %v", err)
	}
	return leadID, id
}

// due runs a tick, which schedules message id at its channel's next slot on
// no mailbox, and moves the clock there.
func (e *env) due(t *testing.T, id int64) {
	t.Helper()
	e.tick(t)
	m := e.message(t, id)
	if m.Status != message.StatusScheduled || m.MailboxID != 0 {
		t.Fatalf("after a tick message %d is %q on mailbox %d, want scheduled on none", id, m.Status, m.MailboxID)
	}
	if d := m.ScheduledAt.Sub(e.clock.Now()); d > 0 {
		e.clock.Advance(d)
	}
}

// ledger returns message id's ledger rows: how many there are, and whether
// the last is confirmed or failed, with its external id.
func (e *env) ledger(t *testing.T, id int64) (rows int, confirmed, failed bool, externalID string) {
	t.Helper()
	err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*), COALESCE(MAX(confirmed_at IS NOT NULL), 0),
			COALESCE(MAX(failed_at IS NOT NULL), 0), COALESCE(MAX(external_id), '')
		FROM send_ledger WHERE message_id = ?`, id).Scan(&rows, &confirmed, &failed, &externalID)
	if err != nil {
		t.Fatalf("reading the ledger of message %d: %v", id, err)
	}
	return rows, confirmed, failed, externalID
}

// count returns the single integer query selects.
func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}
