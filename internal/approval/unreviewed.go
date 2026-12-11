package approval

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// unreviewedQuery finds the steps no person approved that have not started
// to go out: messages of an active enrolment, approved or scheduled, that a
// trusted campaign approved and that are in no item the owner approved, a
// spot check or an earlier returned sequence included. Only the log says who
// approved an item.
const unreviewedQuery = `
SELECT m.id, m.enrollment_id, m.lead_id FROM messages m
JOIN enrollments e ON e.id = m.enrollment_id
WHERE m.status IN (?, ?) AND e.status = 'active'
	AND EXISTS (SELECT 1 FROM approval_messages am JOIN actions a ON a.type = ?
		AND json_extract(a.detail_json, '$.item_id') = am.item_id
		WHERE am.message_id = m.id AND json_extract(a.detail_json, '$.cause') = ?)
	AND NOT EXISTS (SELECT 1 FROM approval_messages am JOIN actions a ON a.type = ?
		AND json_extract(a.detail_json, '$.item_id') = am.item_id
		WHERE am.message_id = m.id AND json_extract(a.detail_json, '$.cause') = ?)
ORDER BY m.enrollment_id, m.step_no, m.id`

// ReturnUnreviewed puts back in Approvals every step not yet sent that no
// person approved, as the owner turning send_without_review off does
// (architecture-r9 §8.4): its messages become drafts again, queued as one
// pending sequence item per enrolment, so nothing more goes out until the
// owner approves it.
func (s *Service) ReturnUnreviewed(ctx context.Context) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		groups, err := unreviewed(ctx, tx)
		if err != nil {
			return err
		}
		for _, g := range groups {
			if err := setDraft(ctx, tx, g.messageIDs); err != nil {
				return err
			}
			if _, err := s.insert(ctx, tx, Item{Kind: kindSequence, EnrollmentID: g.enrollmentID, LeadID: g.leadID},
				g.messageIDs); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("returning unreviewed steps to approvals: %w", err)
	}
	return nil
}

// unreviewedGroup is one enrolment's unreviewed steps.
type unreviewedGroup struct {
	enrollmentID, leadID int64
	messageIDs           []int64
}

// unreviewed reads every group before any is changed, because tx's one
// connection is busy while rows are open.
func unreviewed(ctx context.Context, tx *sql.Tx) ([]unreviewedGroup, error) {
	rows, err := tx.QueryContext(ctx, unreviewedQuery, message.StatusApproved, message.StatusScheduled,
		actionlog.ApprovalApproved, causeTrusted, actionlog.ApprovalApproved, causeOwner)
	if err != nil {
		return nil, fmt.Errorf("finding unreviewed steps: %w", err)
	}
	defer rows.Close()
	var groups []unreviewedGroup
	for rows.Next() {
		var id, enrollmentID, leadID int64
		if err := rows.Scan(&id, &enrollmentID, &leadID); err != nil {
			return nil, fmt.Errorf("scanning unreviewed step: %w", err)
		}
		if n := len(groups); n == 0 || groups[n-1].enrollmentID != enrollmentID {
			groups = append(groups, unreviewedGroup{enrollmentID: enrollmentID, leadID: leadID})
		}
		g := &groups[len(groups)-1]
		g.messageIDs = append(g.messageIDs, id)
	}
	return groups, rows.Err()
}

// setDraft makes messages drafts again. A message.send job already queued
// for one sends nothing, since it sends only a scheduled message.
func setDraft(ctx context.Context, tx *sql.Tx, ids []int64) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET status = ? WHERE id = ?`,
			message.StatusDraft, id); err != nil {
			return fmt.Errorf("returning message %d to draft: %w", id, err)
		}
	}
	return nil
}
