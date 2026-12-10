package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotLive is returned by BeginAct when the act's account is missing or not
// live.
var ErrNotLive = errors.New("the account is not live")

// Account is one network signed in within one environment
// (architecture-fleet §16.3). StopReason is the last stop's, kept after the
// account signs in again; a time is zero until its move first happens.
type Account struct {
	Env                                            int
	Network, State, StopReason                     string
	TermsAcceptedAt, SignedInAt, LiveAt, StoppedAt time.Time
}

// Accounts returns the accounts in environment env, by network.
func (s *Store) Accounts(ctx context.Context, env int) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT env_slot, network, state, stop_reason, terms_accepted_at,
		signed_in_at, live_at, stopped_at FROM accounts WHERE env_slot = ? ORDER BY network`, env)
	if err != nil {
		return nil, fmt.Errorf("listing the accounts in environment %d: %w", env, err)
	}
	defer rows.Close()
	var accounts []Account
	for rows.Next() {
		var a Account
		var terms int64
		var signedIn, live, stopped sql.Null[int64]
		if err := rows.Scan(&a.Env, &a.Network, &a.State, &a.StopReason, &terms, &signedIn, &live, &stopped); err != nil {
			return nil, fmt.Errorf("listing the accounts in environment %d: %w", env, err)
		}
		a.TermsAcceptedAt, a.SignedInAt, a.LiveAt, a.StoppedAt = fromMs(terms), fromNullMs(signedIn), fromNullMs(live), fromNullMs(stopped)
		accounts = append(accounts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the accounts in environment %d: %w", env, err)
	}
	return accounts, nil
}

// AddAccount adds network to the active environment env, signed out, once the
// owner has accepted the network's terms at termsAcceptedAt (R6-10), and
// records account.added. An account already there is left as it is. A missing
// time or network, or an environment that is not active, is ErrInvalid.
func (s *Store) AddAccount(ctx context.Context, env int, network string, termsAcceptedAt time.Time) error {
	if network == "" || termsAcceptedAt.IsZero() {
		return fmt.Errorf("adding an account to environment %d: %w", env, ErrInvalid)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireEnvironment(ctx, tx, env); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO accounts (env_slot, network, state, stop_reason, terms_accepted_at, updated_at)
			VALUES (?, ?, 'signed_out', '', ?, ?) ON CONFLICT (env_slot, network) DO NOTHING`,
			env, network, ms(termsAcceptedAt), ms(s.clock.Now()))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return s.recordEvent(ctx, tx, "account.added", "", map[string]any{"env": env, "network": network})
	})
	if err != nil {
		return fmt.Errorf("adding an account to environment %d: %w", env, err)
	}
	return nil
}

// SetAccountState moves the account for network in env to state, by the moves
// of architecture-fleet §16.3 only, stamps the move's time and records its
// event. A stop records reason, one of §16.3's; every other move keeps the last
// stop's reason and ignores reason. Any other move, an unknown account or an
// unknown stop reason is ErrInvalid.
func (s *Store) SetAccountState(ctx context.Context, env int, network, state, reason string) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var from, keptReason string
		err := tx.QueryRowContext(ctx, `SELECT state, stop_reason FROM accounts WHERE env_slot = ? AND network = ?`,
			env, network).Scan(&from, &keptReason)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("there is no such account: %w", ErrInvalid)
		}
		if err != nil {
			return err
		}
		column, event, ok := accountMove(from, state)
		if !ok {
			return fmt.Errorf("an account cannot move from %s to %s: %w", from, state, ErrInvalid)
		}
		detail := map[string]any{"env": env, "network": network}
		if state == "stopped" {
			if !stopReason(reason) {
				return fmt.Errorf("stop reason %q: %w", reason, ErrInvalid)
			}
			keptReason, detail["reason"] = reason, reason
		}
		now := ms(s.clock.Now())
		// column is one of accountMove's names, never a caller's value.
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET state = ?, stop_reason = ?, `+column+` = ?, updated_at = ?
			WHERE env_slot = ? AND network = ?`, state, keptReason, now, now, env, network); err != nil {
			return err
		}
		return s.recordEvent(ctx, tx, event, "", detail)
	})
	if err != nil {
		return fmt.Errorf("moving the %s account in environment %d to %s: %w", network, env, state, err)
	}
	return nil
}

// accountMove returns the time column a move from one state to another stamps
// and the event it records, for the moves of architecture-fleet §16.3 only. A
// read_only account stops as a live one does, since it still loads the
// network's pages (R6-4). A stop goes back through read_only, so going live
// again is always the owner's deliberate press.
func accountMove(from, to string) (column, event string, ok bool) {
	switch {
	case to == "read_only" && (from == "signed_out" || from == "stopped"):
		return "signed_in_at", "account.signed_in", true
	case from == "read_only" && to == "live":
		return "live_at", "account.live", true
	case (from == "live" || from == "read_only") && to == "stopped":
		return "stopped_at", "account.stopped", true
	}
	return "", "", false
}

// stopReason reports whether reason is one an account stops for (R6-4).
func stopReason(reason string) bool {
	switch reason {
	case "login", "verification", "warning", "page_changed":
		return true
	}
	return false
}

// fromNullMs is fromMs for a column that may be NULL, which reads as the zero
// time.
func fromNullMs(v sql.Null[int64]) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return fromMs(v.V)
}
