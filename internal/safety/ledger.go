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

// ErrAlreadySent is returned by Begin for a message or post target whose
// send succeeded or has an unknown outcome. Such a send is never made again
// automatically.
var ErrAlreadySent = errors.New("message already sent or its send is unresolved")

// ErrNotNow is returned by Begin, which then writes nothing, when today's cap
// for the channel and action, or with a pool for the mailbox and action, is
// already full, another of its sends began under 90 seconds ago, the mail
// server's ServerCeiling is reached, the mailbox has since paused, a preflight test's
// domain was tested under an hour ago, the agent emailed an owner alert
// under an hour ago, or, in a fleet, the fleet no longer
// allows the send. Authorize passed the send on an earlier read, and
// something since changed; schedule it again with NextSlot or NextSlotFor,
// and Authorize gives the exact reason.
var ErrNotNow = errors.New("send must wait")

// unresolvedAfter is how long an intent may stay open before Unresolved
// reports it: longer than any send takes, so it is not one still going out.
const unresolvedAfter = 2 * time.Minute

// LedgerEntry is a send the guard recorded just before it went out. A post's
// has its PostTargetID and MessageID 0.
type LedgerEntry struct {
	ID, MessageID   int64
	PostTargetID    int64 // 0 unless Action is post
	Channel, Action string
	To              string
	IntentAt        time.Time
}

// Begin records the intent to send s just before it goes out, records
// send.attempted, and returns the ledger row's id. A message whose earlier
// send failed reuses that row, from the mailbox s now names. A message whose
// send succeeded or has an unknown outcome gets ErrAlreadySent. Otherwise,
// when today's cap is full or another send on the channel and action began
// under 90 seconds ago, Begin writes nothing and returns ErrNotNow; with a
// pool those count the mailbox's own sends, ServerCeiling is checked again,
// and a mailbox paused since Authorize gets ErrNotNow too. In a fleet it
// first asks the fleet again, which for an own_server send takes the
// message's place in the server's day, and returns ErrNotNow unless the
// fleet still allows the send. A preflight test or an owner alert has no ledger
// row: see beginOwner.
// A post's row is its post target's, its cap and gap are its network's, and
// it never asks the fleet; a malformed one is an error (checkPost).
func (g *Guard) Begin(ctx context.Context, s Send) (int64, error) {
	id, err := g.begin(ctx, s)
	if err != nil {
		return 0, fmt.Errorf("beginning the send of %s: %w", subject(s.Action, s.MessageID, s.PostTargetID), err)
	}
	return id, nil
}

func (g *Guard) begin(ctx context.Context, s Send) (int64, error) {
	if err := checkPost(s); err != nil {
		return 0, err
	}
	sd, err := g.senderOf(ctx, s)
	if err != nil {
		return 0, err
	}
	if sd.mailbox != nil && sd.mailbox.Status != "ok" {
		return 0, fmt.Errorf("%w: %s is paused", ErrNotNow, sd)
	}
	if ownerOnly(s.Action) {
		return g.beginOwner(ctx, sd, s)
	}
	if err := g.recheckFleet(ctx, s); err != nil {
		return 0, err
	}
	var id int64
	err = store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		var failedAt sql.NullInt64
		// checkPost leaves exactly one of the two set; NULL never equals.
		err := tx.QueryRowContext(ctx, `SELECT id, failed_at FROM send_ledger WHERE message_id = ? OR post_target_id = ?`,
			nullID(s.MessageID), nullID(s.PostTargetID)).Scan(&id, &failedAt)
		found := !errors.Is(err, sql.ErrNoRows)
		if found && err != nil {
			return err
		}
		if found && !failedAt.Valid {
			return ErrAlreadySent
		}
		now := g.clock.Now()
		if err := recheckLimits(ctx, tx, g.settings.WithTx(tx), sd, s.Action, now); err != nil {
			return err
		}
		if found {
			// A failed first step may move to another mailbox, so the retry
			// counts against the one it now goes from.
			_, err = tx.ExecContext(ctx, `UPDATE send_ledger SET intent_at = ?, failed_at = NULL, fail_reason = '',
				mailbox_id = COALESCE(?, mailbox_id) WHERE id = ?`, store.Ms(now), nullID(s.MailboxID), id)
		} else {
			id, err = insertIntent(ctx, tx, s, store.Ms(now))
		}
		if err != nil {
			return err
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SendAttempted, Channel: s.Channel,
			LeadID: s.LeadID, Detail: detail(s.Action, s.MessageID, s.PostTargetID)})
		return err
	})
	return id, err
}

