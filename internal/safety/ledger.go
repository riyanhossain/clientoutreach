package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ErrAlreadySent is returned by Begin for a message whose send succeeded or
// has an unknown outcome. Such a message is never sent again automatically.
var ErrAlreadySent = errors.New("message already sent or its send is unresolved")

// ErrNotNow is returned by Begin, which then writes nothing, when today's cap
// for the channel and action is already full, another of its sends began
// under 90 seconds ago, or, in a fleet, the fleet no longer allows the send.
// Authorize passed the send on an earlier read, and something since changed;
// schedule it again with NextSlot, and Authorize gives the exact reason.
var ErrNotNow = errors.New("send must wait")

// unresolvedAfter is how long an intent may stay open before Unresolved
// reports it: longer than any send takes, so it is not one still going out.
const unresolvedAfter = 2 * time.Minute

// LedgerEntry is a send the guard recorded just before it went out.
type LedgerEntry struct {
	ID, MessageID   int64
	Channel, Action string
	To              string
	IntentAt        time.Time
}

// Begin records the intent to send s just before it goes out, records
// send.attempted, and returns the ledger row's id. A message whose earlier
// send failed reuses that row. A message whose send succeeded or has an
// unknown outcome gets ErrAlreadySent. Otherwise, when today's cap is full or
// another send on the channel and action began under 90 seconds ago, Begin
// writes nothing and returns ErrNotNow. In a fleet it first asks the fleet
// again, and returns ErrNotNow unless the fleet still allows the send.
func (g *Guard) Begin(ctx context.Context, s Send) (int64, error) {
	if err := g.recheckFleet(ctx, s); err != nil {
		return 0, fmt.Errorf("beginning the send of message %d: %w", s.MessageID, err)
	}
	var id int64
	err := store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		var failedAt sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT id, failed_at FROM send_ledger WHERE message_id = ?`, s.MessageID).
			Scan(&id, &failedAt)
		found := !errors.Is(err, sql.ErrNoRows)
		if found && err != nil {
			return err
		}
		if found && !failedAt.Valid {
			return ErrAlreadySent
		}
		now := g.clock.Now()
		if err := recheckLimits(ctx, tx, g.settings.WithTx(tx), s, now); err != nil {
			return err
		}
		if found {
			_, err = tx.ExecContext(ctx,
				`UPDATE send_ledger SET intent_at = ?, failed_at = NULL, fail_reason = '' WHERE id = ?`, store.Ms(now), id)
		} else {
			id, err = insertIntent(ctx, tx, s, store.Ms(now))
		}
		if err != nil {
			return err
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SendAttempted, Channel: s.Channel,
			LeadID: s.LeadID, Detail: map[string]any{"message_id": s.MessageID, "action": s.Action}})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("beginning the send of message %d: %w", s.MessageID, err)
	}
	return id, nil
}

func insertIntent(ctx context.Context, tx *sql.Tx, s Send, nowMs int64) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO send_ledger
		(message_id, channel, action, to_addr, intent_at, external_id, fail_reason) VALUES (?, ?, ?, ?, ?, '', '')`,
		s.MessageID, s.Channel, s.Action, s.To, nowMs)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Confirm records that the send in ledger row ledgerID went out, with the
