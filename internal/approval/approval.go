// Package approval is the queue of drafts waiting for the owner, the owner's
// decisions on them, and each campaign's trust. It only decides: the
// sequence runner schedules and sends the messages it approves.
package approval

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	kindSequence  = "sequence"
	kindReply     = "reply"
	kindSocial    = "social"
	kindSpotCheck = "spot_check"

	statusPending  = "pending"
	statusApproved = "approved"
	statusRejected = "rejected"
	statusSnoozed  = "snoozed"

	// An approval's cause says who decided it: the owner, or a trusted
	// campaign at submission.
	causeOwner   = "owner"
	causeTrusted = "trusted"
)

// Item is one entry in the queue: a whole sequence for an enrolment, a
// single drafted reply, a single social draft, or a spot check of a sequence
// that a trusted campaign sent without waiting. Kind is "sequence", "reply",
// "social" or "spot_check"; Status is "pending", "approved", "rejected" or
// "snoozed". A zero EnrollmentID means none. FactsMatched is set by drafting
// when the fact check matched every statement of a sequence; Submit reads it,
// and it is not stored.
type Item struct {
	ID           int64
	Kind         string
	EnrollmentID int64
	LeadID       int64
	Urgent       bool
	Status       string
	CreatedAt    time.Time
	FactsMatched bool
}

// Service reads and decides approval items.
type Service struct {
	db       *sql.DB
	settings *settings.Store
	log      *actionlog.Log
	messages *message.Store
	clock    clock.Clock
}

// New returns a Service over db. It reads send_without_review from st.
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, settings: st, log: l, messages: message.New(db, c), clock: c}
}

// Submit queues it with its messages, which must all be outbound drafts, and
// returns the new item's id. it.ID and it.Status are ignored. A sequence
// whose FactsMatched is true is approved at once when its campaign is
// trusted and the owner turned send_without_review on; anything else waits
// for the owner, and replies and social items always wait (invariant 17,
// R6-5, R9-6).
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
	if it.Kind != kindSequence && it.Kind != kindReply && it.Kind != kindSocial {
		return 0, fmt.Errorf("unknown kind %q", it.Kind)
	}
	if len(messageIDs) == 0 {
		return 0, errors.New("no messages")
	}
	if err := checkDrafts(ctx, tx, messageIDs); err != nil {
		return 0, err
	}
	id, err := s.insert(ctx, tx, it, messageIDs)
	if err != nil {
		return 0, err
	}
	if it.Kind == kindSequence && it.FactsMatched {
		if err := s.approveTrusted(ctx, tx, id, it, messageIDs); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// Approve approves a pending item: its messages become "approved" and, for a
// sequence, its enrolment becomes "active". Approving a spot check changes
// only the item.
func (s *Service) Approve(ctx context.Context, itemID int64) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.approve(ctx, tx, itemID, causeOwner)
	})
	if err != nil {
		return fmt.Errorf("approving item %d: %w", itemID, err)
	}
	return nil
}

// approve records cause so the log tells the owner's decisions from trusted
// ones; only the owner's count towards trust.
func (s *Service) approve(ctx context.Context, tx *sql.Tx, itemID int64, cause string) error {
	it, err := pendingItem(ctx, tx, itemID)
	if err != nil {
		return err
	}
	// A spot check's messages were approved with its sequence and may have
	// gone out; setting them approved again would send them again. A
	// sequence whose enrolment ended while it waited, as when the lead
	// replied, sends nothing: its messages stay as the stop left them.
	live := it.Kind != kindSpotCheck
	if it.Kind == kindSequence {
		if live, err = enrollmentLive(ctx, tx, it.EnrollmentID); err != nil {
			return err
		}
	}
	if live {
		if err := setMessages(ctx, tx, itemID, message.StatusApproved); err != nil {
			return err
		}
	}
	if live && it.Kind == kindSequence {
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
	campaignID, err := campaignOf(ctx, tx, it.EnrollmentID)
	if err != nil {
		return err
	}
	if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type: actionlog.ApprovalApproved, CampaignID: campaignID, LeadID: it.LeadID,
		Detail: map[string]any{"item_id": itemID, "kind": it.Kind, "edited": edited, "cause": cause},
	}); err != nil {
		return err
	}
	if it.Kind == kindSequence && cause == causeOwner {
		return s.promote(ctx, tx, campaignID)
	}
	return nil
}

