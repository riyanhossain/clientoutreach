package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Holder returns the ID of the agent that holds value, of kind, in the
// contact register: the last agent whose claim on it was allowed, even once
// its 30 days have passed. value is normalised as the register stores it. The
// fleet passes an inbox item on only to its person's holder (R6-3).
func (s *Store) Holder(ctx context.Context, kind, value string) (agentID string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT agent_id FROM contacts WHERE kind = ? AND value = ?`, kind, value).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading the holder of a %s: %w", kind, err)
	}
	return agentID, true, nil
}
