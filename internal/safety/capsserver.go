package safety

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The server-wide ramp (architecture-fleet §13.3): own_server mailboxes all
// send from the owner's one server address, so their first contacts together
// start at 20 a day and climb to 300 over 42 days from the first own_server
// send, whatever each mailbox would allow. Like every guardrail, it is not a
// setting.
const (
	serverRampStartPerDay = 20
	serverRampEndPerDay   = 300
	serverRampDays        = 42
)

// serverFull reports whether a send of action from sd must wait for the
// server-wide ramp: it is an own_server first contact, and today's first
// contacts from every own_server mailbox, paused and removed ones included,
// have reached the ramp's value.
func serverFull(ctx context.Context, q querier, sd sender, action string, h hours, now time.Time) (bool, error) {
	if sd.mailbox == nil || sd.mailbox.Way != "own_server" || action != "first_contact" {
		return false, nil
	}
	limit, _, err := serverCap(ctx, q, h, now)
	if err != nil {
		return false, err
	}
	var used int
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger l JOIN mailboxes m ON m.id = l.mailbox_id
		WHERE m.way = 'own_server' AND l.action = 'first_contact' AND l.intent_at >= ? AND l.intent_at < ?
			AND l.failed_at IS NULL`, store.Ms(h.at(now, 0, 0)), store.Ms(h.at(now, 1, 0))).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("counting today's own_server first contacts: %w", err)
	}
	return used >= limit, nil
}

// serverCap returns the server-wide ramp's value on at's local day, and
// whether it is still climbing. The ramp starts at the first own_server
// send, which is the earliest ramp start of an own_server mailbox, since
// each starts at its first confirmed send.
func serverCap(ctx context.Context, q querier, h hours, at time.Time) (int, bool, error) {
	var first sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MIN(ramp_started_at) FROM mailboxes WHERE way = 'own_server'`).Scan(&first)
	if err != nil {
		return 0, false, fmt.Errorf("reading the first own_server send: %w", err)
	}
	r := ramp{StartPerDay: serverRampStartPerDay, EndPerDay: serverRampEndPerDay, Days: serverRampDays}
	limit, ramping := r.at(h, store.FromMs(first.Int64), at)
	return limit, ramping, nil
}
