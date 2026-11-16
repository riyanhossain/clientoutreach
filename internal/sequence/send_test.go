package sequence_test

import (
	"errors"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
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

func TestMessageSendUsesProfileNameAtSendTime(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	rename := func(name string) {
		t.Helper()
		if err := e.settings.SetProfile(t.Context(), settings.OwnerProfile{Name: name}); err != nil {
			t.Fatalf("saving the profile: %v", err)
		}
	}
	rename("Pat Example")
	e.schedule(t, s.steps[0], t0)
	e.mustSend(t, s.steps[0])

	// The owner edits the profile in the dashboard while the app runs.
	rename("Zoë Example")
	e.clock.Advance(4 * 24 * time.Hour)
	e.schedule(t, s.steps[1], e.clock.Now())
	e.mustSend(t, s.steps[1])

	sent := e.mail.Sent()
	if len(sent) != 2 {
		t.Fatalf("the server received %d messages, want 2", len(sent))
	}
	for i, want := range []string{"Pat Example", "Zoë Example"} {
		from, err := mail.ParseAddress(header(t, sent[i], "From"))
		if err != nil || from.Name != want {
			t.Errorf("step %d is from %q (%v), want the name %q", i+1, header(t, sent[i], "From"), err, want)
		}
	}
}

func TestUnreadableProfileSendsNothing(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.schedule(t, s.steps[0], t0)
	e.exec(t, `INSERT INTO settings (key, value_json, updated_at) VALUES ('owner_profile', '"not a profile"', 0)`)

	if err := e.send(t, s.steps[0]); err == nil {
		t.Error("message.send returned nil, want an error so the queue retries it")
	}

	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	if m := e.message(t, s.steps[0]); m.Status != message.StatusScheduled {
		t.Errorf("step 1 is %q, want still scheduled", m.Status)
	}
	var ledgerRows int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM send_ledger WHERE message_id = ?`, s.steps[0]).Scan(&ledgerRows); err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	if ledgerRows != 0 {
		t.Errorf("the ledger has %d rows for step 1, want 0: nothing was begun", ledgerRows)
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
