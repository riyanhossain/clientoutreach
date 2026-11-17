package sequence_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
)

// pause pauses mailbox id, as its health would.
func (e *env) pause(t *testing.T, id int64) {
	t.Helper()
	if err := e.pool.Pause(t.Context(), id, "bounces"); err != nil {
		t.Fatalf("pausing mailbox %d: %v", id, err)
	}
}

func TestUnsentFirstContactMovesOffPaused(t *testing.T) {
	tests := []struct {
		name  string
		leave func(ctx context.Context, p *pool.Service, id int64) error
	}{
		{"paused", func(ctx context.Context, p *pool.Service, id int64) error { return p.Pause(ctx, id, "bounces") }},
		{"removed", func(ctx context.Context, p *pool.Service, id int64) error { return p.Remove(ctx, id) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			second := e.newMailbox(t, "second@example.org")
			s := e.approvedSequence(t, "smile")
			e.tick(t) // mailbox 1, the older of two with equal room
			if got := e.mailboxOf(t, s.steps[0]); got != 1 {
				t.Fatalf("step 1 is on mailbox %d, want 1", got)
			}
			if err := tt.leave(t.Context(), e.pool, 1); err != nil {
				t.Fatalf("taking mailbox 1 out of sending: %v", err)
			}

			e.mustSend(t, s.steps[0])

			if n := len(e.mail.Sent()); n != 0 {
				t.Fatalf("the server received %d messages from the %s mailbox, want 0", n, tt.name)
			}
			for i, id := range s.steps {
				if got := e.mailboxOf(t, id); got != second {
					t.Errorf("step %d is on mailbox %d, want %d", i+1, got, second)
				}
			}
			if m := e.message(t, s.steps[0]); m.Status != message.StatusScheduled {
				t.Errorf("step 1 is %q, want scheduled", m.Status)
			}
			e.mustSend(t, s.steps[0])
			if got, want := e.senders(), []string{"second@example.org"}; !slices.Equal(got, want) {
				t.Errorf("step 1 went from %v, want %v", got, want)
			}
		})
	}
}

func TestFirstContactWaitsWhenNoMailboxCanSend(t *testing.T) {
	e := newEnv(t)
	scheduled := e.approvedSequence(t, "alpha")
	e.schedule(t, scheduled.steps[0], t0)
	fresh := e.approvedSequence(t, "beta")
	e.pause(t, 1)

	e.tick(t)
	e.mustSend(t, scheduled.steps[0])

	if m := e.message(t, fresh.steps[0]); m.Status != message.StatusApproved || e.mailboxOf(t, fresh.steps[0]) != 0 {
		t.Errorf("the new step 1 is %q on mailbox %d, want approved on none", m.Status, e.mailboxOf(t, fresh.steps[0]))
	}
	assertRescheduledUnsent(t, e, scheduled.steps[0], t0)
	if got := e.mailboxOf(t, scheduled.steps[0]); got != 1 {
		t.Errorf("the scheduled step 1 is on mailbox %d, want 1", got)
	}
}

func TestFollowUpWaitsForPausedMailbox(t *testing.T) {
	t.Run("follow-up", func(t *testing.T) {
		e := newEnv(t)
		e.newMailbox(t, "second@example.org") // could send, but the conversation stays put
		s := e.approvedSequence(t, "smile")
		e.onMailbox(t, 1, s.steps...)
		e.markSent(t, s.steps[0], t0.Add(-time.Hour))
		e.schedule(t, s.steps[1], t0)
		e.pause(t, 1)

		e.mustSend(t, s.steps[1])

		assertRescheduledUnsent(t, e, s.steps[1], t0)
		if got := e.mailboxOf(t, s.steps[1]); got != 1 {
			t.Errorf("step 2 is on mailbox %d, want 1", got)
		}
	})
	t.Run("reply", func(t *testing.T) {
		e := newEnv(t)
		e.newMailbox(t, "second@example.org")
		reply := e.approvedReply(t, e.lead(t, "smile"), "smile", "lead.1@smile.example.com")
		e.onMailbox(t, 1, reply)
		e.schedule(t, reply, t0)
		e.pause(t, 1)

		e.mustSend(t, reply)

		if n := len(e.mail.Sent()); n != 0 {
			t.Errorf("the server received %d messages, want 0", n)
		}
		m := e.message(t, reply)
		if m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(t0) || e.mailboxOf(t, reply) != 1 {
			t.Errorf("the reply is %q at %v on mailbox %d, want scheduled at %v on mailbox 1",
				m.Status, m.ScheduledAt, e.mailboxOf(t, reply), t0)
		}
	})
}

func TestFollowUpOnRemovedMailboxEndsTheEnrolment(t *testing.T) {
	e := newEnv(t)
	e.newMailbox(t, "second@example.org")
	s := e.approvedSequence(t, "smile")
	e.onMailbox(t, 1, s.steps...)
	e.markSent(t, s.steps[0], t0.Add(-time.Hour))
	e.schedule(t, s.steps[1], t0)
	if err := e.pool.Remove(t.Context(), 1); err != nil {
		t.Fatalf("removing mailbox 1: %v", err)
	}

	e.mustSend(t, s.steps[1])

	if n := len(e.mail.Sent()); n != 0 {
		t.Errorf("the server received %d messages, want 0", n)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "stopped" || en.StopReason != "mailbox_removed" {
		t.Errorf("enrolment is %q (%q), want stopped (mailbox_removed)", en.Status, en.StopReason)
	}
	if m := e.message(t, s.steps[1]); m.Status != message.StatusCancelled {
		t.Errorf("step 2 is %q, want cancelled", m.Status)
	}
}

func TestRejectedLoginPausesOnlyThatMailbox(t *testing.T) {
	e := newEnv(t)
	second := e.newMailbox(t, "second@example.org")
	e.setPassword(t, "second@example.org", "a-stale-password") // the server now refuses its login
	a := e.approvedSequence(t, "alpha")
	e.onMailbox(t, second, a.steps...)
	e.schedule(t, a.steps[0], t0)

	e.mustSend(t, a.steps[0])

	if m, err := e.pool.Get(t.Context(), second); err != nil || m.Status != "paused" || m.PauseReason != "login_rejected" {
		t.Errorf("mailbox 2 is %q (%q), %v; want paused (login_rejected)", m.Status, m.PauseReason, err)
	}
	if m, err := e.pool.Get(t.Context(), 1); err != nil || m.Status != "ok" {
		t.Errorf("mailbox 1 is %q, %v; want ok", m.Status, err)
	}
	if state, err := e.guard.ChannelState(t.Context(), "email"); err != nil || state.Status != "ok" {
		t.Errorf("email channel is %+v, %v; want ok", state, err)
	}
	if n := len(e.alerts(t, notify.KindChannelStopped)); n != 1 {
		t.Errorf("%d alerts that a sender stopped, want 1", n)
	}
	if m := e.message(t, a.steps[0]); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("step 1 is %q at %v, want scheduled an hour later", m.Status, m.ScheduledAt)
	}

	b := e.approvedSequence(t, "beta")
	e.schedule(t, b.steps[0], t0)
	e.mustSend(t, b.steps[0])
	if got, want := e.senders(), []string{"outreach@example.com"}; !slices.Equal(got, want) {
		t.Errorf("mailbox 1 sent from %v, want %v", got, want)
	}
}
