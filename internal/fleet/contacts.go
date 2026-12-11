package fleet

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// holdFor is how long an agent holds a lead after its last message to it. A
// lead that replied is held for good.
const holdFor = 30 * 24 * time.Hour

// Check answers whether the agent r.AgentID may write to r.To, by the rules of
// architecture-fleet §6, first match wins:
//
//  1. r.To, or its domain when that is not a free-mail domain, is on the
//     do-not-contact list: "suppressed".
//  2. r.To or r.Domain is held by another agent whose lead replied or whose
//     last_at is under 30 days ago: "held", with that agent.
//  3. r names its mail server and the server is paused: "server_paused";
//     or the server's day is full: "server_cap" (serverReason,
//     architecture-fleet §13.4).
//  4. Otherwise allowed.
//
// When r.Channel names a browser network, r.To is the person's handle there
// and r.Domain is ignored: rules 1 and 2 apply to the handle, and the account
// rules (accountReason, architecture-fleet §16.5) take the place of rule 3.
//
// A refusal records send.refused; Check writes nothing else, except that an
// allowed check with Reserve takes its message's place in the server's day.
// r.Name is ignored.
func (s *Store) Check(ctx context.Context, r fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	email, domain, handle := leads.NormalizeEmail(r.To), leads.NormalizeDomain(r.Domain), ""
	if browserNetwork(r.Channel) {
		email, domain, handle = "", "", normalizeHandle(r.To)
	}
	if !validAgentID(r.AgentID) || (email == "" && handle == "") {
		return fleetclient.CheckResult{}, fmt.Errorf("checking a send for agent %q: %w", r.AgentID, ErrInvalid)
	}

	var res fleetclient.CheckResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if res, err = s.check(ctx, tx, r, email, domain, handle); err != nil || res.Allowed {
			return err
		}
		return s.recordEvent(ctx, tx, "send.refused", r.AgentID,
			map[string]any{"reason": res.Reason, "holder_agent_id": res.HolderAgentID})
	})
	if err != nil {
		return fleetclient.CheckResult{}, fmt.Errorf("checking a send for agent %s: %w", r.AgentID, err)
	}
	return res, nil
}

// check applies Check's rules to r, with its address, business domain and
// handle normalised; an empty one matches nothing.
func (s *Store) check(ctx context.Context, tx *sql.Tx, r fleetclient.CheckRequest, email, domain, handle string) (fleetclient.CheckResult, error) {
	// Strangers share a free-mail domain, so only the address itself counts.
	_, emailDomain, _ := strings.Cut(email, "@")
	if leads.IsFreeMail(emailDomain) {
		emailDomain = ""
	}
	var suppressed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM suppressions
		WHERE (kind = 'email' AND value = ?) OR (kind = 'domain' AND value = ?) OR (kind = 'handle' AND value = ?))`,
		email, emailDomain, handle).Scan(&suppressed)
	if err != nil {
		return fleetclient.CheckResult{}, err
	}
	if suppressed {
		return fleetclient.CheckResult{Reason: "suppressed"}, nil
	}
	res, held, err := s.hold(ctx, tx, r.AgentID, email, domain, handle)
	if err != nil || held {
		return res, err
	}
	if handle != "" {
		return s.accountReason(ctx, tx, r)
	}
	return s.serverReason(ctx, tx, r)
}

// hold returns the "held" answer when an agent other than agentID holds email,
// domain or handle: its lead replied, or it wrote less than holdFor ago.
// HeldUntil is when the latest of those holds lapses, or zero when a holder's
// lead replied, since that hold never lapses. An empty value matches nothing,
// since the register never stores one.
func (s *Store) hold(ctx context.Context, tx *sql.Tx, agentID, email, domain, handle string) (fleetclient.CheckResult, bool, error) {
	// Over no rows the aggregates are NULL, so an invalid holder means free.
	var holder sql.NullString
	var replied bool
	var lastAt int64
	err := tx.QueryRowContext(ctx, `SELECT MIN(agent_id), COALESCE(MAX(replied), 0), COALESCE(MAX(last_at), 0)
		FROM contacts
		WHERE ((kind = 'email' AND value = ?) OR (kind = 'domain' AND value = ?) OR (kind = 'handle' AND value = ?))
			AND agent_id != ? AND (replied = 1 OR last_at > ?)`,
		email, domain, handle, agentID, ms(s.clock.Now().Add(-holdFor))).Scan(&holder, &replied, &lastAt)
	if err != nil || !holder.Valid {
		return fleetclient.CheckResult{}, false, err
	}
	res := fleetclient.CheckResult{Reason: "held", HolderAgentID: holder.String}
	if !replied {
		res.HeldUntil = fromMs(lastAt).Add(holdFor)
	}
	return res, true, nil
}

// Claim records that the agent c.AgentID wrote to c.Email, and to the business
// at c.Domain unless it is empty or free-mail, at c.At, or heard back when
// c.Replied. When c.Channel names a browser network, it records the person's
// c.Handle there instead, and c.Email and c.Domain are ignored. It is refused
// as "held" when another agent holds any of those values; otherwise the
// caller becomes or stays the holder, last_at moves to c.At unless it is
// already later, and replied, once set, stays set. A claim records
// contact.claimed. A claim that names its mail server first counts the send
// toward the server's day (countServerSend), even when it is then refused,
// since the message has left; a refusal writes nothing else.
func (s *Store) Claim(ctx context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error) {
	email, domain, handle := leads.NormalizeEmail(c.Email), leads.NormalizeDomain(c.Domain), ""
	if browserNetwork(c.Channel) {
		email, domain, handle = "", "", normalizeHandle(c.Handle)
	}
	if !validAgentID(c.AgentID) || c.At.IsZero() || (email == "" && handle == "") {
		return fleetclient.CheckResult{}, fmt.Errorf("claiming for agent %q: %w", c.AgentID, ErrInvalid)
	}
	if leads.IsFreeMail(domain) {
		// Strangers share it: it is never a business one agent can hold.
		domain = ""
	}

	var res fleetclient.CheckResult
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.countServerSend(ctx, tx, c); err != nil {
			return err
		}
		var held bool
		var err error
		if res, held, err = s.hold(ctx, tx, c.AgentID, email, domain, handle); err != nil || held {
			return err
		}
		for _, v := range []struct{ kind, value string }{{"email", email}, {"domain", domain}, {"handle", handle}} {
			if v.value == "" {
				continue
			}
			// first_at is set once, when the register first sees the value.
			if _, err := tx.ExecContext(ctx, `INSERT INTO contacts (kind, value, agent_id, first_at, last_at, replied)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (kind, value) DO UPDATE SET agent_id = excluded.agent_id,
					last_at = MAX(last_at, excluded.last_at), replied = MAX(replied, excluded.replied)`,
				v.kind, v.value, c.AgentID, ms(c.At), ms(c.At), c.Replied); err != nil {
				return err
			}
		}
		res = fleetclient.CheckResult{Allowed: true}
		return s.recordEvent(ctx, tx, "contact.claimed", c.AgentID, map[string]any{"replied": c.Replied})
	})
	if err != nil {
		return fleetclient.CheckResult{}, fmt.Errorf("claiming for agent %s: %w", c.AgentID, err)
	}
	return res, nil
}
