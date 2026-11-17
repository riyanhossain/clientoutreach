package sequence

import (
	"context"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// The preflight test's message: plain and short, so that whether it arrives
// says something about the mailbox and not about its words.
const (
	testSubject = "Test message from your outreach bot"
	testBody    = "This message checks that mail from this address arrives. You can delete it."
)

// SendPreflightTest sends the owner's test of mailbox mailboxID to the
// address to, which the owner typed (architecture-fleet §13.3). It takes the
// one path every message takes (invariant 1): the guard authorizes it with
// action preflight_test, which refuses a lead's address, a suppressed one and
// a second test of the domain within the hour; Begin records it; the mailbox
// sends it; Confirm or Fail records the outcome. A refusal, a failure or an
// unknown outcome is returned for the owner to read, and nothing retries it.
// An unknown outcome is neither confirmed nor failed: the test may still
// arrive, and the owner says on screen whether it did.
func (r *Runner) SendPreflightTest(ctx context.Context, mailboxID int64, to string) error {
	s := safety.Send{Channel: "email", Action: "preflight_test", MailboxID: mailboxID, To: to}
	d, err := r.guard.Authorize(ctx, s)
	if err != nil {
		return err
	}
	if !d.Allowed {
		return fmt.Errorf("the test from mailbox %d was refused: %s", mailboxID, d.Reason)
	}
	id, err := r.guard.Begin(ctx, s)
	if err != nil {
		return err
	}
	externalID, err := r.sender.Send(ctx, channel.Outbound{MailboxID: mailboxID, To: to, Subject: testSubject,
		Body: testBody})
	switch {
	case err == nil:
		return r.guard.Confirm(ctx, id, externalID)
	case errors.Is(err, channel.ErrNotSent):
		if err := r.guard.Fail(ctx, id, err.Error()); err != nil {
			return err
		}
	}
	return fmt.Errorf("sending the test from mailbox %d: %w", mailboxID, err)
}
