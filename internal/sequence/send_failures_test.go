package sequence_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return addr
}

// setSMTP points mailbox id at the SMTP server addr.
func (e *env) setSMTP(t *testing.T, id int64, addr string) {
	t.Helper()
	e.exec(t, `UPDATE mailboxes SET smtp_addr = ? WHERE id = ?`, addr, id)
}

// wantMailbox fails the test unless mailbox id is in status for reason.
func (e *env) wantMailbox(t *testing.T, id int64, status, reason string) {
	t.Helper()
	m, err := e.pool.Get(t.Context(), id)
	if err != nil || m.Status != status || m.PauseReason != reason {
		t.Errorf("mailbox %d is %q (%q), %v; want %q (%q)", id, m.Status, m.PauseReason, err, status, reason)
	}
}

// wantWaiting fails the test unless message id is scheduled an hour from now
// and its enrolment is still active: the failure was not held against it.
func (e *env) wantWaiting(t *testing.T, id, enrollmentID int64) {
	t.Helper()
	if m, want := e.message(t, id), e.clock.Now().Add(time.Hour); m.Status != message.StatusScheduled ||
		!m.ScheduledAt.Equal(want) {
		t.Errorf("message %d is %q at %v, want scheduled at %v", id, m.Status, m.ScheduledAt, want)
	}
	if en := e.enrollment(t, enrollmentID); en.Status != "active" {
		t.Errorf("enrolment is %q (%q), want active", en.Status, en.StopReason)
	}
}

