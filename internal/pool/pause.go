package pool

import (
	"context"
	"database/sql"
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
	var paused []Mailbox
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		paused, err = s.pauseTx(ctx, tx, reason, `id = ?`, id)
		return err
	})
	if err == nil && len(paused) == 0 {
		_, err = s.Get(ctx, id) // only a missing mailbox is an error
	}
	if err != nil {
		return err
	}
	return s.alertPaused(ctx, paused, reason)
}

// pauseTx pauses, in tx, the ok mailboxes that the SQL condition where
// matches, records mailbox.paused for each, and returns them for
// alertPaused once tx commits. Mailboxes already paused or removed are left
// as they are.
func (s *Service) pauseTx(ctx context.Context, tx *sql.Tx, reason, where string, args ...any) ([]Mailbox, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE mailboxes SET status = 'paused', pause_reason = ?, paused_at = ?
		WHERE status = 'ok' AND (`+where+`) RETURNING `+columns,
		append([]any{reason, store.Ms(s.clock.Now())}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("pausing mailboxes for %s: %w", reason, err)
	}
	var paused []Mailbox
	for rows.Next() {
		m, err := scanMailbox(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("pausing mailboxes for %s: %w", reason, err)
		}
		paused = append(paused, m)
	}
	// The rows hold tx's only connection, so they close before the actions are written.
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("pausing mailboxes for %s: %w", reason, err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pausing mailboxes for %s: %w", reason, err)
	}
	for _, m := range paused {
		if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.MailboxPaused, Channel: "email",
			Reason: reason, Detail: map[string]any{"mailbox_id": m.ID}}); err != nil {
			return nil, err
		}
	}
	return paused, nil
}

// alertPaused tells the owner of each mailbox in paused that it paused for
// reason. Only the owner can resume a mailbox (invariant 16), so the owner
// must hear of every pause.
func (s *Service) alertPaused(ctx context.Context, paused []Mailbox, reason string) error {
	for _, m := range paused {
		err := s.notify.Alert(ctx, notify.KindChannelStopped, "Mailbox "+m.Address+" paused",
			"It sends nothing, replies included, until you resume it on the Connections screen. It paused because "+
				pauseWords(reason)+".", 0)
		if err != nil {
			return fmt.Errorf("telling the owner mailbox %d paused: %w", m.ID, err)
		}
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
	case "sender_refused":
		return "its mail server refused to send from it, for example over a daily limit"
	case "server_unreachable":
		return "its mail server could not be reached three times in a row"
	}
	return reason
}
