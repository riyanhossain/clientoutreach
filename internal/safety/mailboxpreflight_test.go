package safety_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// owner is the address the owner types to receive a preflight test.
const owner = "owner@example.net"

// testSend is a preflight test from mailbox id to the address `to`, as the
// email channel builds it: it has no lead and no message.
func testSend(id int64, to string) safety.Send {
	return safety.Send{Channel: "email", Action: "preflight_test", MailboxID: id, To: to}
}

// newTestEnv returns a pool env with the lead Example Dental at example.com
// and an own_server mailbox on send.example.net that has not passed its
// preflight, and that mailbox's id.
func newTestEnv(t *testing.T, opts ...safety.Option) (env, int64) {
	t.Helper()
	e := newPoolEnv(t, opts...)
	e.lead(t, "Example Dental", "example.com", "US")
	return e, e.addMailbox(t, "own_server", "sales@send.example.net", 0)
}

func TestPreflightTestOnlyToANonLeadAddress(t *testing.T) {
	cases := []struct {
		name, to string
		suppress *safety.Suppression
		reason   string
	}{
		{"the owner's own address", owner, nil, ""},
		{"a lead's address", to, nil, "preflight_to_lead"},
		{"another address at a lead's domain", "boss@example.com", nil, "preflight_to_lead"},
		{"a suppressed address", owner, &safety.Suppression{Kind: "email", Value: owner, Reason: "stop"}, "suppressed"},
		{"an address at a suppressed domain", owner, &safety.Suppression{Kind: "domain", Value: "example.net", Reason: "stop"}, "suppressed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, id := newTestEnv(t)
			if c.suppress != nil {
				e.suppress(t, *c.suppress)
			}

			checkReason(t, e.authorize(t, testSend(id, c.to)), c.reason)
		})
	}
}

func TestPreflightTestGoesOutsideTheCapsAndHours(t *testing.T) {
	e := newPoolEnvAt(t, at(21, 12, 0)) // Saturday, outside working hours
	id := e.addMailbox(t, "own_server", "sales@send.example.net", 0)
	s := testSend(id, owner)

	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "<test@send.example.net>")

	if n := e.count(t, "send_ledger"); n != 0 {
		t.Errorf("ledger rows = %d, want none: a test reaches no lead", n)
	}
	sent := e.actions(t, actionlog.PreflightTestSent)
	want := map[string]any{"mailbox_id": float64(id), "domain": "send.example.net"}
	if len(sent) != 1 || len(sent[0].Detail) != len(want) || sent[0].Detail["mailbox_id"] != want["mailbox_id"] ||
		sent[0].Detail["domain"] != want["domain"] || sent[0].LeadID != 0 {
		t.Errorf("preflight.test_sent actions = %+v, want one with only %v and no address", sent, want)
	}
	succeeded := e.actions(t, actionlog.SendSucceeded)
	if len(succeeded) != 1 || succeeded[0].Detail["action"] != "preflight_test" ||
		succeeded[0].Detail["domain"] != "send.example.net" {
		t.Errorf("send.succeeded actions = %+v, want one for the test", succeeded)
	}
	if got := e.mailbox(t, id).RampStartedAt; !got.IsZero() {
		t.Errorf("mailbox ramp started at %v, want unset: a test is not a send to a lead", got)
	}
}

func TestFailedPreflightTestRecordsWhy(t *testing.T) {
	e, id := newTestEnv(t)

	e.fail(t, e.begin(t, testSend(id, owner)), "login rejected")

	failed := e.actions(t, actionlog.SendFailed)
	if len(failed) != 1 || failed[0].Reason != "login rejected" || failed[0].Result != actionlog.ResultFailed ||
		failed[0].Detail["action"] != "preflight_test" {
		t.Errorf("send.failed actions = %+v, want one for the test with its reason", failed)
	}
}

