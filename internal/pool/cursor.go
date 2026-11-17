package pool

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// SetInboxCursor saves at as the time of the newest message the inbox has
// processed from mailbox id, so its next read starts there. An unknown
// mailbox is an error wrapping sql.ErrNoRows.
func (s *Service) SetInboxCursor(ctx context.Context, id int64, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mailboxes SET inbox_cursor_at = ? WHERE id = ?`, nullTime(at), id)
	if err != nil {
		return fmt.Errorf("saving mailbox %d inbox cursor: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("saving mailbox %d inbox cursor: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("mailbox %d: %w", id, sql.ErrNoRows)
	}
	return nil
}
