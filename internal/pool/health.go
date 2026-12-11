package pool

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// healthWindow is how far back a mailbox's health looks, unless the owner
// resumed it more recently (PRD-v2 §9.3).
const healthWindow = 7 * 24 * time.Hour

// Event is what came back about one message of a mailbox: a bounce, a stop
// request, or a refusal as spam or blocklisted. NamesServer marks a refusal
// that names the owner's mail server's address.
type Event struct {
	MailboxID   int64
	Kind        string // "bounce", "stop" or "refusal"
	MessageID   int64
	NamesServer bool
}

// Record adds e to its mailbox's history and, in the same transaction,
// applies the health rules (architecture-fleet §13.3) to the window from the
// later of 7 days ago and the mailbox's last resume. Refusals that name the
// server from two receiving domains pause every own_server mailbox; until
// then such a refusal pauses its mailbox like any other. It returns the
// pause reason when e paused a mailbox, after telling the owner, and "" when
// it did not. The same event recorded again is ignored, and so is a stop
// from a lead whose stop the mailbox already holds: PRD-v2 §9.3 counts
// people, not messages.
func (s *Service) Record(ctx context.Context, e Event) (pausedFor string, err error) {
	var paused []Mailbox
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if e.Kind == "stop" {
			if counted, err := stopCounted(ctx, tx, e); err != nil || counted {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO mailbox_events (mailbox_id, kind, message_id, names_server, at)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (kind, message_id) DO NOTHING`,
			e.MailboxID, e.Kind, e.MessageID, e.NamesServer, store.Ms(s.clock.Now()))
		if err != nil {
			return fmt.Errorf("recording a %s for mailbox %d: %w", e.Kind, e.MailboxID, err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		if e.Kind == "refusal" && e.NamesServer {
			domains, err := s.serverRefusalDomains(ctx, tx)
			if err != nil {
				return err
			}
			if domains >= 2 {
				pausedFor = "server_refused"
				paused, err = s.pauseTx(ctx, tx, pausedFor, `way = 'own_server' OR id = ?`, e.MailboxID)
				return err
			}
		}
		if pausedFor, err = s.verdict(ctx, tx, e.MailboxID); err != nil || pausedFor == "" {
			return err
		}
		paused, err = s.pauseTx(ctx, tx, pausedFor, `id = ?`, e.MailboxID)
		return err
	})
	if err != nil || len(paused) == 0 {
		return "", err
	}
	return pausedFor, s.alertPaused(ctx, paused, pausedFor)
}

// stopCounted reports whether stop e's mailbox already holds a stop from the
// lead who sent e's message. It reads in Record's transaction, so two stops
// from one lead handled at once still count once.
func stopCounted(ctx context.Context, tx *sql.Tx, e Event) (bool, error) {
	var counted bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mailbox_events ev
		JOIN messages earlier ON earlier.id = ev.message_id
		JOIN messages m ON m.id = ? AND m.lead_id = earlier.lead_id
		WHERE ev.kind = 'stop' AND ev.mailbox_id = ?)`, e.MessageID, e.MailboxID).Scan(&counted)
	if err != nil {
		return false, fmt.Errorf("checking mailbox %d for an earlier stop from the lead of message %d: %w",
			e.MailboxID, e.MessageID, err)
	}
	return counted, nil
}

// serverRefusalDomains counts the receiving domains, by the lower-cased
// domain of each refused message's to_addr, whose refusals of own_server
// mail named the server in the server's window: from the later of 7 days ago
// and the last resume of any own_server mailbox. One lead can forge a
// refusal, so only a second domain pauses the server (architecture-fleet
// §13.3).
func (s *Service) serverRefusalDomains(ctx context.Context, tx *sql.Tx) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT lower(substr(m.to_addr, instr(m.to_addr, '@') + 1)))
		FROM mailbox_events ev
		JOIN mailboxes mb ON mb.id = ev.mailbox_id AND mb.way = 'own_server'
		JOIN messages m ON m.id = ev.message_id
		WHERE ev.kind = 'refusal' AND ev.names_server
			AND ev.at >= max(?, (SELECT COALESCE(MAX(resumed_at), 0) FROM mailboxes WHERE way = 'own_server'))`,
		store.Ms(s.clock.Now().Add(-healthWindow))).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting the domains that refused mail naming the server: %w", err)
	}
	return n, nil
}

// verdict returns the pause reason mailbox id's health window calls for, or
// "" when it is healthy.
func (s *Service) verdict(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var resumedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(resumed_at, 0) FROM mailboxes WHERE id = ?`, id).
		Scan(&resumedAt); err != nil {
		return "", fmt.Errorf("reading mailbox %d: %w", id, err)
	}
	since := max(store.Ms(s.clock.Now().Add(-healthWindow)), resumedAt)

	var bounces, stops, refusals, sends, people int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(kind = 'bounce'), 0), COALESCE(SUM(kind = 'stop'), 0),
		COALESCE(SUM(kind = 'refusal'), 0) FROM mailbox_events WHERE mailbox_id = ? AND at >= ?`, id, since).
		Scan(&bounces, &stops, &refusals)
	if err != nil {
		return "", fmt.Errorf("counting mailbox %d's events: %w", id, err)
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT to_addr) FROM send_ledger
		WHERE mailbox_id = ? AND confirmed_at >= ?`, id, since).Scan(&sends, &people)
	if err != nil {
		return "", fmt.Errorf("counting mailbox %d's sends: %w", id, err)
	}

	// The minimum of 3 keeps a mailbox from pausing on one or two bounces,
	// yet is reached by one that sends only a handful a day. Stop requests come
	// before bounces because their pause also sends campaigns back to review all.
	switch {
	case refusals > 0:
		return "refused", nil
	case stops >= 3 && stops*100 > people*3:
		return "stop_requests", nil
	case bounces >= 3 && bounces*100 > sends*5:
		return "bounces", nil
	}
	return "", nil
}