func insertIntent(ctx context.Context, tx *sql.Tx, s Send, nowMs int64) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO send_ledger
		(message_id, post_target_id, channel, action, to_addr, intent_at, external_id, fail_reason, mailbox_id)
		VALUES (?, ?, ?, ?, ?, ?, '', '', ?)`,
		nullID(s.MessageID), nullID(s.PostTargetID), s.Channel, s.Action, s.To, nowMs, nullID(s.MailboxID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Confirm records that the send in ledger row ledgerID went out, with the
// channel's id for it, and records send.succeeded. It also notes the
// channel's last success and, on the first confirmed email, starts the email
// ramp, and on its mailbox's first confirmed send, that mailbox's ramp. The
// row must be open: neither confirmed nor failed. In a fleet, an email then
// claims its address and the lead's business with the fleet, after the
// commit, so a claim the fleet misses never undoes the send. A post's row
// notes only its network's last success: no ramp, no mailbox, no claim. A
// negative ledgerID is a preflight test's or an owner alert's, as Begin
// returned it: see resolveOwner.
func (g *Guard) Confirm(ctx context.Context, ledgerID int64, externalID string) error {
	if ledgerID < 0 {
		return g.resolveOwner(ctx, -ledgerID, actionlog.Entry{Type: actionlog.SendSucceeded})
	}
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
		if row.mailboxID != 0 {
			if err := startMailboxRamp(ctx, tx, row.mailboxID, now); err != nil {
				return err
			}
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SendSucceeded, Channel: row.channel,
			LeadID: row.leadID, Detail: detail(row.action, row.messageID, row.postTargetID)})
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
// attempt. The row must be open: neither confirmed nor failed. A negative
// ledgerID is a preflight test's or an owner alert's, as Begin returned it:
// see resolveOwner.
func (g *Guard) Fail(ctx context.Context, ledgerID int64, reason string) error {
	if ledgerID < 0 {
		return g.resolveOwner(ctx, -ledgerID,
			actionlog.Entry{Type: actionlog.SendFailed, Result: actionlog.ResultFailed, Reason: reason})
	}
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
			Detail: detail(row.action, row.messageID, row.postTargetID)})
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
// A post's row has a post target instead: its message, lead, domain and
// mailbox are zero.
type ledgerRow struct {
	channel, action, to, domain  string
	messageID, leadID, mailboxID int64 // mailboxID is 0 for a send from no mailbox
	postTargetID                 int64
}

// openRow returns ledger row ledgerID if it is neither confirmed nor failed.
func openRow(ctx context.Context, tx *sql.Tx, ledgerID int64) (ledgerRow, error) {
	var r ledgerRow
	err := tx.QueryRowContext(ctx, `SELECT l.channel, l.action, l.to_addr, COALESCE(ld.domain, ''),
			COALESCE(l.message_id, 0), COALESCE(m.lead_id, 0), COALESCE(l.mailbox_id, 0), COALESCE(l.post_target_id, 0)
		FROM send_ledger l LEFT JOIN messages m ON m.id = l.message_id LEFT JOIN leads ld ON ld.id = m.lead_id
		WHERE l.id = ? AND l.confirmed_at IS NULL AND l.failed_at IS NULL`, ledgerID).
		Scan(&r.channel, &r.action, &r.to, &r.domain, &r.messageID, &r.leadID, &r.mailboxID, &r.postTargetID)
	if err != nil {
		return ledgerRow{}, fmt.Errorf("reading open ledger row %d: %w", ledgerID, err)
	}
	return r, nil
}

// Unresolved returns the sends with an unknown outcome, oldest first: intents
// older than two minutes that were neither confirmed nor failed, emails and
// posts alike. The owner resolves each one; none is retried automatically.
func (g *Guard) Unresolved(ctx context.Context) ([]LedgerEntry, error) {
	rows, err := g.db.QueryContext(ctx, `SELECT id, COALESCE(message_id, 0), COALESCE(post_target_id, 0), channel,
			action, to_addr, intent_at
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
		if err := rows.Scan(&e.ID, &e.MessageID, &e.PostTargetID, &e.Channel, &e.Action, &e.To, &intentAt); err != nil {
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
