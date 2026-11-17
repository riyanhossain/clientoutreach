package safety_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestBeginRechecksMailboxGap(t *testing.T) {
	t.Run("the 90-second gap counts the mailbox's own sends", func(t *testing.T) {
		e := newPoolEnv(t)
		e.setCap(t, "email", "follow_up", 40)
		l := e.lead(t, "Example Dental", "example.com", "US")
		a, b := e.addMailbox(t, "gmail", "a@example.org", 0), e.addMailbox(t, "gmail", "b@example.org", 0)
		e.begin(t, e.mailSend(t, l, a, "follow_up"))
		e.clock.Advance(89 * time.Second)

		if _, err := e.guard.Begin(t.Context(), e.mailSend(t, l, a, "follow_up")); !errors.Is(err, safety.ErrNotNow) {
			t.Errorf("Begin from the same mailbox 89s later = %v, want ErrNotNow", err)
		}
		e.begin(t, e.mailSend(t, l, b, "follow_up"))
	})

	t.Run("the cap counts the mailbox's own sends", func(t *testing.T) {
		e := newPoolEnv(t)
		e.setCap(t, "email", "follow_up", 1)
		l := e.lead(t, "Example Dental", "example.com", "US")
		a, b := e.addMailbox(t, "gmail", "a@example.org", 0), e.addMailbox(t, "gmail", "b@example.org", 0)
		first, second := e.mailSend(t, l, a, "follow_up"), e.mailSend(t, l, a, "follow_up")
		// Two jobs authorize before either begins, as after the Mac wakes.
		checkReason(t, e.authorize(t, first), "")
		checkReason(t, e.authorize(t, second), "")
		e.begin(t, first)
		e.clock.Advance(2 * time.Minute) // past the gap, so only the cap stops it

		if _, err := e.guard.Begin(t.Context(), second); !errors.Is(err, safety.ErrNotNow) {
			t.Errorf("second Begin from mailbox %d = %v, want ErrNotNow", a, err)
		}
		e.begin(t, e.mailSend(t, l, b, "follow_up"))
	})
}

func TestRetryCountsAgainstItsNewMailbox(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	a, b := e.addMailbox(t, "gmail", "a@example.org", 0), e.addMailbox(t, "gmail", "b@example.org", 0)
	s := e.mailSend(t, l, a, "first_contact")
	e.fail(t, e.begin(t, s), "connection refused")

	// A failed first step may move to another mailbox.
	s.MailboxID = b
	id := e.begin(t, s)

	var got int64
	if err := e.db.QueryRowContext(t.Context(), `SELECT mailbox_id FROM send_ledger WHERE id = ?`, id).Scan(&got); err != nil {
		t.Fatalf("reading ledger row %d: %v", id, err)
	}
	if got != b {
		t.Errorf("retried send's mailbox = %d, want %d", got, b)
	}
}
