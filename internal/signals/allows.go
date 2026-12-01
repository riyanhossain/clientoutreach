package signals

import (
	"context"
	"fmt"
)

// Allows reports whether the lead's signals on channel let the bot take
// action there toward target (invariant R6-6, the table of
// architecture-fleet §16.7). "comment" needs an intent_post whose URL is
// target; "connect" an intent_post or a comment_reply; "message" a
// connection_accepted or a message. Every other action is refused.
func (s *Store) Allows(ctx context.Context, leadID int64, channel, action, target string) (bool, error) {
	var query string
	args := []any{leadID, channel}
	switch action {
	case "comment":
		query = `SELECT EXISTS (SELECT 1 FROM signals WHERE lead_id = ? AND channel = ?
			AND kind = 'intent_post' AND url = ?)`
		args = append(args, target)
	case "connect":
		query = `SELECT EXISTS (SELECT 1 FROM signals WHERE lead_id = ? AND channel = ?
			AND kind IN ('intent_post', 'comment_reply'))`
	case "message":
		query = `SELECT EXISTS (SELECT 1 FROM signals WHERE lead_id = ? AND channel = ?
			AND kind IN ('connection_accepted', 'message'))`
	default:
		return false, nil
	}
	var ok bool
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&ok); err != nil {
		return false, fmt.Errorf("checking lead %d's signals for %s on %s: %w", leadID, action, channel, err)
	}
	return ok, nil
}
