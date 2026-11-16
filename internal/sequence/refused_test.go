package sequence_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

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
