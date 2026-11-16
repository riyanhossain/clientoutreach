package sequence_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestRefreshFindingAReplyPreventsTheSend(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.refresher.onRefresh = func() {
		if err := e.campaigns.StopForLead(t.Context(), s.leadID, "replied"); err != nil {
			t.Errorf("stopping the enrolment as the inbox would: %v", err)
		}
	}

	e.mustSend(t, s.steps[0])

	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages after the lead replied, want 0", n)
	}
	if e.refresher.calls != 1 {
		t.Errorf("the mailbox was read %d times, want 1", e.refresher.calls)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusCancelled {
		t.Errorf("step 1 is %q, want cancelled", m.Status)
	}
}

func TestRefreshFailureSendsNothingAndRetries(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.refresher.err = errors.New("imap unreachable")

	e.runQueue(t) // the tick enqueues message.send, which runs and fails

	if n := len(e.mail.Sent()); n != 0 {
		t.Fatalf("the server received %d messages while the mailbox was unreadable, want 0", n)
	}
	var status string
	var attempts int
	err := e.db.QueryRow(`SELECT status, attempts FROM jobs WHERE kind = 'message.send'`).Scan(&status, &attempts)
	if err != nil {
		t.Fatalf("reading the message.send job: %v", err)
	}
	if status != "queued" || attempts != 1 {
		t.Fatalf("message.send job is %q after %d attempts, want queued for a retry after 1", status, attempts)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusScheduled {
		t.Errorf("step 1 is %q, want still scheduled", m.Status)
	}

	e.refresher.err = nil
	e.clock.Advance(time.Minute) // the queue's first backoff
	e.runQueue(t)

	if n := len(e.mail.Sent()); n != 1 {
		t.Errorf("after the retry the server received %d messages, want 1", n)
	}
}

func TestBlockedWithRetryAtIsRescheduled(t *testing.T) {
	t.Run("outside working hours", func(t *testing.T) {
		e := newEnvAt(t, at(16, 20, 0)) // Monday evening
		s := e.approvedSequence(t, "smile")
		e.schedule(t, s.steps[0], at(16, 20, 0))

		e.mustSend(t, s.steps[0])

		assertRescheduledUnsent(t, e, s.steps[0], at(17, 9, 0))
	})
	t.Run("cap reached", func(t *testing.T) {
		e := newEnv(t)
		e.set(t, "email_ramp", map[string]int{"StartPerDay": 1, "EndPerDay": 1, "Days": 21})
		first := e.approvedSequence(t, "alpha").steps[0]
		second := e.approvedSequence(t, "beta").steps[0]
		e.schedule(t, first, t0)
		e.schedule(t, second, t0)
		e.mustSend(t, first)
		e.clock.Advance(5 * time.Minute)

		e.mustSend(t, second)

		if n := len(e.mail.Sent()); n != 1 {
			t.Errorf("the server received %d messages, want only the first", n)
		}
		if m := e.message(t, second); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(at(17, 9, 0)) {
			t.Errorf("second message is %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, at(17, 9, 0))
		}
	})
}

// assertRescheduledUnsent checks that message id was not sent and waits,
// scheduled at want, in an enrolment that is still active.
func assertRescheduledUnsent(t *testing.T, e *env, id int64, want time.Time) {
	t.Helper()
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	m := e.message(t, id)
	if m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(want) {
		t.Errorf("message is %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, want)
	}
	if en := e.enrollment(t, m.EnrollmentID); en.Status != "active" {
		t.Errorf("enrolment status = %q, want active", en.Status)
	}
}

func TestBeginNotNowIsRescheduledWithoutSending(t *testing.T) {
	e := newEnv(t)
	first := e.approvedSequence(t, "alpha").steps[0]
	second := e.approvedSequence(t, "beta").steps[0]
	e.schedule(t, first, t0)
	e.schedule(t, second, t0)
	e.mustSend(t, first)
	e.clock.Advance(30 * time.Second) // Authorize passes; Begin's 90-second gap does not

	e.mustSend(t, second)

	if n := len(e.mail.Sent()); n != 1 {
		t.Errorf("the server received %d messages, want only the first", n)
	}
	m := e.message(t, second)
	if m.Status != message.StatusScheduled || !m.ScheduledAt.After(e.clock.Now()) {
		t.Errorf("second message is %q at %v, want scheduled after now (%v)", m.Status, m.ScheduledAt, e.clock.Now())
	}
	var ledgerRows int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM send_ledger WHERE message_id = ?`, second).Scan(&ledgerRows); err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	if ledgerRows != 0 {
		t.Errorf("the ledger has %d rows for the second message, want 0", ledgerRows)
	}
}

func TestSuppressedLeadStopsEnrollment(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	if err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: addressOf("smile"), Reason: "stop"}); err != nil {
		t.Fatalf("suppressing: %v", err)
	}

	e.mustSend(t, s.steps[0])

	assertStoppedUnsent(t, e, s, "suppressed")
}

func TestLastingRefusalsStopTheEnrollment(t *testing.T) {
	tests := []struct {
		name, wantReason string
		setUp            func(t *testing.T, e *env, s sequenceIDs)
	}{
		{"possible do-not-contact match", "suppressed", func(t *testing.T, e *env, s sequenceIDs) {
			err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "domain", Value: "smile.example.com", Reason: "stop"})
			if err != nil {
				t.Fatalf("suppressing the website domain: %v", err)
			}
			e.exec(t, `UPDATE messages SET to_addr = 'owner@elsewhere.example.com' WHERE id = ?`, s.steps[0])
		}},
		{"country does not allow email", "country_mode", func(t *testing.T, e *env, s sequenceIDs) {
			e.exec(t, `UPDATE leads SET country = 'DE' WHERE id = ?`, s.leadID)
		}},
		{"country unknown", "country_mode", func(t *testing.T, e *env, s sequenceIDs) {
			e.exec(t, `UPDATE leads SET country = 'ZZ' WHERE id = ?`, s.leadID)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			s := e.approvedSequence(t, "smile")
			e.schedule(t, s.steps[0], t0)
			tt.setUp(t, e, s)

			e.mustSend(t, s.steps[0])

			assertStoppedUnsent(t, e, s, tt.wantReason)
		})
	}
}

// assertStoppedUnsent checks that nothing was sent and that s's enrolment
// stopped for reason, with its first step cancelled.
func assertStoppedUnsent(t *testing.T, e *env, s sequenceIDs, reason string) {
	t.Helper()
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "stopped" || en.StopReason != reason {
		t.Errorf("enrolment is %q (%q), want stopped (%q)", en.Status, en.StopReason, reason)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusCancelled {
		t.Errorf("step 1 is %q, want cancelled", m.Status)
	}
}

func TestPausedLeavesMessageScheduled(t *testing.T) {
	tests := []struct {
		name  string
		setUp func(t *testing.T, e *env)
	}{
		{"global pause", func(t *testing.T, e *env) { e.set(t, "paused", true) }},
		{"channel stopped", func(t *testing.T, e *env) {
			if err := e.guard.StopChannel(t.Context(), "email", "login rejected"); err != nil {
				t.Fatalf("stopping the channel: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			s := e.approvedSequence(t, "smile")
			e.schedule(t, s.steps[0], t0)
			tt.setUp(t, e)

			e.mustSend(t, s.steps[0])

			assertRescheduledUnsent(t, e, s.steps[0], t0)
		})
	}
}

func TestAlreadySentIsNeverSentAgain(t *testing.T) {
	t.Run("message.send run twice", func(t *testing.T) {
		e := newEnv(t)
		s := e.approvedSequence(t, "smile")
		e.schedule(t, s.steps[0], t0)

		e.mustSend(t, s.steps[0])
		e.mustSend(t, s.steps[0])

		if n := len(e.mail.Sent()); n != 1 {
			t.Errorf("the server received %d messages, want 1", n)
		}
	})
	t.Run("a run stopped after recording its intent", func(t *testing.T) {
		e := newEnv(t)
		s := e.approvedSequence(t, "smile")
		e.schedule(t, s.steps[0], t0)
		_, err := e.guard.Begin(t.Context(), safety.Send{Channel: "email", Action: "first_contact",
			LeadID: s.leadID, MessageID: s.steps[0], To: addressOf("smile")})
		if err != nil {
			t.Fatalf("recording the earlier intent: %v", err)
		}

		e.mustSend(t, s.steps[0])

		if n := len(e.mail.Sent()); n != 0 {
			t.Errorf("the server received %d messages, want 0", n)
		}
		if m := e.message(t, s.steps[0]); m.Status != message.StatusSending {
			t.Errorf("step 1 is %q, want sending: its outcome is unknown", m.Status)
		}
		e.tick(t)
		if queued := e.queuedSends(t); len(queued) != 0 {
			t.Errorf("the tick enqueued sends for %v, want none", queued)
		}
	})
}

func TestNotSentErrorIsRetriedThreeTimesThenStops(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)

	for attempt := 1; attempt <= 2; attempt++ {
		e.mail.RejectRecipient()
		e.mustSend(t, s.steps[0])
		m := e.message(t, s.steps[0])
		if want := e.clock.Now().Add(time.Hour); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(want) {
			t.Fatalf("after failure %d step 1 is %q at %v, want scheduled at %v", attempt, m.Status, m.ScheduledAt, want)
		}
		if en := e.enrollment(t, s.enrollmentID); en.Status != "active" {
			t.Fatalf("after failure %d the enrolment is %q, want active", attempt, en.Status)
		}
		e.clock.Advance(time.Hour)
	}
	e.mail.RejectRecipient()
	e.mustSend(t, s.steps[0])

	if m := e.message(t, s.steps[0]); m.Status != message.StatusFailed {
		t.Errorf("after the third failure step 1 is %q, want failed", m.Status)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "stopped" || en.StopReason != "send_failed" {
		t.Errorf("enrolment is %q (%q), want stopped (send_failed)", en.Status, en.StopReason)
	}
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server accepted %d messages, want 0", n)
	}
}

func TestAuthFailureStopsTheChannel(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.mail.RejectLogin()

	e.mustSend(t, s.steps[0])

	state, err := e.guard.ChannelState(t.Context(), "email")
	if err != nil {
		t.Fatalf("reading the channel state: %v", err)
	}
	if state.Status != "stopped" {
		t.Errorf("email channel is %q, want stopped", state.Status)
	}
	if n := len(e.alerts(t, notify.KindChannelStopped)); n != 1 {
		t.Errorf("%d channel_stopped alerts, want 1", n)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("step 1 is %q at %v, want scheduled an hour later", m.Status, m.ScheduledAt)
	}
}

func TestUnknownOutcomeLeavesMessageSendingAndAlerts(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.mail.DropAfterData()

	e.mustSend(t, s.steps[0])
	if m := e.message(t, s.steps[0]); m.Status != message.StatusSending {
		t.Fatalf("after a dropped connection step 1 is %q, want sending", m.Status)
	}
	e.mustSend(t, s.steps[0])
	if n := len(e.mail.Sent()); n != 1 {
		t.Errorf("the server received %d messages, want 1: the second run must send nothing", n)
	}

	e.clock.Advance(5 * time.Minute)
	e.tick(t)
	e.tick(t)

	alerts := e.alerts(t, notify.KindNeedsReview)
	if len(alerts) != 1 {
		t.Fatalf("%d needs_review alerts, want 1", len(alerts))
	}
	if a := alerts[0]; a.LeadID != s.leadID || !strings.Contains(a.Body, "smile") {
		t.Errorf("alert is for lead %d with body %q, want lead %d named in the body", a.LeadID, a.Body, s.leadID)
	}
	if queued := e.queuedSends(t); len(queued) != 0 {
		t.Errorf("the tick enqueued sends for %v, want none", queued)
	}
}

func TestCancelledEnrollmentSendsNothing(t *testing.T) {
	t.Run("cancelled message", func(t *testing.T) {
		e := newEnv(t)
		s := e.approvedSequence(t, "smile")
		e.schedule(t, s.steps[0], t0)
		if err := e.campaigns.Stop(t.Context(), s.enrollmentID, "manual"); err != nil {
			t.Fatalf("stopping the enrolment: %v", err)
		}

		e.tick(t)
		e.mustSend(t, s.steps[0])

		assertNothingHappened(t, e)
	})
	t.Run("scheduled message of a stopped enrolment", func(t *testing.T) {
		e := newEnv(t)
		s := e.approvedSequence(t, "smile")
		if err := e.campaigns.Stop(t.Context(), s.enrollmentID, "manual"); err != nil {
			t.Fatalf("stopping the enrolment: %v", err)
		}
		e.schedule(t, s.steps[0], t0)

		e.tick(t)
		e.mustSend(t, s.steps[0])

		assertNothingHappened(t, e)
	})
}

// assertNothingHappened checks that no send was enqueued, the mailbox was
// not read and nothing reached the server.
func assertNothingHappened(t *testing.T, e *env) {
	t.Helper()
	if queued := e.queuedSends(t); len(queued) != 0 {
		t.Errorf("the tick enqueued sends for %v, want none", queued)
	}
	if e.refresher.calls != 0 {
		t.Errorf("the mailbox was read %d times, want 0", e.refresher.calls)
	}
	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
}

func TestMessageCancelledAfterTheEnrollmentCheckIsNotSent(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	// A stop that commits after this send has checked the enrolment: only
	// the message's cancellation is visible to the rest of the send.
	e.refresher.onRefresh = func() {
		e.exec(t, `UPDATE messages SET status = 'cancelled' WHERE id = ?`, s.steps[0])
	}

	e.mustSend(t, s.steps[0])

	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusCancelled {
		t.Errorf("step 1 is %q, want cancelled", m.Status)
	}
	e.clock.Advance(5 * time.Minute)
	if open, err := e.guard.Unresolved(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("unresolved sends = %v (%v), want none: the intent must be closed as failed", open, err)
	}
}

func TestReplyToSuppressedLeadIsBlocked(t *testing.T) {
	e := newEnv(t)
	leadID := e.lead(t, "smile")
	reply := e.approvedReply(t, leadID, "smile", "lead.1@smile.example.com")
	if err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: addressOf("smile"), Reason: "stop"}); err != nil {
		t.Fatalf("suppressing: %v", err)
	}

	e.tick(t)
	e.mustSend(t, reply)

	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	if m := e.message(t, reply); m.Status != message.StatusCancelled {
		t.Errorf("reply is %q, want cancelled", m.Status)
	}
}

func TestMalformedSendPayloadIsNotRetried(t *testing.T) {
	e := newEnv(t)
	if _, err := e.jobs.Enqueue(t.Context(), "message.send", "not an object"); err != nil {
		t.Fatalf("enqueueing: %v", err)
	}

	e.runQueue(t)

	var status string
	if err := e.db.QueryRow(`SELECT status FROM jobs WHERE kind = 'message.send'`).Scan(&status); err != nil {
		t.Fatalf("reading the job: %v", err)
	}
	if status != "dead" {
		t.Errorf("job status = %q, want dead after one attempt", status)
	}
}
