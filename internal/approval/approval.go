// Package approval is the queue of drafts waiting for the owner, and the
// owner's decisions on them. It only decides: the sequence runner schedules
// and sends the messages it approves.
package approval

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ErrNotPending is returned when an item, or the item a message belongs to,
// has already been decided or snoozed.
var ErrNotPending = errors.New("approval item is not pending")

const (
	kindSequence = "sequence"
	kindReply    = "reply"

	statusPending  = "pending"
	statusApproved = "approved"
	statusRejected = "rejected"
	statusSnoozed  = "snoozed"
)

// Item is one entry in the queue: a whole sequence for an enrolment, or a
// single drafted reply. Kind is "sequence" or "reply"; Status is "pending",
// "approved", "rejected" or "snoozed". A zero EnrollmentID means none.
type Item struct {
	ID           int64
	Kind         string
	EnrollmentID int64
	LeadID       int64
	Urgent       bool
	Status       string
	CreatedAt    time.Time
}

// Service reads and decides approval items.
type Service struct {
	db       *sql.DB
	settings *settings.Store
	log      *actionlog.Log
	messages *message.Store
	clock    clock.Clock
}

// New returns a Service over db.
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, settings: st, log: l, messages: message.New(db, c), clock: c}
}

// Submit queues it with its messages, which must all be outbound drafts, and
// returns the new item's id. it.ID and it.Status are ignored. When auto mode
// is on for the channel and action of every message, the item is approved at
// once.
func (s *Service) Submit(ctx context.Context, it Item, messageIDs []int64) (int64, error) {
	var id int64
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		id, err = s.SubmitTx(ctx, tx, it, messageIDs)
		return err
	})
	return id, err
}

// SubmitTx is Submit run on the caller's tx, so drafts inserted in tx can be
// queued with them and everything commits or rolls back together.
func (s *Service) SubmitTx(ctx context.Context, tx *sql.Tx, it Item, messageIDs []int64) (int64, error) {
	id, err := s.submit(ctx, tx, it, messageIDs)
	if err != nil {
		return 0, fmt.Errorf("submitting approval item: %w", err)
	}
	return id, nil
}

func (s *Service) submit(ctx context.Context, tx *sql.Tx, it Item, messageIDs []int64) (int64, error) {
	if it.Kind != kindSequence && it.Kind != kindReply {
		return 0, fmt.Errorf("unknown kind %q", it.Kind)
	}
	if len(messageIDs) == 0 {
		return 0, errors.New("no messages")
	}
	auto, err := s.checkDrafts(ctx, tx, it.Kind, messageIDs)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO approval_items
		(kind, enrollment_id, lead_id, urgent, status, reject_reason, created_at)
		VALUES (?, ?, ?, ?, ?, '', ?)`,
		it.Kind, nullID(it.EnrollmentID), it.LeadID, it.Urgent, statusPending, store.Ms(s.clock.Now()))
	if err != nil {
		return 0, fmt.Errorf("inserting item: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("reading item id: %w", err)
	}
	for _, mid := range messageIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, id, mid); err != nil {
			return 0, fmt.Errorf("linking message %d: %w", mid, err)
		}
	}
	if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type: actionlog.ApprovalSubmitted, LeadID: it.LeadID,
		Detail: map[string]any{"item_id": id, "kind": it.Kind, "message_ids": messageIDs},
	}); err != nil {
		return 0, err
	}
	if auto {
		if err := s.approve(ctx, tx, id, "auto"); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// checkDrafts confirms every message is an outbound draft, and reports
// whether auto mode covers all of them. It reads through tx because the
// drafts may have been inserted in it, and the pool's one connection is
// held by tx.
func (s *Service) checkDrafts(ctx context.Context, tx *sql.Tx, kind string, messageIDs []int64) (bool, error) {
	st := s.settings.WithTx(tx)
	auto := true
	for _, id := range messageIDs {
		var channel, direction, status string
		var stepNo sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT channel, direction, status, step_no FROM messages WHERE id = ?`, id).
			Scan(&channel, &direction, &status, &stepNo)
		if err != nil {
			return false, fmt.Errorf("reading message %d: %w", id, err)
		}
		if direction != message.DirectionOut || status != message.StatusDraft {
			return false, fmt.Errorf("message %d is %s with status %q, not an outbound draft",
				id, direction, status)
		}
		on, err := st.AutoMode(ctx, channel, action(kind, int(stepNo.Int64)))
		if err != nil {
			return false, err
		}
		auto = auto && on
	}
	return auto, nil
}

// action names what a message does (architecture §6.2), which is how auto
// mode is keyed: a reply, the first step of a sequence, or a later step.
func action(kind string, stepNo int) string {
	switch {
	case kind == kindReply:
		return "reply"
	case stepNo <= 1:
		return "first_contact"
	default:
		return "follow_up"
	}
}

// Approve approves a pending item: its messages become "approved" and, for a
// sequence, its enrolment becomes "active".
func (s *Service) Approve(ctx context.Context, itemID int64) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.approve(ctx, tx, itemID, "owner")
	})
	if err != nil {
		return fmt.Errorf("approving item %d: %w", itemID, err)
	}
	return nil
}

