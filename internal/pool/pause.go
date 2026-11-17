package pool

import (
	"context"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Pause stops mailbox id sending, replies included, until the owner resumes
// it, and tells the owner why. reason is one of architecture-fleet §13.2's
// pause reasons. A mailbox already paused keeps its first reason, and a
// removed one stays removed.
func (s *Service) Pause(ctx context.Context, id int64, reason string) error {
	changed, err := s.change(ctx, id, actionlog.Entry{Type: actionlog.MailboxPaused, Reason: reason},
		`UPDATE mailboxes SET status = 'paused', pause_reason = ?, paused_at = ? WHERE id = ? AND status = 'ok'`,
		reason, store.Ms(s.clock.Now()), id)
	if err != nil || !changed {
		return err
	}
	m, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	// Only the owner can resume a mailbox (invariant 16), so the owner must hear of every pause.
	err = s.notify.Alert(ctx, notify.KindChannelStopped, "Mailbox "+m.Address+" paused",
		"It sends nothing, replies included, until you resume it on the Connections screen. It paused because "+
			pauseWords(reason)+".", 0)
	if err != nil {
		return fmt.Errorf("telling the owner mailbox %d paused: %w", id, err)
	}
	return nil
}

// Resume lets a paused mailbox send again. Only the owner's button calls it
// (invariant 16); nothing lifts a pause on its own. A mailbox that is not
// paused is left as it is.
func (s *Service) Resume(ctx context.Context, id int64) error {
	_, err := s.change(ctx, id, actionlog.Entry{Type: actionlog.MailboxResumed},
		`UPDATE mailboxes SET status = 'ok', pause_reason = '', resumed_at = ? WHERE id = ? AND status = 'paused'`,
		store.Ms(s.clock.Now()), id)
	return err
}

// pauseWords says a pause reason in the owner's words.
func pauseWords(reason string) string {
	switch reason {
	case "bounces":
		return "too many of its messages bounced"
	case "stop_requests":
		return "too many people asked it to stop"
	case "refused":
		return "a receiving server refused its mail as spam or blocklisted"
	case "server_refused":
		return "a receiving server refused mail from your mail server"
	case "blocklisted":
		return "your mail server is on a public blocklist"
	case "login_rejected":
		return "its mail server rejected the login"
	}
	return reason
}
