package fleet

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// RecordEvent appends an event of kind (architecture-fleet §5) for the agent
// agentID, or for the fleet itself when agentID is "". Detail must never hold
// an address, a lead's name, message text or a secret.
func (s *Store) RecordEvent(ctx context.Context, kind, agentID string, detail map[string]any) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return s.recordEvent(ctx, tx, kind, agentID, detail) })
}

// recordEvent appends an event inside tx, so a change and its event commit
// together. Agent "" means the fleet itself and is stored as NULL. Detail
// must never hold an address, a lead's name, message text or a secret.
func (s *Store) recordEvent(ctx context.Context, tx *sql.Tx, kind, agentID string, detail map[string]any) error {
	detailJSON := "{}"
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("recording event %s: encoding detail: %w", kind, err)
		}
		detailJSON = string(b)
	}
	agent := sql.NullString{String: agentID, Valid: agentID != ""}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (at, kind, agent_id, detail_json) VALUES (?, ?, ?, ?)`,
		ms(s.clock.Now()), kind, agent, detailJSON); err != nil {
		return fmt.Errorf("recording event %s: %w", kind, err)
	}
	return nil
}
