package safety_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// alertSend is an owner alert from mailbox id to the address `to`, as the
// alert job builds it: it has no lead and no message.
func alertSend(id int64, to string) safety.Send {
	return safety.Send{Channel: "email", Action: "owner_alert", MailboxID: id, To: to}
}

// newAlertEnv returns a pool env with the lead Example Dental at example.com
// and a Ready gmail mailbox on send.example.net, and that mailbox's id.
func newAlertEnv(t *testing.T, opts ...safety.Option) (env, int64) {
	t.Helper()
	e := newPoolEnv(t, opts...)
	e.lead(t, "Example Dental", "example.com", "US")
	return e, e.addMailbox(t, "gmail", "alerts@send.example.net", 0)
}

func TestOwnerAlertIsRefusedToALeadsAddress(t *testing.T) {
	for _, address := range []string{to, "boss@example.com"} { // the lead's address, and another at its domain
		t.Run(address, func(t *testing.T) {
			e, id := newAlertEnv(t)

			checkReason(t, e.authorize(t, alertSend(id, address)), "preflight_to_lead")
		})
	}
}

func TestOwnerAlertIsRefusedToASuppressedAddress(t *testing.T) {
	for _, s := range []safety.Suppression{
		{Kind: "email", Value: owner, Reason: "stop"},
		{Kind: "domain", Value: "example.net", Reason: "stop"},
	} {
		t.Run(s.Kind, func(t *testing.T) {
			e, id := newAlertEnv(t)
			e.suppress(t, s)

			checkReason(t, e.authorize(t, alertSend(id, owner)), "suppressed")
		})
	}
}

func TestOwnerAlertIsOutsideTheCapsAndWritesNoLedgerRow(t *testing.T) {
	e := newPoolEnvAt(t, at(21, 12, 0))         // Saturday, outside working hours
	e.setCap(t, "linkedin", "first_contact", 1) // email's caps are all 0
	id := e.addMailbox(t, "gmail", "alerts@send.example.net", 0)
	s := alertSend(id, owner)

	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "<alert@send.example.net>")

	if n := e.count(t, "send_ledger"); n != 0 {
		t.Errorf("ledger rows = %d, want none: an alert reaches no lead", n)
	}
	emailed := e.actions(t, actionlog.AlertEmailed)
	if len(emailed) != 1 || emailed[0].Detail["mailbox_id"] != float64(id) ||
		emailed[0].Detail["domain"] != "send.example.net" || len(emailed[0].Detail) != 2 || emailed[0].LeadID != 0 {
		t.Errorf("alert.emailed actions = %+v, want one with the mailbox and its domain, and no address", emailed)
	}
	succeeded := e.actions(t, actionlog.SendSucceeded)
	if len(succeeded) != 1 || succeeded[0].Detail["action"] != "owner_alert" {
		t.Errorf("send.succeeded actions = %+v, want one for the alert", succeeded)
	}
	if n := len(e.actions(t, actionlog.PreflightTestSent)); n != 0 {
		t.Errorf("preflight.test_sent actions = %d, want 0: an alert is not a test", n)
	}
	if got := e.mailbox(t, id).RampStartedAt; !got.IsZero() {
		t.Errorf("mailbox ramp started at %v, want unset: an alert is not a send to a lead", got)
	}
}

func TestFailedOwnerAlertRecordsWhy(t *testing.T) {
	e, id := newAlertEnv(t)

	e.fail(t, e.begin(t, alertSend(id, owner)), "timeout")

	failed := e.actions(t, actionlog.SendFailed)
	if len(failed) != 1 || failed[0].Reason != "timeout" || failed[0].Result != actionlog.ResultFailed ||
		failed[0].Detail["action"] != "owner_alert" {
		t.Errorf("send.failed actions = %+v, want one for the alert with its reason", failed)
	}
}

func TestOwnerAlertIsAtMostOneAnHour(t *testing.T) {
	e, first := newAlertEnv(t)
	other := e.addMailbox(t, "gmail", "alerts@mail.example.org", 0)
	e.confirm(t, e.begin(t, alertSend(first, owner)), "<1@send.example.net>")
	e.clock.Advance(59 * time.Minute)

	d := e.authorize(t, alertSend(other, owner)) // the hour is the agent's, not the mailbox's
	checkReason(t, d, "cap_reached")
	if want := t0.Add(time.Hour); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want an hour after the last alert, %v", d.RetryAt, want)
	}
	if _, err := e.guard.Begin(t.Context(), alertSend(other, owner)); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin within the hour = %v, want ErrNotNow", err)
	}
	checkReason(t, e.authorize(t, testSend(first, owner)), "") // a preflight test keeps its own hour

	e.clock.Advance(time.Minute)
	checkReason(t, e.authorize(t, alertSend(other, owner)), "")
}

func TestOwnerAlertFromAPausedOrUnreadyMailboxIsRefused(t *testing.T) {
	e, gmail := newAlertEnv(t)
	own := e.addMailbox(t, "own_server", "alerts@mail.example.org", 0)

	checkReason(t, e.authorize(t, alertSend(own, owner)), "mailbox_not_ready")
	checkReason(t, e.authorize(t, testSend(own, owner)), "") // unlike a preflight test

	if err := e.pool.Pause(t.Context(), gmail, "login_rejected"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	checkReason(t, e.authorize(t, alertSend(gmail, owner)), "mailbox_paused")
	if _, err := e.guard.Begin(t.Context(), alertSend(gmail, owner)); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin from a paused mailbox = %v, want ErrNotNow", err)
	}
}

// The registry counts a mail server's sends to people only, so an alert
// asks the fleet without naming the server and claims nothing.
func TestOwnerAlertAsksTheFleetWithoutNamingTheServer(t *testing.T) {
	f := newFakeFleet()
	e := newPoolEnv(t, safety.WithFleet(f))
	id := e.addMailbox(t, "own_server", "alerts@send.example.net", 0)
	e.passPreflight(t, "send.example.net")
	s := alertSend(id, owner)

	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "<1@send.example.net>")
	if err := e.guard.SyncFleet(t.Context()); err != nil {
		t.Fatalf("SyncFleet: %v", err)
	}

	if len(f.checks) != 2 || f.checks[0].ServerIPv4 != "" || f.checks[0].Action != "" || f.checks[1].ServerIPv4 != "" {
		t.Errorf("fleet checks = %+v, want Authorize's and Begin's, naming no server", f.checks)
	}
	if len(f.claims) != 0 {
		t.Errorf("fleet claims = %+v, want none", f.claims)
	}
}

func TestOwnerAlertNeedsAMailboxOfThePool(t *testing.T) {
	e := newEnv(t) // no pool

	if _, err := e.guard.Authorize(t.Context(), alertSend(1, owner)); err == nil {
		t.Error("Authorize of an alert without a pool succeeded, want an error")
	}
}
