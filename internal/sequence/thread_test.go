package sequence_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// sendThreadSteps sends the first n steps of s in order, an hour apart.
func (e *env) sendThreadSteps(t *testing.T, s sequenceIDs, n int) {
	t.Helper()
	for _, id := range s.steps[:n] {
		e.schedule(t, id, e.clock.Now())
		e.mustSend(t, id)
		e.clock.Advance(time.Hour)
	}
	if sent := e.mail.Sent(); len(sent) != n {
		t.Fatalf("the server received %d messages, want %d", len(sent), n)
	}
}

// wantThreaded fails t unless the n-th message the server received is a
// reply in step 1's thread under subject.
func (e *env) wantThreaded(t *testing.T, s sequenceIDs, n int, subject string) {
	t.Helper()
	raw := e.mail.Sent()[n]
	id := "<" + e.message(t, s.steps[0]).ExternalID + ">"
	for _, key := range []string{"In-Reply-To", "References"} {
		if got := header(t, raw, key); got != id {
			t.Errorf("message %d: %s = %q, want %q", n+1, key, got, id)
		}
	}
	if got := header(t, raw, "Subject"); got != subject {
		t.Errorf("message %d: Subject = %q, want %q", n+1, got, subject)
	}
}

// wantUnthreaded fails t unless the n-th message the server received has
// neither thread header and subject.
func (e *env) wantUnthreaded(t *testing.T, n int, subject string) {
	t.Helper()
	raw := e.mail.Sent()[n]
	for _, key := range []string{"In-Reply-To", "References"} {
		if got := header(t, raw, key); got != "" {
			t.Errorf("message %d: %s = %q, want none", n+1, key, got)
		}
	}
	if got := header(t, raw, "Subject"); got != subject {
		t.Errorf("message %d: Subject = %q, want %q", n+1, got, subject)
	}
}

func TestStep2GoesOutInStep1sThread(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	e.sendThreadSteps(t, s, 2)

	e.wantThreaded(t, s, 1, "Re: Step 1 for smile")
}

func TestStep3IsThreadedToStep1Too(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	e.sendThreadSteps(t, s, 3)

	e.wantThreaded(t, s, 2, "Re: Step 1 for smile")
}

func TestAnEditOfStep1sSubjectIsTheSubjectStep2Carries(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.exec(t, `UPDATE messages SET subject = 'Your booking page' WHERE id = ?`, s.steps[0])

	e.sendThreadSteps(t, s, 2)

	e.wantThreaded(t, s, 1, "Re: Your booking page")
}

func TestAStepGoesUnthreadedWhenStep1WasNeverSent(t *testing.T) {
	tests := []struct {
		name  string
		step1 string // how step 1 is left before step 2 goes
	}{
		{"step 1 cancelled", `UPDATE messages SET status = 'cancelled' WHERE id = ?`},
		{"step 1 still a draft", `UPDATE messages SET status = 'draft' WHERE id = ?`},
		{"step 1 sent with no Message-ID", `UPDATE messages SET status = 'sent', external_id = '' WHERE id = ?`},
		{"step 1 sent on another channel", `UPDATE messages SET status = 'sent', external_id = 'post.1@example.com',
			channel = 'linkedin' WHERE id = ?`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			s := e.approvedSequence(t, "smile")
			e.exec(t, tt.step1, s.steps[0])
			e.schedule(t, s.steps[1], t0)

			e.mustSend(t, s.steps[1])

			if n := len(e.mail.Sent()); n != 1 {
				t.Fatalf("the server received %d messages, want 1", n)
			}
			e.wantUnthreaded(t, 0, "Step 2 for smile")
			if got := e.message(t, s.steps[1]).Subject; got != "Step 2 for smile" {
				t.Errorf("step 2's row holds subject %q, want its own", got)
			}
		})
	}
}

func TestStep1IsNeverThreaded(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	e.sendThreadSteps(t, s, 1)

	e.wantUnthreaded(t, 0, "Step 1 for smile")
	if got := e.message(t, s.steps[0]).Subject; got != "Step 1 for smile" {
		t.Errorf("step 1's row holds subject %q, want its own", got)
	}
}

func TestAReplyToInboundMailIsBuiltAsBefore(t *testing.T) {
	e := newEnv(t)
	leadID := e.lead(t, "smile")
	reply := e.approvedReply(t, leadID, "smile", "lead.1@smile.example.com")
	e.schedule(t, reply, t0)

	e.mustSend(t, reply)

	raw := e.mail.Sent()[0]
	for _, key := range []string{"In-Reply-To", "References"} {
		if got := header(t, raw, key); got != "<lead.1@smile.example.com>" {
			t.Errorf("%s = %q, want <lead.1@smile.example.com>", key, got)
		}
	}
	if got := header(t, raw, "Subject"); got != "Re: Your site" {
		t.Errorf("Subject = %q, want Re: Your site", got)
	}
	if m := e.message(t, reply); m.Subject != "Re: Your site" || m.InReplyTo != "lead.1@smile.example.com" {
		t.Errorf("the reply's row holds subject %q and in_reply_to %q, want both unchanged", m.Subject, m.InReplyTo)
	}
}

func TestASentFollowUpsRowHoldsTheSubjectItWentOutWith(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	e.sendThreadSteps(t, s, 2)

	m := e.message(t, s.steps[1])
	if m.Status != message.StatusSent || m.Subject != "Re: Step 1 for smile" {
		t.Errorf("step 2 is %q with subject %q, want sent with Re: Step 1 for smile", m.Status, m.Subject)
	}
	if m.InReplyTo != "" {
		t.Errorf("step 2's in_reply_to = %q, want empty: it answers no inbound message", m.InReplyTo)
	}
}
