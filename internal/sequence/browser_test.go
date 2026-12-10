package sequence_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

func TestApprovedCommentGoesThroughTheGuard(t *testing.T) {
	f := newBrowserFleet()
	e := newEnv(t)
	e.joinBrowserFleet(t, f)
	leadID, id := e.approvedComment(t, false)
	e.due(t, id)

	e.mustSend(t, id)

	// Authorize and Begin each ask the fleet; the channel leases, acts and
	// releases; Confirm claims the handle.
	if want := []string{"check", "check", "lease", "act", "release", "claim"}; !slices.Equal(f.calls, want) {
		t.Errorf("fleet calls = %v, want %v", f.calls, want)
	}
	wantAct := fleetclient.Act{LeaseID: "lease-1", Network: "linkedin", Action: "comment", Handle: alexHandle,
		Target: alexPost, Text: commentBody, MessageID: id}
	if len(f.acts) != 1 || f.acts[0] != wantAct {
		t.Errorf("acts = %+v, want %+v", f.acts, wantAct)
	}
	if len(f.claims) != 1 || f.claims[0].Channel != "linkedin" || f.claims[0].Handle != alexHandle {
		t.Errorf("claims = %+v, want one for %s on linkedin", f.claims, alexHandle)
	}
	if rows, confirmed, _, ext := e.ledger(t, id); rows != 1 || !confirmed || ext != alexPostURN {
		t.Errorf("ledger: %d rows, confirmed %v, external id %q; want 1 confirmed with %q", rows, confirmed, ext, alexPostURN)
	}
	if m := e.message(t, id); m.Status != message.StatusSent || m.ExternalID != alexPostURN || m.MailboxID != 0 {
		t.Errorf("comment = %q with %q on mailbox %d, want sent with %q on none", m.Status, m.ExternalID, m.MailboxID, alexPostURN)
	}
	for _, typ := range []string{actionlog.SendAttempted, actionlog.SendSucceeded} {
		if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = ? AND lead_id = ? AND channel = 'linkedin'`,
			typ, leadID); n != 1 {
			t.Errorf("%d %s actions, want 1", n, typ)
		}
	}
	if s := e.leadStage(t, leadID); s != leads.StageContacted {
		t.Errorf("lead stage = %q, want contacted", s)
	}
	if e.refresher.calls != 0 || len(e.mail.Sent()) != 0 {
		t.Errorf("mailbox refreshed %d times and %d emails sent, want none: a browser send skips the mailbox",
			e.refresher.calls, len(e.mail.Sent()))
	}
}

func TestBusyEnvironmentReschedules(t *testing.T) {
	f := newBrowserFleet()
	e := newEnv(t)
	e.joinBrowserFleet(t, f)
	_, id := e.approvedComment(t, false)
	e.due(t, id)

	// Three turns of another holder fail nothing for good: each waits for
	// the refusal's retry time.
	for i := range 3 {
		retryAt := e.clock.Now().Add(7 * time.Minute)
		f.leaseErr = &fleetclient.Refusal{Reason: "lease_held", HolderAgentID: "ag_dddddddddddd", RetryAt: retryAt}

		e.mustSend(t, id)

		if m := e.message(t, id); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(retryAt) {
			t.Fatalf("busy %d: comment is %q at %v, want scheduled at %v", i, m.Status, m.ScheduledAt, retryAt)
		}
		if rows, _, failed, _ := e.ledger(t, id); rows != 1 || !failed {
			t.Fatalf("busy %d: ledger has %d rows, failed %v; want its one row failed", i, rows, failed)
		}
		e.clock.Advance(7 * time.Minute)
	}
	if slices.Contains(f.calls, "act") {
		t.Fatalf("fleet calls = %v, want no act while the environment is busy", f.calls)
	}

	// A definite refusal after them is the first real failure: it tries again
	// an hour later instead of ending the comment.
	f.leaseErr, f.actErr = nil, &fleetclient.Refusal{Reason: "not_sent"}
	e.mustSend(t, id)
	if m := e.message(t, id); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(e.clock.Now().Add(time.Hour)) {
		t.Fatalf("after a refused act the comment is %q at %v, want scheduled an hour on", m.Status, m.ScheduledAt)
	}

	e.clock.Advance(time.Hour)
	f.actErr = nil
	e.mustSend(t, id)

	if rows, confirmed, _, _ := e.ledger(t, id); rows != 1 || !confirmed {
		t.Errorf("ledger has %d rows, confirmed %v; want Begin to reuse the one row and confirm it", rows, confirmed)
	}
}

func TestUnknownOutcomeIsShownNotRetried(t *testing.T) {
	f := newBrowserFleet()
	f.actErr = errors.New("the connection dropped after the final click")
	e := newEnv(t)
	e.joinBrowserFleet(t, f)
	leadID, id := e.approvedComment(t, false)
	e.due(t, id)

	e.mustSend(t, id)
	e.clock.Advance(5 * time.Minute)
	e.tick(t)
	e.tick(t)
	e.mustSend(t, id)

	if m := e.message(t, id); m.Status != message.StatusSending {
		t.Errorf("comment is %q, want sending until the owner resolves it", m.Status)
	}
	if rows, confirmed, failed, _ := e.ledger(t, id); rows != 1 || confirmed || failed {
		t.Errorf("ledger: %d rows, confirmed %v, failed %v; want one open row", rows, confirmed, failed)
	}
	if n := strings.Count(strings.Join(f.calls, " "), "act"); n != 1 {
		t.Errorf("%d acts, want 1: an unknown outcome is never retried", n)
	}
	alerts := e.alerts(t, notify.KindNeedsReview)
	if len(alerts) != 1 {
		t.Fatalf("%d needs_review alerts, want 1", len(alerts))
	}
	want := "The comment to Alex Example on linkedin was interrupted before the network confirmed it. " +
		"It will not be retried: check linkedin, then mark it sent or not sent on the Channels screen."
	if a := alerts[0]; a.LeadID != leadID || a.Body != want {
		t.Errorf("alert = %+v, want body %q for lead %d", a, want, leadID)
	}
}

func TestNoSignalCancels(t *testing.T) {
	f := newBrowserFleet()
	e := newEnv(t)
	e.joinBrowserFleet(t, f)
	_, id := e.approvedComment(t, true)
	e.due(t, id)

	e.mustSend(t, id)

	if m := e.message(t, id); m.Status != message.StatusCancelled {
		t.Errorf("comment is %q, want cancelled", m.Status)
	}
	if len(f.calls) != 0 {
		t.Errorf("fleet calls = %v, want none", f.calls)
	}
	if rows, _, _, _ := e.ledger(t, id); rows != 0 {
		t.Errorf("%d ledger rows, want none", rows)
	}
}

func TestStoppedAccountWaits(t *testing.T) {
	cases := []struct {
		reason string
		want   time.Time // when the comment is scheduled afterwards
	}{
		{"account_stopped", t0},
		{"account_not_live", t0},
		{"account_cap", at(17, 9, 0)}, // the next local day's working window
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			f := newBrowserFleet()
			f.check = fleetclient.CheckResult{Reason: c.reason}
			e := newEnv(t)
			e.joinBrowserFleet(t, f)
			_, id := e.approvedComment(t, false)
			e.due(t, id)

			e.mustSend(t, id)

			if m := e.message(t, id); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(c.want) {
				t.Errorf("comment is %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, c.want)
			}
			if slices.Contains(f.calls, "lease") {
				t.Errorf("fleet calls = %v, want no lease", f.calls)
			}
		})
	}
}

func TestChallengeStopsTheChannelWithOneAlert(t *testing.T) {
	for _, reason := range []string{"challenge", "page_changed"} {
		t.Run(reason, func(t *testing.T) {
			f := newBrowserFleet()
			f.actErr = &fleetclient.Refusal{Reason: reason}
			e := newEnv(t)
			e.joinBrowserFleet(t, f)
			_, id := e.approvedComment(t, false)
			e.due(t, id)

			e.mustSend(t, id)
			e.clock.Advance(time.Hour)
			e.mustSend(t, id)

			st, err := e.guard.ChannelState(t.Context(), "linkedin")
			if err != nil {
				t.Fatalf("reading the channel state: %v", err)
			}
			if st.Status != "stopped" {
				t.Errorf("linkedin is %q, want stopped", st.Status)
			}
			if a := e.alerts(t, notify.KindChannelStopped); len(a) != 1 {
				t.Errorf("%d channel_stopped alerts, want 1", len(a))
			}
			if n := strings.Count(strings.Join(f.calls, " "), "act"); n != 1 {
				t.Errorf("%d acts, want 1: nothing more goes out on a stopped channel", n)
			}
		})
	}
}

func TestConfirmedBrowserSendLeavesALeadFurtherAlong(t *testing.T) {
	e := newEnv(t)
	e.joinBrowserFleet(t, newBrowserFleet())
	leadID, id := e.approvedComment(t, false)
	if err := e.leads.SetStage(t.Context(), leadID, leads.StageReplied, "reply"); err != nil {
		t.Fatalf("moving the lead to replied: %v", err)
	}
	e.due(t, id)

	e.mustSend(t, id)

	if s := e.leadStage(t, leadID); s != leads.StageReplied {
		t.Errorf("lead stage = %q, want replied", s)
	}
}

func TestMessageWithoutItsChannelIsNotSent(t *testing.T) {
	e := newEnv(t) // a bot outside a fleet: no LinkedIn sender
	if err := e.guard.ResumeChannel(t.Context(), "linkedin"); err != nil {
		t.Fatalf("turning LinkedIn on: %v", err)
	}
	_, id := e.approvedComment(t, false)
	e.due(t, id)

	if err := e.send(t, id); err == nil {
		t.Fatal("message.send succeeded, want an error: there is no linkedin channel to send through")
	}
	if rows, _, _, _ := e.ledger(t, id); rows != 0 || len(e.mail.Sent()) != 0 {
		t.Errorf("%d ledger rows and %d emails, want none", rows, len(e.mail.Sent()))
	}
}

func TestEmailSendsAndReadsUnchanged(t *testing.T) {
	e := newEnv(t)
	e.joinBrowserFleet(t, newBrowserFleet())
	s := e.approvedSequence(t, "smile")
	e.tick(t)
	e.clock.Advance(e.message(t, s.steps[0]).ScheduledAt.Sub(e.clock.Now()))

	e.mustSend(t, s.steps[0])

	if m := e.message(t, s.steps[0]); m.Status != message.StatusSent || m.MailboxID != 1 {
		t.Errorf("step 1 is %q on mailbox %d, want sent from mailbox 1", m.Status, m.MailboxID)
	}
	if len(e.mail.Sent()) != 1 || !slices.Equal(e.refresher.mailboxes, []int64{1}) {
		t.Errorf("%d emails sent after refreshing %v, want 1 after refreshing mailbox 1", len(e.mail.Sent()),
			e.refresher.mailboxes)
	}
	if st := e.leadStage(t, s.leadID); st != leads.StageContacted {
		t.Errorf("lead stage = %q, want contacted", st)
	}
}
