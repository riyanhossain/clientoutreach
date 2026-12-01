package fleet

import (
	"context"
	"database/sql"
	"errors"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// browserNetwork reports whether channel names a browser network: "" and
// "email" are email.
func browserNetwork(channel string) bool { return channel != "" && channel != "email" }

// accountReason applies the account rules of a check on the browser network
// r.Channel (architecture-fleet §16.5) to the account the bot in r.Slot
// shares through its environment: "account_stopped" when it is stopped;
// "account_not_live" when the bot uses no environment, the environment has no
// account for the network, or the account is signed out or read only; and
// "account_cap" when today's acts of r.Action on it, by every bot, have
// reached AccountCap.
func (s *Store) accountReason(ctx context.Context, tx *sql.Tx, r fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	// EnvironmentOf reads outside tx, which the store's one connection holds,
	// so its lookup is joined here.
	var env int
	var state string
	var liveAt sql.Null[int64]
	err := tx.QueryRowContext(ctx, `SELECT a.env_slot, a.state, a.live_at FROM bots b
		JOIN accounts a ON a.env_slot = b.env_slot AND a.network = ?
		WHERE b.slot = ? AND b.archived_at IS NULL`, r.Channel, r.Slot).Scan(&env, &state, &liveAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fleetclient.CheckResult{Reason: "account_not_live"}, nil
	case err != nil:
		return fleetclient.CheckResult{}, err
	case state == "stopped":
		return fleetclient.CheckResult{Reason: "account_stopped"}, nil
	case state != "live":
		return fleetclient.CheckResult{Reason: "account_not_live"}, nil
	}
	now := s.clock.Now()
	var used int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM browser_acts
		WHERE env_slot = ? AND network = ? AND action = ? AND day = ? AND failed_at IS NULL`,
		env, r.Channel, r.Action, localDay(now)).Scan(&used); err != nil {
		return fleetclient.CheckResult{}, err
	}
	if used >= AccountCap(r.Channel, r.Action, fromMs(liveAt.V), now) {
		return fleetclient.CheckResult{Reason: "account_cap"}, nil
	}
	return fleetclient.CheckResult{Allowed: true}, nil
}