// Reject rejects a pending item for the owner's reason, which must not be
// blank and is stored as given. Its messages become "rejected" and, for a
// sequence, its enrolment is stopped. A rejected spot check stops what is
// left of its sequence and returns its campaign to review all.
func (s *Service) Reject(ctx context.Context, itemID int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("rejecting item %d: a reason is required", itemID)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		it, err := pendingItem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		campaignID, err := campaignOf(ctx, tx, it.EnrollmentID)
		if err != nil {
			return err
		}
		if err := s.withdraw(ctx, tx, it, campaignID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE approval_items
			SET status = ?, reject_reason = ?, decided_at = ? WHERE id = ?`,
			statusRejected, reason, store.Ms(s.clock.Now()), itemID); err != nil {
			return fmt.Errorf("updating item: %w", err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ApprovalRejected, CampaignID: campaignID, LeadID: it.LeadID, Reason: reason,
			Detail: map[string]any{"item_id": itemID, "kind": it.Kind},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("rejecting item %d: %w", itemID, err)
	}
	return nil
}

// withdraw keeps a rejected item's messages from going out. A spot check's
// sequence may be partly sent, so only its waiting messages are cancelled,
// and its enrolment stops only while it is active.
func (s *Service) withdraw(ctx context.Context, tx *sql.Tx, it Item, campaignID int64) error {
	if it.Kind != kindSpotCheck {
		if err := setMessages(ctx, tx, it.ID, message.StatusRejected); err != nil {
			return err
		}
		if it.Kind == kindSequence {
			return s.setEnrollment(ctx, tx, it.EnrollmentID, "stopped", "rejected")
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET status = ?
		WHERE id IN (SELECT message_id FROM approval_messages WHERE item_id = ?) AND status IN (?, ?)`,
		message.StatusCancelled, it.ID, message.StatusApproved, message.StatusScheduled); err != nil {
		return fmt.Errorf("cancelling waiting messages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE enrollments SET status = 'stopped', stop_reason = ?, updated_at = ?
		WHERE id = ? AND status = 'active'`,
		causeSpotCheckRejected, store.Ms(s.clock.Now()), it.EnrollmentID); err != nil {
		return fmt.Errorf("stopping enrollment %d: %w", it.EnrollmentID, err)
	}
	return s.setTrust(ctx, tx, campaignID, levelReviewAll, causeSpotCheckRejected)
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
// pending and the message has not started to go out. The first edit keeps
// the drafted body in original_body, so the owner's changes can be compared
// with what the model wrote. The log gets lengths, never the text. Editing a
// spot check returns its campaign to review all.
func (s *Service) EditMessage(ctx context.Context, messageID int64, subject, body string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var kind, itemStatus, status, oldBody string
		var enrollmentID sql.NullInt64
		var leadID int64
		err := tx.QueryRowContext(ctx, `SELECT i.kind, i.status, i.enrollment_id, i.lead_id, m.status, m.body
			FROM approval_messages am
			JOIN approval_items i ON i.id = am.item_id
			JOIN messages m ON m.id = am.message_id
			WHERE am.message_id = ? ORDER BY i.id DESC LIMIT 1`, messageID).
			Scan(&kind, &itemStatus, &enrollmentID, &leadID, &status, &oldBody)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("message is not in the approval queue: %w", err)
		}
		if err != nil {
			return fmt.Errorf("reading message: %w", err)
		}
		if itemStatus != statusPending {
			return ErrNotPending
		}
		if !slices.Contains([]string{message.StatusDraft, message.StatusApproved, message.StatusScheduled}, status) {
			return fmt.Errorf("the message is %s and can no longer change", status)
		}
		// original_body on the right-hand side reads the row before the update,
		// so it is set from the current body only when it is still NULL.
		if _, err := tx.ExecContext(ctx, `UPDATE messages
			SET subject = ?, body = ?, original_body = COALESCE(original_body, body) WHERE id = ?`,
			subject, body, messageID); err != nil {
			return fmt.Errorf("updating message: %w", err)
		}
		if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ApprovalEdited, LeadID: leadID,
			Detail: map[string]any{"message_id": messageID, "old_length": len(oldBody), "new_length": len(body)},
		}); err != nil {
			return err
		}
		if kind != kindSpotCheck {
			return nil
		}
		campaignID, err := campaignOf(ctx, tx, enrollmentID.Int64)
		if err != nil {
			return err
		}
		return s.setTrust(ctx, tx, campaignID, levelReviewAll, causeSpotCheckEdited)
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

// setEnrollment is the only write approval makes to enrollments besides a
// rejected spot check's stop (architecture §3.1). A missing enrolment is an
// error, so the decision rolls back.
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

// enrollmentLive reports whether enrolment id has neither stopped nor
// completed. A missing enrolment is an error, so the decision rolls back.
func enrollmentLive(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM enrollments WHERE id = ?`, id).Scan(&status); err != nil {
		return false, fmt.Errorf("reading enrollment %d: %w", id, err)
	}
	return status != "stopped" && status != "completed", nil
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
