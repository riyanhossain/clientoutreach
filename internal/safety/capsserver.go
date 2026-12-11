package safety

import (
	"context"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ServerCeiling is how many messages to leads the owner's mail server sends
// in a day (architecture-r9 §8.2, invariant R9-4): own_server mailboxes all
// send from its one address, so their first contacts, follow-ups and replies
// together stop at 20 a day, whatever each mailbox would allow. The registry
// holds every agent to the same number. Like every guardrail, it is a
// constant, not a setting.
const ServerCeiling = 20

// serverFull reports whether a send from sd must wait for ServerCeiling: sd
// is an own_server mailbox, and today's sends from every own_server mailbox,
// paused and removed ones included, have reached it. A failed send does not
// count; one whose outcome is unknown does, because it may have gone out. A
// preflight test or an owner alert writes no ledger row, so it never counts.
func serverFull(ctx context.Context, q querier, sd sender, h hours, now time.Time) (bool, error) {
	if sd.mailbox == nil || sd.mailbox.Way != "own_server" {
		return false, nil
	}
	var used int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger l JOIN mailboxes m ON m.id = l.mailbox_id
		WHERE m.way = 'own_server' AND l.intent_at >= ? AND l.intent_at < ? AND l.failed_at IS NULL`,
		store.Ms(h.at(now, 0, 0)), store.Ms(h.at(now, 1, 0))).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("counting today's own_server sends: %w", err)
	}
	return used >= ServerCeiling, nil
}
