package sequence_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// A mailbox makes five first contacts on the first day of its ramp, so
// "room" in these tests is five less the first contacts already sent from
// it today or waiting on it.

func TestNewSequencesSpread(t *testing.T) {
	e := newEnv(t)
	second := e.newMailbox(t, "second@example.org")
	// Mailbox 1 sent two first contacts this morning: three left to mailbox 2's five.
	for _, name := range []string{"early1", "early2"} {
		e.markSent(t, e.approvedSequence(t, name).steps[0], t0.Add(-time.Hour))
	}
	var seqs []sequenceIDs
	for _, name := range []string{"alpha", "beta", "gamma", "delta"} {
		seqs = append(seqs, e.approvedSequence(t, name))
	}

	e.tick(t)

	// Room before each choice: 3 and 5, 3 and 4, 3 and 3 (the older wins), 2 and 3.
	want := []int64{second, second, 1, second}
	for i, s := range seqs {
		for step, id := range s.steps {
			if got := e.mailboxOf(t, id); got != want[i] {
				t.Errorf("sequence %d step %d is on mailbox %d, want %d", i+1, step+1, got, want[i])
			}
		}
		if m := e.message(t, s.steps[0]); m.Status != message.StatusScheduled {
			t.Errorf("sequence %d step 1 is %q, want scheduled", i+1, m.Status)
		}
	}
}

func TestConversationStaysOnMailbox(t *testing.T) {
	e := newEnv(t)
	second := e.newMailbox(t, "second@example.org")
	e.approvedSequence(t, "alpha")      // takes mailbox 1, the older of two with equal room
	s := e.approvedSequence(t, "smile") // takes mailbox 2, which then has more room
	e.tick(t)
	e.mustSend(t, s.steps[0])

	e.clock.Advance(4 * 24 * time.Hour)
	e.tick(t)
	e.mustSend(t, s.steps[1])

	if got, want := e.senders(), []string{"second@example.org", "second@example.org"}; !slices.Equal(got, want) {
		t.Errorf("steps 1 and 2 went from %v, want %v", got, want)
	}
	if got, want := e.refresher.mailboxes, []int64{second, second}; !slices.Equal(got, want) {
		t.Errorf("before the sends the inbox read mailboxes %v, want %v", got, want)
	}
}

func TestReplyGoesFromItsMailbox(t *testing.T) {
	t.Run("the mailbox it has", func(t *testing.T) {
		e := newEnv(t)
		second := e.newMailbox(t, "second@example.org")
		reply := e.approvedReply(t, e.lead(t, "smile"), "smile", "lead.1@smile.example.com")
		e.onMailbox(t, second, reply) // the mailbox the lead's message arrived at

		e.tick(t)
		e.mustSend(t, reply)

		if got, want := e.senders(), []string{"second@example.org"}; !slices.Equal(got, want) {
			t.Errorf("the reply went from %v, want %v", got, want)
		}
	})
	t.Run("without one, the conversation's", func(t *testing.T) {
		e := newEnv(t)
		second := e.newMailbox(t, "second@example.org")
		s := e.approvedSequence(t, "smile")
		e.onMailbox(t, second, s.steps...)
		e.markSent(t, s.steps[0], t0.Add(-time.Hour))
		reply := e.approvedReply(t, s.leadID, "smile", "lead.1@smile.example.com")

		e.tick(t)
		e.mustSend(t, reply)

		if got, want := e.senders(), []string{"second@example.org"}; !slices.Equal(got, want) {
			t.Errorf("the reply went from %v, want %v", got, want)
		}
	})
}

func TestOneSendPerMailboxPerTick(t *testing.T) {
	e := newEnv(t)
	second := e.newMailbox(t, "second@example.org")
	a := e.approvedSequence(t, "alpha").steps[0]
	b := e.approvedSequence(t, "beta").steps[0]
	c := e.approvedSequence(t, "gamma").steps[0]
	e.onMailbox(t, second, c)
	for _, id := range []int64{a, b, c} {
		e.schedule(t, id, t0.Add(-time.Hour)) // a and b on mailbox 1
	}

	e.tick(t)

	if queued := e.queuedSends(t); !slices.Equal(queued, []int64{a, c}) {
		t.Errorf("enqueued sends for %v, want [%d %d]: the oldest per mailbox", queued, a, c)
	}
	if m := e.message(t, b); m.ScheduledAt.Before(e.clock.Now()) || e.mailboxOf(t, b) != 1 {
		t.Errorf("the second message of mailbox 1 is on mailbox %d at %v, want re-slotted on mailbox 1 no earlier than now",
			e.mailboxOf(t, b), m.ScheduledAt)
	}
}

// The tick reads every candidate before it schedules any. A stop, from the
// owner or a reply, can land after that read and before a candidate is put
// on its mailbox; it must stay.
func TestStopBeforeTheStampStaysStopped(t *testing.T) {
	e := newEnv(t)
	first := e.approvedSequence(t, "alpha")
	later := e.approvedSequence(t, "beta")
	// Scheduling alpha's first step stops beta, as campaign.Stop would, after
	// the tick has read beta as a candidate.
	e.exec(t, fmt.Sprintf(`CREATE TRIGGER stop_beta AFTER UPDATE OF status ON messages
		WHEN NEW.id = %d AND NEW.status = 'scheduled'
		BEGIN
			UPDATE enrollments SET status = 'stopped', stop_reason = 'manual' WHERE id = %d;
			UPDATE messages SET status = 'cancelled'
				WHERE enrollment_id = %d AND status IN ('draft', 'approved', 'scheduled');
		END`, first.steps[0], later.enrollmentID, later.enrollmentID))

	e.tick(t)

	if m := e.message(t, first.steps[0]); m.Status != message.StatusScheduled {
		t.Fatalf("alpha's step 1 is %q, want scheduled: the stop never landed", m.Status)
	}
	if en := e.enrollment(t, later.enrollmentID); en.Status != "stopped" {
		t.Errorf("beta's enrolment is %q, want stopped", en.Status)
	}
	for i, id := range later.steps {
		if m := e.message(t, id); m.Status != message.StatusCancelled || e.mailboxOf(t, id) != 0 {
			t.Errorf("beta's step %d is %q on mailbox %d, want cancelled on none", i+1, m.Status, e.mailboxOf(t, id))
		}
	}
}
