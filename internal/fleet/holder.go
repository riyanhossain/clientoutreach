package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Holder returns the slot of the bot that holds value, of kind, in the contact
// register: the last bot whose claim on it was allowed, even once its 30 days
// have passed. value is normalised as the register stores it. The fleet passes
// an inbox item on only to its person's holder (R6-3).
func (s *Store) Holder(ctx context.Context, kind, value string) (slot int, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT holder_slot FROM contacts WHERE kind = ? AND value = ?`, kind, value).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("reading the holder of a %s: %w", kind, err)
	}
	return slot, true, nil
}
