package approval

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const itemColumns = `id, kind, enrollment_id, lead_id, urgent, status, created_at`

// Pending returns the items waiting for the owner, urgent first and then
// oldest first. Snoozed items whose time has come become pending again here.
func (s *Service) Pending(ctx context.Context) ([]Item, error) {
	var items []Item
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE approval_items SET status = ?, snoozed_until = NULL
			WHERE status = ? AND snoozed_until <= ?`,
			statusPending, statusSnoozed, store.Ms(s.clock.Now())); err != nil {
			return fmt.Errorf("waking snoozed items: %w", err)
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+itemColumns+` FROM approval_items
			WHERE status = ? ORDER BY urgent DESC, created_at, id`, statusPending)
		if err != nil {
			return fmt.Errorf("listing items: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			it, err := scanItem(rows)
			if err != nil {
				return fmt.Errorf("scanning item: %w", err)
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listing pending approvals: %w", err)
	}
	return items, nil
}

// Get returns an item and its messages. A missing item is an error wrapping
// sql.ErrNoRows.
func (s *Service) Get(ctx context.Context, itemID int64) (Item, []message.Message, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx,
		`SELECT `+itemColumns+` FROM approval_items WHERE id = ?`, itemID))
	if err != nil {
		return Item{}, nil, fmt.Errorf("getting approval item %d: %w", itemID, err)
	}
	ids, err := s.messageIDs(ctx, itemID)
	if err != nil {
		return Item{}, nil, fmt.Errorf("getting approval item %d: %w", itemID, err)
	}
	ms := make([]message.Message, 0, len(ids))
	for _, id := range ids {
		m, err := s.messages.Get(ctx, id)
		if err != nil {
			return Item{}, nil, fmt.Errorf("getting approval item %d: %w", itemID, err)
		}
		ms = append(ms, m)
	}
	return it, ms, nil
}

// messageIDs is read in full before the messages are fetched, because the
// pool's single connection is held while rows are open.
func (s *Service) messageIDs(ctx context.Context, itemID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT message_id FROM approval_messages WHERE item_id = ? ORDER BY message_id`, itemID)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning message id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading message ids: %w", err)
	}
	return ids, nil
}

// Counts returns how many items are waiting and how many of those are
// urgent, counting snoozed items that are due as Pending would.
func (s *Service) Counts(ctx context.Context) (pending, urgent int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(urgent), 0) FROM approval_items
		WHERE status = ? OR (status = ? AND snoozed_until <= ?)`,
		statusPending, statusSnoozed, store.Ms(s.clock.Now())).Scan(&pending, &urgent)
	if err != nil {
		return 0, 0, fmt.Errorf("counting approvals: %w", err)
	}
	return pending, urgent, nil
}

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

func scanItem(row scanner) (Item, error) {
	var (
		it           Item
		enrollmentID sql.NullInt64
		createdAt    int64
	)
	if err := row.Scan(&it.ID, &it.Kind, &enrollmentID, &it.LeadID, &it.Urgent, &it.Status,
		&createdAt); err != nil {
		return Item{}, err
	}
	it.EnrollmentID = enrollmentID.Int64
	it.CreatedAt = store.FromMs(createdAt)
	return it, nil
}

// insert stores it as a pending item linked to messageIDs.
func (s *Service) insert(ctx context.Context, tx *sql.Tx, it Item, messageIDs []int64) (int64, error) {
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
	return id, nil
}

// checkDrafts confirms every message is an outbound draft. It reads through
// tx because the drafts may have been inserted in it, and the pool's one
// connection is held by tx.
func checkDrafts(ctx context.Context, tx *sql.Tx, messageIDs []int64) error {
	for _, id := range messageIDs {
		var direction, status string
		err := tx.QueryRowContext(ctx, `SELECT direction, status FROM messages WHERE id = ?`, id).
			Scan(&direction, &status)
		if err != nil {
			return fmt.Errorf("reading message %d: %w", id, err)
		}
		if direction != message.DirectionOut || status != message.StatusDraft {
			return fmt.Errorf("message %d is %s with status %q, not an outbound draft", id, direction, status)
		}
	}
	return nil
}