func TestPreflightTestOncePerDomainPerHour(t *testing.T) {
	e, first := newTestEnv(t)
	second := e.addMailbox(t, "own_server", "news@send.example.net", 0)
	elsewhere := e.addMailbox(t, "own_server", "sales@mail.example.org", 0)
	e.confirm(t, e.begin(t, testSend(first, owner)), "<1@send.example.net>")
	e.clock.Advance(59 * time.Minute)

	d := e.authorize(t, testSend(second, owner))
	checkReason(t, d, "cap_reached")
	if want := t0.Add(time.Hour); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want an hour after the last test, %v", d.RetryAt, want)
	}
	if _, err := e.guard.Begin(t.Context(), testSend(second, owner)); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin within the hour = %v, want ErrNotNow", err)
	}
	checkReason(t, e.authorize(t, testSend(elsewhere, owner)), "") // another domain has its own hour

	e.clock.Advance(time.Minute)
	checkReason(t, e.authorize(t, testSend(second, owner)), "")
}

func TestPreflightTestAsksTheFleetButClaimsNothing(t *testing.T) {
	f := newFakeFleet()
	e, id := newTestEnv(t, safety.WithFleet(f))
	s := testSend(id, owner)

	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "<1@send.example.net>")
	if err := e.guard.SyncFleet(t.Context()); err != nil {
		t.Fatalf("SyncFleet: %v", err)
	}

	if len(f.checks) != 2 || f.checks[0].To != owner || f.checks[1].To != owner {
		t.Errorf("fleet checks = %+v, want Authorize's and Begin's for the test", f.checks)
	}
	if len(f.claims) != 0 {
		t.Errorf("fleet claims = %+v, want none: the owner's address is no contact", f.claims)
	}

	e.clock.Advance(time.Hour)
	f.answer = fleetclient.CheckResult{Reason: "held"}
	checkReason(t, e.authorize(t, testSend(id, owner)), "fleet_held")
	if _, err := e.guard.Begin(t.Context(), testSend(id, owner)); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin the fleet refuses = %v, want ErrNotNow", err)
	}
}

// The registry counts and pauses a mail server only for sends to people
// (fleetclient.CheckRequest), and refuses any other action named with one.
func TestPreflightTestAsksTheFleetWithoutNamingTheServer(t *testing.T) {
	f := newFakeFleet()
	e, own, _ := newFleetPoolEnv(t, f)

	checkReason(t, e.authorize(t, testSend(own, owner)), "")

	if len(f.checks) != 1 || f.checks[0].ServerIPv4 != "" || f.checks[0].Action != "" || f.checks[0].Day != "" {
		t.Errorf("fleet checks = %+v, want one for the test that names no server", f.checks)
	}
}

func TestPreflightTestFromAPausedMailboxRefused(t *testing.T) {
	e, id := newTestEnv(t)
	if err := e.pool.Pause(t.Context(), id, "login_rejected"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	checkReason(t, e.authorize(t, testSend(id, owner)), "mailbox_paused")
	if _, err := e.guard.Begin(t.Context(), testSend(id, owner)); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin from a paused mailbox = %v, want ErrNotNow", err)
	}
}

func TestPreflightTestNeedsAMailboxOfThePool(t *testing.T) {
	e := newEnv(t) // no pool

	if _, err := e.guard.Authorize(t.Context(), testSend(1, owner)); err == nil {
		t.Error("Authorize of a test without a pool succeeded, want an error")
	}
	if _, err := e.guard.Begin(t.Context(), testSend(1, owner)); err == nil {
		t.Error("Begin of a test without a pool succeeded, want an error")
	}
}

func TestResolvingAnUnknownTestIsAnError(t *testing.T) {
	e, _ := newTestEnv(t)

	if err := e.guard.Confirm(t.Context(), -999, "<1@send.example.net>"); err == nil {
		t.Error("Confirm of an unknown test succeeded, want an error")
	}
	if err := e.guard.Fail(t.Context(), -999, "timeout"); err == nil {
		t.Error("Fail of an unknown test succeeded, want an error")
	}
}
