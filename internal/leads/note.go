package leads

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// AddNote keeps the owner's note on lead id as a lead.noted action with the
// text in Detail["text"]. It changes no stage and no other row. A lead that
// does not exist returns sql.ErrNoRows. The error never carries the text.
func (s *Service) AddNote(ctx context.Context, id int64, text string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM leads WHERE id = ?`, id).Scan(&one); err != nil {
			return err
		}
		_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:   actionlog.LeadNoted,
			LeadID: id,
			Detail: map[string]any{"text": text},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("noting lead %d: %w", id, err)
	}
	return nil
}
