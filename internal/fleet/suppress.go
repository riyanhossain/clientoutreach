package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// ErrFreeMailDomain is returned by Suppress for a free-mail domain such as
// gmail.com: unrelated people share it, so it is never suppressed whole.
var ErrFreeMailDomain = errors.New("a free-mail domain cannot be suppressed")

// Suppress adds e to the shared do-not-contact list with its value
// normalised, and records suppression.added without the value. An entry
// already on the list is left as it is: added is false and nothing is
// recorded. Entries are permanent; nothing edits or removes one.
func (s *Store) Suppress(ctx context.Context, e fleetclient.Suppression) (added bool, err error) {
	if !validSlot(e.Slot) {
		return false, fmt.Errorf("suppressing for slot %d: %w", e.Slot, ErrInvalid)
	}
	var value string
	switch e.Kind {
	case "email":
		value = leads.NormalizeEmail(e.Value)
	case "domain":
		value = leads.NormalizeDomain(e.Value)
		if leads.IsFreeMail(value) {
			return false, ErrFreeMailDomain
		}
	default:
		return false, fmt.Errorf("suppressing kind %q: %w", e.Kind, ErrInvalid)
	}
	if value == "" {
		return false, fmt.Errorf("suppressing %s: the value is not valid: %w", e.Kind, ErrInvalid)
	}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO suppressions (kind, value, reason, slot, created_at)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (kind, value) DO NOTHING`,
			e.Kind, value, e.Reason, e.Slot, ms(s.clock.Now()))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		added = true
		// The value is left out: it may be a person's address.
		return s.recordEvent(ctx, tx, "suppression.added", e.Slot, map[string]any{"kind": e.Kind})
	})
	if err != nil {
		return false, fmt.Errorf("suppressing %s: %w", e.Kind, err)
	}
	return added, nil
}
