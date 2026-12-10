package fleet

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// The server-wide ramp (architecture-fleet §13.3): every agent's own_server
// mailboxes send from the owner's one server address, so their first
// contacts together start at 20 a day and climb in a straight line to 300
// over 42 days from the server's first counted day. These are the safety
// package's constants, which hold each agent to the ramp alone; here they hold
// the fleet to it. Like every guardrail, it is not a setting.
const (
	serverRampStartPerDay = 20
	serverRampEndPerDay   = 300
	serverRampDays        = 42
)

// PauseServer holds every agent's sends from the server at p.ServerIPv4, after
// the agent p.AgentID saw a refusal or a blocklisting that names it, until the
// owner resumes it on any agent (ResumeServer). While a pause holds, another
// report changes nothing. A new pause records server.paused.
func (s *Store) PauseServer(ctx context.Context, p fleetclient.ServerPause) error {
	ip, ok := parseServer(p.ServerIPv4)
	if !validAgentID(p.AgentID) || !ok || p.Reason == "" {
		return fmt.Errorf("pausing the mail server for agent %q: %w", p.AgentID, ErrInvalid)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO server_pauses (server_ipv4, reason, paused_at)
			SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM server_pauses WHERE server_ipv4 = ? AND resumed_at IS NULL)`,
			ip, p.Reason, ms(s.clock.Now()), ip)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return s.recordEvent(ctx, tx, "server.paused", p.AgentID, map[string]any{"reason": p.Reason})
	})
	if err != nil {
		return fmt.Errorf("pausing the mail server for agent %s: %w", p.AgentID, err)
	}
	return nil
}

// ResumeServer lifts the pause on the server at p.ServerIPv4: the owner
// resumed it on the agent p.AgentID, which need not be the agent that
// reported it. With no pause holding, it changes nothing. A resume records
// server.resumed. p.Reason is ignored.
func (s *Store) ResumeServer(ctx context.Context, p fleetclient.ServerPause) error {
	ip, ok := parseServer(p.ServerIPv4)
	if !validAgentID(p.AgentID) || !ok {
		return fmt.Errorf("resuming the mail server for agent %q: %w", p.AgentID, ErrInvalid)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE server_pauses SET resumed_at = ? WHERE server_ipv4 = ? AND resumed_at IS NULL`,
			ms(s.clock.Now()), ip)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return s.recordEvent(ctx, tx, "server.resumed", p.AgentID, nil)
	})
	if err != nil {
		return fmt.Errorf("resuming the mail server for agent %s: %w", p.AgentID, err)
	}
	return nil
}

// serverReason applies Check's last rules to r, which passed the
// do-not-contact list and the contact register. A send that names no server
// is allowed. One whose server is paused is "server_paused", whatever its
// action, replies included. A first contact on a day when the server's
// counted sends have reached the ramp is "server_cap". A server, day or
// action that does not parse is ErrInvalid.
func (s *Store) serverReason(ctx context.Context, tx *sql.Tx, r fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	allowed := fleetclient.CheckResult{Allowed: true}
	if r.ServerIPv4 == "" {
		return allowed, nil
	}
	ip, day, ok := parseServerDay(r.ServerIPv4, r.Day)
	if !ok || !sendAction(r.Action) {
		return fleetclient.CheckResult{}, ErrInvalid
	}
	var paused bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM server_pauses
		WHERE server_ipv4 = ? AND resumed_at IS NULL)`, ip).Scan(&paused); err != nil {
		return fleetclient.CheckResult{}, err
	}
	if paused {
		return fleetclient.CheckResult{Reason: "server_paused"}, nil
	}
	if r.Action != "first_contact" {
		return allowed, nil
	}
	limit, err := serverCap(ctx, tx, ip, day)
	if err != nil {
		return fleetclient.CheckResult{}, err
	}
	var used int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT count FROM server_sends
		WHERE server_ipv4 = ? AND day = ?), 0)`, ip, day.Format(time.DateOnly)).Scan(&used); err != nil {
		return fleetclient.CheckResult{}, err
	}
	if used >= limit {
		return fleetclient.CheckResult{Reason: "server_cap"}, nil
	}
	return allowed, nil
}

// serverCap returns the server-wide ramp's value on day for the server at
// ip. The ramp starts on the first day the fleet counted a send from it; a
// day before that, which an agent in another time zone may name, gets the
// ramp's start.
func serverCap(ctx context.Context, tx *sql.Tx, ip string, day time.Time) (int, error) {
	var first sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT MIN(day) FROM server_sends WHERE server_ipv4 = ?`, ip).Scan(&first); err != nil {
		return 0, err
	}
	if !first.Valid {
		return serverRampStartPerDay, nil
	}
	start, err := time.Parse(time.DateOnly, first.String)
	if err != nil {
		return 0, fmt.Errorf("reading the server's first day: %w", err)
	}
	days := int(day.Sub(start) / (24 * time.Hour))
	switch {
	case days <= 0:
		return serverRampStartPerDay, nil
	case days >= serverRampDays:
		return serverRampEndPerDay, nil
	}
	return serverRampStartPerDay + (serverRampEndPerDay-serverRampStartPerDay)*days/serverRampDays, nil
}

// countServerSend counts c's send toward its server's day when c names a
// server, as the claim for a confirmed own_server first contact does. A
// send the fleet already counted, by its agent and message id, is not
// counted again. A server or day that does not parse, or a missing message
// id, is ErrInvalid.
func (s *Store) countServerSend(ctx context.Context, tx *sql.Tx, c fleetclient.Claim) error {
	if c.ServerIPv4 == "" {
		return nil
	}
	ip, day, ok := parseServerDay(c.ServerIPv4, c.Day)
	if !ok || c.MessageID <= 0 {
		return ErrInvalid
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO server_claims (agent_id, message_id) VALUES (?, ?)
		ON CONFLICT (agent_id, message_id) DO NOTHING`, c.AgentID, c.MessageID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO server_sends (server_ipv4, day, count) VALUES (?, ?, 1)
		ON CONFLICT (server_ipv4, day) DO UPDATE SET count = count + 1`, ip, day.Format(time.DateOnly))
	return err
}

// parseServer returns the IPv4 address v names, in its usual form.
func parseServer(v string) (string, bool) {
	a, err := netip.ParseAddr(v)
	if err != nil || !a.Is4() {
		return "", false
	}
	return a.String(), true
}

// parseServerDay parses a server's IPv4 address and an agent's local day.
func parseServerDay(ipv4, day string) (string, time.Time, bool) {
	ip, ok := parseServer(ipv4)
	d, err := time.Parse(time.DateOnly, day)
	return ip, d, ok && err == nil
}

// sendAction reports whether action is one a check may name with a server.
func sendAction(action string) bool {
	switch action {
	case "first_contact", "follow_up", "reply":
		return true
	}
	return false
}
