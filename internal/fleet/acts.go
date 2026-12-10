package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrAccountCap is returned by BeginAct when the account has done today's
	// cap of the action, counted across every agent that shares it (R6-7).
	ErrAccountCap = errors.New("the account's cap for today is reached")
	// ErrReadLimit is returned by CountRead when the account has done today's
	// reads of the kind.
	ErrReadLimit = errors.New("the account's read limit for today is reached")
)

// Act is one browser action for an agent's message (architecture-fleet
// §16.5). It holds no target and no text.
type Act struct {
	AgentID                     string
	MessageID                   int64
	Env                         int
	Network, Action, ExternalID string
}

// The account caps' ramp (§16.5): a newly live account starts at
// accountRampStartPerDay of each action a day and climbs in a straight line to
// the cap over accountRampDays from going live. Like every guardrail, it is
// not a setting.
const (
	accountRampStartPerDay = 2
	accountRampDays        = 14
)

// AccountCap returns how many of action an account on network may do on the
// day of now, having gone live at liveAt. An unknown network or action gets 0.
func AccountCap(network, action string, liveAt, now time.Time) int {
	var limit int
	switch network + "/" + action {
	case "linkedin/connect", "linkedin/comment":
		limit = 10
	case "linkedin/message":
		limit = 15
	default:
		return 0
	}
	days := int(now.Sub(liveAt) / (24 * time.Hour))
	switch {
	case days <= 0:
		return accountRampStartPerDay
	case days >= accountRampDays:
		return limit
	}
	return accountRampStartPerDay + (limit-accountRampStartPerDay)*days/accountRampDays
}

// ReadLimit returns how many reads of kind an account on network may do a
// day. An unknown network or kind gets 0.
func ReadLimit(network, kind string) int {
	switch network + "/" + kind {
	case "linkedin/search":
		return 10
	case "linkedin/inbox":
		return 48
	}
	return 0
}

// BeginAct records the intent of a before the fleet acts, in one transaction
// (architecture-fleet §16.5):
//
//  1. A message whose act did not fail returns that first act and done. One
//     whose outcome never came back is done too, so nothing is sent twice.
//  2. The account must be live (ErrNotLive).
//  3. Today's acts of the action on the account that did not fail, by every
//     agent, must be under AccountCap (ErrAccountCap).
//  4. The intent is written, over the row of an act that failed.
func (s *Store) BeginAct(ctx context.Context, a Act) (earlier Act, done bool, err error) {
	if !validAgentID(a.AgentID) || a.MessageID <= 0 || a.Network == "" || a.Action == "" {
		return Act{}, false, fmt.Errorf("beginning an act for agent %q: %w", a.AgentID, ErrInvalid)
	}
	now := s.clock.Now()
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if earlier, done, err = actedOn(ctx, tx, a); err != nil || done {
			return err
		}
		var liveAt int64
		err := tx.QueryRowContext(ctx, `SELECT live_at FROM accounts WHERE env_slot = ? AND network = ? AND state = 'live'`,
			a.Env, a.Network).Scan(&liveAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotLive
		}
		if err != nil {
			return err
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM browser_acts
			WHERE env_slot = ? AND network = ? AND action = ? AND day = ? AND failed_at IS NULL`,
			a.Env, a.Network, a.Action, localDay(now)).Scan(&used); err != nil {
			return err
		}
		if used >= AccountCap(a.Network, a.Action, fromMs(liveAt), now) {
			return ErrAccountCap
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO browser_acts
			(agent_id, message_id, env_slot, network, action, day, intent_at, done_at, failed_at, external_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL, '')
			ON CONFLICT (agent_id, message_id) DO UPDATE SET env_slot = excluded.env_slot, network = excluded.network,
				action = excluded.action, day = excluded.day, intent_at = excluded.intent_at,
				done_at = NULL, failed_at = NULL, external_id = ''`,
			a.AgentID, a.MessageID, a.Env, a.Network, a.Action, localDay(now), ms(now))
		return err
	})
	if err != nil {
		return Act{}, false, fmt.Errorf("beginning an act for agent %s: %w", a.AgentID, err)
	}
	return earlier, done, nil
}

// actedOn returns the act already recorded for a's agent and message, and
// true, unless there is none or it failed.
func actedOn(ctx context.Context, tx *sql.Tx, a Act) (Act, bool, error) {
	earlier := Act{AgentID: a.AgentID, MessageID: a.MessageID}
	var failed bool
	err := tx.QueryRowContext(ctx, `SELECT env_slot, network, action, external_id, failed_at IS NOT NULL
		FROM browser_acts WHERE agent_id = ? AND message_id = ?`, a.AgentID, a.MessageID).
		Scan(&earlier.Env, &earlier.Network, &earlier.Action, &earlier.ExternalID, &failed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && failed) {
		return Act{}, false, nil
	}
	if err != nil {
		return Act{}, false, err
	}
	return earlier, true, nil
}

// EndAct records the outcome of the act BeginAct began for the agent
// agentID's message messageID: sent, with the network's externalID, or failed before
// the final step, which frees its place in the account's count and lets the
// message act again. An act that is not in progress is ErrInvalid. When the
// outcome is unknown, the caller leaves the act as it is.
func (s *Store) EndAct(ctx context.Context, agentID string, messageID int64, externalID string, sent bool) error {
	column := "failed_at"
	if sent {
		column = "done_at"
	}
	res, err := s.db.ExecContext(ctx, `UPDATE browser_acts SET `+column+` = ?, external_id = ?
		WHERE agent_id = ? AND message_id = ? AND done_at IS NULL AND failed_at IS NULL`,
		ms(s.clock.Now()), externalID, agentID, messageID)
	if err != nil {
		return fmt.Errorf("ending an act for agent %s: %w", agentID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("ending an act for agent %s: %w", agentID, err)
	}
	if n == 0 {
		return fmt.Errorf("ending an act for agent %s: no act is in progress: %w", agentID, ErrInvalid)
	}
	return nil
}

// CountRead counts one read of kind by the account for network in env today,
// or refuses it with ErrReadLimit once today's reads reach ReadLimit.
func (s *Store) CountRead(ctx context.Context, env int, network, kind string) error {
	day := localDay(s.clock.Now())
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT count FROM browser_reads
			WHERE env_slot = ? AND network = ? AND kind = ? AND day = ?), 0)`, env, network, kind, day).Scan(&used); err != nil {
			return err
		}
		if used >= ReadLimit(network, kind) {
			return ErrReadLimit
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO browser_reads (env_slot, network, kind, day, count) VALUES (?, ?, ?, ?, 1)
			ON CONFLICT (env_slot, network, kind, day) DO UPDATE SET count = count + 1`, env, network, kind, day)
		return err
	})
	if err != nil {
		return fmt.Errorf("counting a %s read in environment %d: %w", kind, env, err)
	}
	return nil
}

// localDay is t's day, YYYY-MM-DD, in t's own location: the real clock's time
// is in the fleet's local zone (TZ), so caps follow the owner's day.
func localDay(t time.Time) string { return t.Format(time.DateOnly) }