// approve records cause ("owner" or "auto") so the log tells the owner's
// decisions from the ones auto mode made.
func (s *Service) approve(ctx context.Context, tx *sql.Tx, itemID int64, cause string) error {
	it, err := pendingItem(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if err := setMessages(ctx, tx, itemID, message.StatusApproved); err != nil {
		return err
	}
	if it.Kind == kindSequence {
		if err := s.setEnrollment(ctx, tx, it.EnrollmentID, "active", ""); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE approval_items SET status = ?, decided_at = ? WHERE id = ?`,
		statusApproved, store.Ms(s.clock.Now()), itemID); err != nil {
		return fmt.Errorf("updating item: %w", err)
	}
	var edited bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM approval_messages am
		JOIN messages m ON m.id = am.message_id
		WHERE am.item_id = ? AND m.original_body IS NOT NULL)`, itemID).Scan(&edited); err != nil {
		return fmt.Errorf("checking for edits: %w", err)
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type: actionlog.ApprovalApproved, LeadID: it.LeadID,
		Detail: map[string]any{"item_id": itemID, "edited": edited, "cause": cause},
	})
	return err
}

// Reject rejects a pending item for the owner's reason, which must not be
// blank and is stored as given. Its messages become "rejected" and, for a
// sequence, its enrolment is stopped.
func (s *Service) Reject(ctx context.Context, itemID int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("rejecting item %d: a reason is required", itemID)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		it, err := pendingItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if err := setMessages(ctx, tx, itemID, message.StatusRejected); err != nil {
			return err
		}
		if it.Kind == kindSequence {
			if err := s.setEnrollment(ctx, tx, it.EnrollmentID, "stopped", "rejected"); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE approval_items
			SET status = ?, reject_reason = ?, decided_at = ? WHERE id = ?`,
			statusRejected, reason, store.Ms(s.clock.Now()), itemID); err != nil {
			return fmt.Errorf("updating item: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ApprovalRejected, LeadID: it.LeadID, Reason: reason,
			Detail: map[string]any{"item_id": itemID},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("rejecting item %d: %w", itemID, err)
	}
	return nil
}

// Snooze hides a pending item until a future time, when Pending returns it
// again.
func (s *Service) Snooze(ctx context.Context, itemID int64, until time.Time) error {
	if !until.After(s.clock.Now()) {
		return fmt.Errorf("snoozing item %d: %v is not in the future", itemID, until)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		it, err := pendingItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE approval_items SET status = ?, snoozed_until = ? WHERE id = ?`,
			statusSnoozed, store.Ms(until), itemID); err != nil {
			return fmt.Errorf("updating item: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ApprovalSnoozed, LeadID: it.LeadID,
			Detail: map[string]any{"item_id": itemID, "until": until},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("snoozing item %d: %w", itemID, err)
	}
	return nil
}

// EditMessage replaces a queued message's subject and body while its item is
// pending. The first edit keeps the drafted body in original_body, so the
// owner's changes can be compared with what the model wrote. The log gets
// lengths, never the text.
func (s *Service) EditMessage(ctx context.Context, messageID int64, subject, body string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var status, oldBody string
		var leadID int64
		err := tx.QueryRowContext(ctx, `SELECT i.status, i.lead_id, m.body FROM approval_messages am
			JOIN approval_items i ON i.id = am.item_id
			JOIN messages m ON m.id = am.message_id
			WHERE am.message_id = ? ORDER BY i.id DESC LIMIT 1`, messageID).Scan(&status, &leadID, &oldBody)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("message is not in the approval queue: %w", err)
		}
		if err != nil {
			return fmt.Errorf("reading message: %w", err)
		}
		if status != statusPending {
			return ErrNotPending
		}
		// original_body on the right-hand side reads the row before the update,
		// so it is set from the current body only when it is still NULL.
		if _, err := tx.ExecContext(ctx, `UPDATE messages
			SET subject = ?, body = ?, original_body = COALESCE(original_body, body) WHERE id = ?`,
			subject, body, messageID); err != nil {
			return fmt.Errorf("updating message: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ApprovalEdited, LeadID: leadID,
			Detail: map[string]any{"message_id": messageID, "old_length": len(oldBody), "new_length": len(body)},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("editing message %d: %w", messageID, err)
	}
	return nil
}

// pendingItem reads an item inside tx and returns ErrNotPending unless it is
// pending, so a decision never overwrites an earlier one.
func pendingItem(ctx context.Context, tx *sql.Tx, itemID int64) (Item, error) {
	it, err := scanItem(tx.QueryRowContext(ctx, `SELECT `+itemColumns+` FROM approval_items WHERE id = ?`, itemID))
	if err != nil {
		return Item{}, fmt.Errorf("reading item: %w", err)
	}
	if it.Status != statusPending {
		return Item{}, ErrNotPending
	}
	return it, nil
}

// setMessages writes message status in SQL on tx: message.Store has no
// transactional update, and the change must commit with the decision.
func setMessages(ctx context.Context, tx *sql.Tx, itemID int64, status string) error {
	_, err := tx.ExecContext(ctx, `UPDATE messages SET status = ?
		WHERE id IN (SELECT message_id FROM approval_messages WHERE item_id = ?)`, status, itemID)
	if err != nil {
		return fmt.Errorf("setting messages %s: %w", status, err)
	}
	return nil
}

// setEnrollment is the only write approval makes to enrollments (architecture
// §3.1). A missing enrolment is an error, so the decision rolls back.
func (s *Service) setEnrollment(ctx context.Context, tx *sql.Tx, id int64, status, stopReason string) error {
	res, err := tx.ExecContext(ctx, `UPDATE enrollments SET status = ?, stop_reason = ?, updated_at = ?
		WHERE id = ?`, status, stopReason, store.Ms(s.clock.Now()), id)
	if err != nil {
		return fmt.Errorf("setting enrollment %d %s: %w", id, status, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting updated enrollments: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("enrollment %d: %w", id, sql.ErrNoRows)
	}
	return nil
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