// channel's id for it, and records send.succeeded. It also notes the
// channel's last success and, on the first confirmed email, starts the email
// ramp. The row must be open: neither confirmed nor failed. In a fleet, an
// email then claims its address and the lead's business with the fleet,
// after the commit, so a claim the fleet misses never undoes the send.
func (g *Guard) Confirm(ctx context.Context, ledgerID int64, externalID string) error {
	var row ledgerRow
	var now time.Time
	err := store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		var err error
		row, err = openRow(ctx, tx, ledgerID)
		if err != nil {
			return err
		}
		now = g.clock.Now()
		_, err = tx.ExecContext(ctx, `UPDATE send_ledger SET confirmed_at = ?, external_id = ? WHERE id = ?`,
			store.Ms(now), externalID, ledgerID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE channel_state SET last_success_at = ?, updated_at = ? WHERE channel = ?`,
			store.Ms(now), store.Ms(now), row.channel)
		if err != nil {
			return err
		}
		// The ramp paces email first contacts, so only an email starts it.
		if row.channel == "email" {
			if err := startRamp(ctx, g.settings.WithTx(tx), now); err != nil {
				return err
			}
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SendSucceeded, Channel: row.channel,
			LeadID: row.leadID, Detail: map[string]any{"message_id": row.messageID, "action": row.action}})
		return err
	})
	if err != nil {
		return fmt.Errorf("confirming send %d: %w", ledgerID, err)
	}
	g.claimSend(ctx, row, now)
	return nil
}

// startRamp sets ramp_started_at to now unless it is already set.
func startRamp(ctx context.Context, s *settings.Store, now time.Time) error {
	var started time.Time
	if err := s.Get(ctx, "ramp_started_at", &started); err != nil {
		return err
	}
	if !started.IsZero() {
		return nil
	}
	return s.Set(ctx, "ramp_started_at", now)
}

// Fail records that the send in ledger row ledgerID did not go out, with the
// reason, and records send.failed. Begin may then reuse the row for another
// attempt. The row must be open: neither confirmed nor failed.
func (g *Guard) Fail(ctx context.Context, ledgerID int64, reason string) error {
	err := store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		row, err := openRow(ctx, tx, ledgerID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE send_ledger SET failed_at = ?, fail_reason = ? WHERE id = ?`,
			store.Ms(g.clock.Now()), reason, ledgerID)
		if err != nil {
			return err
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SendFailed, Channel: row.channel,
			LeadID: row.leadID, Result: actionlog.ResultFailed, Reason: reason,
			Detail: map[string]any{"message_id": row.messageID, "action": row.action}})
		return err
	})
	if err != nil {
		return fmt.Errorf("failing send %d: %w", ledgerID, err)
	}
	return nil
}

// ledgerRow is what Confirm and Fail need from an open ledger row. The lead
// comes from the message, so their actions appear on the lead's timeline;
// to and the lead's website domain are what Confirm claims with the fleet.
type ledgerRow struct {
	channel, action, to, domain string
	messageID, leadID           int64
}

// openRow returns ledger row ledgerID if it is neither confirmed nor failed.
func openRow(ctx context.Context, tx *sql.Tx, ledgerID int64) (ledgerRow, error) {
	var r ledgerRow
	err := tx.QueryRowContext(ctx, `SELECT l.channel, l.action, l.to_addr, ld.domain, l.message_id, m.lead_id
		FROM send_ledger l JOIN messages m ON m.id = l.message_id JOIN leads ld ON ld.id = m.lead_id
		WHERE l.id = ? AND l.confirmed_at IS NULL AND l.failed_at IS NULL`, ledgerID).
		Scan(&r.channel, &r.action, &r.to, &r.domain, &r.messageID, &r.leadID)
	if err != nil {
		return ledgerRow{}, fmt.Errorf("reading open ledger row %d: %w", ledgerID, err)
	}
	return r, nil
}

// Unresolved returns the sends with an unknown outcome, oldest first: intents
// older than two minutes that were neither confirmed nor failed. The owner
// resolves each one; none is retried automatically.
func (g *Guard) Unresolved(ctx context.Context) ([]LedgerEntry, error) {
	rows, err := g.db.QueryContext(ctx, `SELECT id, message_id, channel, action, to_addr, intent_at
		FROM send_ledger WHERE confirmed_at IS NULL AND failed_at IS NULL AND intent_at < ?
		ORDER BY intent_at, id`, store.Ms(g.clock.Now().Add(-unresolvedAfter)))
	if err != nil {
		return nil, fmt.Errorf("listing unresolved sends: %w", err)
	}
	defer rows.Close()
	entries := []LedgerEntry{}
	for rows.Next() {
		var e LedgerEntry
		var intentAt int64
		if err := rows.Scan(&e.ID, &e.MessageID, &e.Channel, &e.Action, &e.To, &intentAt); err != nil {
			return nil, fmt.Errorf("listing unresolved sends: %w", err)
		}
		e.IntentAt = store.FromMs(intentAt)
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing unresolved sends: %w", err)
	}
	return entries, nil
}