func TestRecipientRefusedForGoodIsABounce(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.mail.RejectRecipient()

	e.mustSend(t, s.steps[0])

	if got, err := e.guard.Suppressed(t.Context(), s.leadID, addressOf("smile")); err != nil || got != safety.MatchExact {
		t.Errorf("the address is suppressed: %q, %v; want exact", got, err)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "stopped" || en.StopReason != "bounced" {
		t.Errorf("enrolment is %q (%q), want stopped (bounced)", en.Status, en.StopReason)
	}
	var events int
	if err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM mailbox_events
		WHERE mailbox_id = 1 AND kind = 'bounce' AND message_id = ?`, s.steps[0]).Scan(&events); err != nil || events != 1 {
		t.Errorf("%d bounce events for step 1 on mailbox 1, %v; want 1", events, err)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusFailed {
		t.Errorf("step 1 is %q, want failed", m.Status)
	}
	e.clock.Advance(time.Hour)
	e.tick(t)
	e.mustSend(t, s.steps[0])
	if queued := e.queuedSends(t); len(queued) != 0 {
		t.Errorf("the tick enqueued sends for %v, want none", queued)
	}
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
}

func TestRecipientRefusedForNowRetriesAndTheThirdEndsWithAnAlert(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)

	for attempt := 1; attempt <= 2; attempt++ {
		e.mail.DeferRecipient()
		e.mustSend(t, s.steps[0])
		e.wantWaiting(t, s.steps[0], s.enrollmentID)
		e.clock.Advance(time.Hour)
	}
	if n := len(e.alerts(t, notify.KindNeedsReview)); n != 0 {
		t.Fatalf("%d needs_review alerts after two failures, want 0", n)
	}
	e.mail.DeferRecipient()
	e.mustSend(t, s.steps[0])

	if m := e.message(t, s.steps[0]); m.Status != message.StatusFailed {
		t.Errorf("after the third failure step 1 is %q, want failed", m.Status)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "stopped" || en.StopReason != "send_failed" {
		t.Errorf("enrolment is %q (%q), want stopped (send_failed)", en.Status, en.StopReason)
	}
	alerts := e.alerts(t, notify.KindNeedsReview)
	if len(alerts) != 1 || alerts[0].LeadID != s.leadID || !strings.Contains(alerts[0].Body, "smile") {
		t.Errorf("needs_review alerts = %+v, want one for lead %d naming it", alerts, s.leadID)
	}
	if got, err := e.guard.Suppressed(t.Context(), s.leadID, addressOf("smile")); err != nil || got != safety.MatchNone {
		t.Errorf("the address is suppressed: %q, %v; want none for a refusal for now", got, err)
	}
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server accepted %d messages, want 0", n)
	}
}

// deferOnce has the server refuse message id's recipient for now, a failure
// that counts, and checks that id still waits: the failures before it, which
// were its mailbox's, did not count.
func (e *env) deferOnce(t *testing.T, id, enrollmentID int64) {
	t.Helper()
	e.mail.DeferRecipient()
	e.mustSend(t, id)
	e.wantWaiting(t, id, enrollmentID)
}

func TestRejectedLoginPausesTheMailboxAndDoesNotCountTheMessage(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.setPassword(t, e.mail.Config.Address, "a-stale-password")

	for range 2 {
		e.mustSend(t, s.steps[0])

		e.wantMailbox(t, 1, "paused", "login_rejected")
		e.wantWaiting(t, s.steps[0], s.enrollmentID)
		if err := e.pool.Resume(t.Context(), 1); err != nil {
			t.Fatalf("resuming mailbox 1: %v", err)
		}
		e.clock.Advance(time.Hour)
	}
	e.setPassword(t, e.mail.Config.Address, e.mail.Config.AppPassword)

	e.deferOnce(t, s.steps[0], s.enrollmentID)
	if n := len(e.alerts(t, notify.KindNeedsReview)); n != 0 {
		t.Errorf("%d needs_review alerts, want 0", n)
	}
}

func TestSenderRefusedPausesTheMailboxWithAnAlert(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)

	for range 2 {
		e.mail.RefuseSender() // over the daily limit
		e.mustSend(t, s.steps[0])

		e.wantMailbox(t, 1, "paused", "sender_refused")
		e.wantWaiting(t, s.steps[0], s.enrollmentID)
		if err := e.pool.Resume(t.Context(), 1); err != nil {
			t.Fatalf("resuming mailbox 1: %v", err)
		}
		e.clock.Advance(time.Hour)
	}

	alerts := e.alerts(t, notify.KindChannelStopped)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Title, e.mail.Config.Address) ||
		!strings.Contains(alerts[0].Body, "refused to send") {
		t.Errorf("alerts = %+v, want one naming the mailbox and saying its server refused to send", alerts)
	}
	e.deferOnce(t, s.steps[0], s.enrollmentID)
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server accepted %d messages, want 0", n)
	}
}

func TestThreeConnectionFailuresInARowPauseTheMailbox(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.setSMTP(t, 1, closedAddr(t))

	for attempt := 1; attempt <= 2; attempt++ {
		e.mustSend(t, s.steps[0])
		e.wantMailbox(t, 1, "ok", "")
		e.wantWaiting(t, s.steps[0], s.enrollmentID)
		e.clock.Advance(time.Hour)
	}
	e.mustSend(t, s.steps[0])

	e.wantMailbox(t, 1, "paused", "server_unreachable")
	if alerts := e.alerts(t, notify.KindChannelStopped); len(alerts) != 1 ||
		!strings.Contains(alerts[0].Body, "could not be reached") {
		t.Errorf("alerts = %+v, want one saying its server could not be reached", alerts)
	}
	e.wantWaiting(t, s.steps[0], s.enrollmentID)

	// The owner's resume starts the count again.
	if err := e.pool.Resume(t.Context(), 1); err != nil {
		t.Fatalf("resuming mailbox 1: %v", err)
	}
	e.clock.Advance(time.Hour)
	e.mustSend(t, s.steps[0])
	e.wantMailbox(t, 1, "ok", "")

	e.setSMTP(t, 1, e.mail.Config.SMTPAddr)
	e.clock.Advance(time.Hour)
	e.deferOnce(t, s.steps[0], s.enrollmentID)
}

func TestAConfirmedSendResetsTheCount(t *testing.T) {
	e := newEnv(t)
	a := e.approvedSequence(t, "alpha")
	b := e.approvedSequence(t, "beta")
	e.schedule(t, a.steps[0], t0)
	smtp := e.mail.Config.SMTPAddr
	e.setSMTP(t, 1, closedAddr(t))
	for range 2 {
		e.mustSend(t, a.steps[0])
		e.clock.Advance(time.Hour)
	}

	e.setSMTP(t, 1, smtp)
	e.schedule(t, b.steps[0], e.clock.Now())
	e.mustSend(t, b.steps[0])
	if m := e.message(t, b.steps[0]); m.Status != message.StatusSent {
		t.Fatalf("beta's step 1 is %q, want sent", m.Status)
	}
	e.clock.Advance(3 * time.Hour) // past the gap the guard keeps between sends
	e.schedule(t, a.steps[0], e.clock.Now())
	e.setSMTP(t, 1, closedAddr(t))
	e.mustSend(t, a.steps[0])

	e.wantMailbox(t, 1, "ok", "")
	e.wantWaiting(t, a.steps[0], a.enrollmentID)
}

// blocks counts the send.blocked actions for message id.
func (e *env) blocks(t *testing.T, id int64) int {
	t.Helper()
	entries, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SendBlocked}})
	if err != nil {
		t.Fatalf("listing send.blocked: %v", err)
	}
	n := 0
	for _, en := range entries {
		if msg, _ := en.Detail["message_id"].(float64); int64(msg) == id {
			n++
		}
	}
	return n
}

func TestAPausedMailboxWritesOneSendBlocked(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.onMailbox(t, 1, s.steps...)
	e.markSent(t, s.steps[0], t0.Add(-time.Hour))
	e.schedule(t, s.steps[1], t0)
	e.pause(t, 1)

	for range 3 {
		e.mustSend(t, s.steps[1])
		e.clock.Advance(5 * time.Minute)
	}
	if n := e.blocks(t, s.steps[1]); n != 1 {
		t.Errorf("%d send.blocked for step 2 over three runs of one pause, want 1", n)
	}

	if err := e.pool.Resume(t.Context(), 1); err != nil {
		t.Fatalf("resuming mailbox 1: %v", err)
	}
	e.pause(t, 1)
	e.mustSend(t, s.steps[1])
	e.mustSend(t, s.steps[1])

	if n := e.blocks(t, s.steps[1]); n != 2 {
		t.Errorf("%d send.blocked for step 2 over two pauses, want 2", n)
	}
	if m := e.message(t, s.steps[1]); m.Status != message.StatusScheduled {
		t.Errorf("step 2 is %q, want scheduled", m.Status)
	}
}
