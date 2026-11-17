package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// fleetRetry is how long a send waits after the fleet gave no answer.
const fleetRetry = 5 * time.Minute

// Fleet is the fleet service a bot belongs to, as the guard calls it: a
// *fleetclient.Client.
type Fleet interface {
	Check(ctx context.Context, r fleetclient.CheckRequest) (fleetclient.CheckResult, error)
	Suppress(ctx context.Context, s fleetclient.Suppression) error
	Claim(ctx context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error)
}

// WithFleet makes the guard work as one bot of a fleet: it asks f before
// every send, claims the address and business of every email it confirms,
// and shares every email and domain suppression. Without it the guard works
// alone, as in version 1.
func WithFleet(f Fleet) Option {
	return func(g *Guard) { g.fleet = f }
}

// fleetReason asks the fleet whether s, to lead l, may go out, and returns ""
// when it may. A suppressed answer also puts s.To on the local list. A held
// answer refuses until the hold lapses, or with no retry time when it never
// will. No answer at all refuses the send for five minutes: a bot never sends
// without the fleet's answer.
func (g *Guard) fleetReason(ctx context.Context, l leadInfo, s Send) (string, time.Time, error) {
	if g.fleet == nil {
		return "", time.Time{}, nil
	}
	res, err := g.fleet.Check(ctx, fleetclient.CheckRequest{To: s.To, Domain: l.domain, Name: l.name, Country: l.country})
	switch {
	case err != nil:
		slog.WarnContext(ctx, "the fleet gave no answer; the send waits", "message_id", s.MessageID, "err", err)
		return reasonFleetUnreachable, g.clock.Now().Add(fleetRetry), nil
	case res.Allowed:
		return "", time.Time{}, nil
	case res.Reason == "suppressed":
		_, err := g.addSuppression(ctx, Suppression{Kind: "email", Value: s.To, Reason: "fleet", LeadID: l.id})
		return reasonFleetSuppressed, time.Time{}, err
	}
	// Another bot holds the contact. A refusal this version does not know
	// is treated the same way: it still refuses. The retry at the lapse asks
	// the fleet again in full, so a hold renewed by then refuses again.
	return reasonFleetHeld, res.HeldUntil, nil
}

// recheckFleet asks the fleet again as Begin starts, so a stop that reached
// the fleet after Authorize still blocks the send. It runs before Begin's
// transaction because the database has one connection, which a call over
// the network must not hold.
func (g *Guard) recheckFleet(ctx context.Context, s Send) error {
	if g.fleet == nil {
		return nil
	}
	l, err := g.lead(ctx, s.LeadID)
	if err != nil {
		return err
	}
	reason, _, err := g.fleetReason(ctx, l, s)
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("%w: the fleet's answer is %s", ErrNotNow, reason)
	}
	return nil
}

// claimSend tells the fleet that the confirmed send in row went out at at.
// It never fails the send: SyncFleet claims every confirmed send again, so a
// claim the fleet missed is made later.
func (g *Guard) claimSend(ctx context.Context, row ledgerRow, at time.Time) {
	if g.fleet == nil || row.channel != "email" {
		return
	}
	if _, err := g.fleet.Claim(ctx, fleetClaim(row.to, row.domain, at, false)); err != nil {
		slog.WarnContext(ctx, "the fleet missed a claim; the next sync makes it", "message_id", row.messageID, "err", err)
	}
}

// fleetClaim returns the claim for an email to the address to, for a lead
// whose website is at domain. A free-mail domain is left out because
// strangers share it.
func fleetClaim(to, domain string, at time.Time, replied bool) fleetclient.Claim {
	if leads.IsFreeMail(domain) {
		domain = ""
	}
	return fleetclient.Claim{Email: to, Domain: domain, At: at, Replied: replied}
}

// shareSuppression sends a local email or domain entry to the fleet's shared
// list. One the fleet misses stays after fleet_suppression_cursor, so
// SyncFleet sends it later.
func (g *Guard) shareSuppression(ctx context.Context, kind, value, reason string) {
	if g.fleet == nil || (kind != "email" && kind != "domain") {
		return
	}
	if err := g.fleet.Suppress(ctx, fleetclient.Suppression{Kind: kind, Value: value, Reason: reason}); err != nil {
		slog.WarnContext(ctx, "the fleet missed a suppression; the next sync sends it", "kind", kind, "err", err)
	}
}

// SyncFleet sends the fleet what it may have missed, in id order: every
// local email and domain suppression after fleet_suppression_cursor, then a
// claim for every email that went out and every reply received after
// fleet_claim_cursor. Each cursor moves past an entry once the fleet has
// answered for it, so the first error ends the run and the next run starts
// there. The first run sends the bot's whole history, as when a version 1
// bot joins a fleet. Without a fleet it does nothing.
func (g *Guard) SyncFleet(ctx context.Context) error {
	if g.fleet == nil {
		return nil
	}
	if err := g.syncSuppressions(ctx); err != nil {
		return fmt.Errorf("sending suppressions to the fleet: %w", err)
	}
	if err := g.syncClaims(ctx); err != nil {
		return fmt.Errorf("sending claims to the fleet: %w", err)
	}
	return nil
}

// unsent is a local entry SyncFleet has not yet sent.
type unsent struct {
	id                  int64
	kind, value, reason string
}

func (g *Guard) syncSuppressions(ctx context.Context) error {
	var cursor int64
	if err := g.settings.Get(ctx, "fleet_suppression_cursor", &cursor); err != nil {
		return err
	}
	entries, err := g.unsentSuppressions(ctx, cursor)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := g.fleet.Suppress(ctx, fleetclient.Suppression{Kind: e.kind, Value: e.value, Reason: e.reason}); err != nil {
			return err
		}
		if err := g.settings.Set(ctx, "fleet_suppression_cursor", e.id); err != nil {
			return err
		}
	}
	return nil
}

// unsentSuppressions returns the email and domain entries after cursor, in
// id order. They are read in full before any is sent, because open rows
// would hold the one connection that advancing the cursor needs.
func (g *Guard) unsentSuppressions(ctx context.Context, cursor int64) ([]unsent, error) {
	rows, err := g.db.QueryContext(ctx, `SELECT id, kind, value, reason FROM suppressions
		WHERE id > ? AND kind IN ('email', 'domain') ORDER BY id`, cursor)
	if err != nil {
		return nil, fmt.Errorf("listing suppressions after %d: %w", cursor, err)
	}
	defer rows.Close()
	var entries []unsent
	for rows.Next() {
		var e unsent
		if err := rows.Scan(&e.id, &e.kind, &e.value, &e.reason); err != nil {
			return nil, fmt.Errorf("listing suppressions after %d: %w", cursor, err)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// unclaimed is an email send or a reply SyncFleet has not yet claimed, with
// the message its action names.
type unclaimed struct {
	actionID, leadID, messageID, atMs int64
	replied                           bool
}

func (g *Guard) syncClaims(ctx context.Context) error {
	var cursor int64
	if err := g.settings.Get(ctx, "fleet_claim_cursor", &cursor); err != nil {
		return err
	}
	entries, err := g.unclaimedActions(ctx, cursor)
	if err != nil {
		return err
	}
	for _, u := range entries {
		claim, ok, err := g.claimFor(ctx, u)
		if err != nil {
			return err
		}
		// A held answer is an answer too: the fleet knows of the contact.
		if ok {
			if _, err := g.fleet.Claim(ctx, claim); err != nil {
				return err
			}
		}
		if err := g.settings.Set(ctx, "fleet_claim_cursor", u.actionID); err != nil {
			return err
		}
	}
	return nil
}

// unclaimedActions returns the email send.succeeded and reply.received
// actions after cursor, in id order, read in full as unsentSuppressions is.
func (g *Guard) unclaimedActions(ctx context.Context, cursor int64) ([]unclaimed, error) {
	rows, err := g.db.QueryContext(ctx, `SELECT id, lead_id, at, type = ?,
			COALESCE(json_extract(detail_json, '$.message_id'), 0)
		FROM actions WHERE id > ? AND channel = 'email' AND type IN (?, ?) AND lead_id IS NOT NULL
		ORDER BY id`, actionlog.ReplyReceived, cursor, actionlog.SendSucceeded, actionlog.ReplyReceived)
	if err != nil {
		return nil, fmt.Errorf("listing sends and replies after action %d: %w", cursor, err)
	}
	defer rows.Close()
	var entries []unclaimed
	for rows.Next() {
		var u unclaimed
		if err := rows.Scan(&u.actionID, &u.leadID, &u.atMs, &u.replied, &u.messageID); err != nil {
			return nil, fmt.Errorf("listing sends and replies after action %d: %w", cursor, err)
		}
		entries = append(entries, u)
	}
	return entries, rows.Err()
}

// claimFor returns the claim for u: the address its send went to or, for a
// reply, the address of the lead's latest confirmed email, with the lead's
// website domain. ok is false for a reply from a lead this bot never emailed.
func (g *Guard) claimFor(ctx context.Context, u unclaimed) (fleetclient.Claim, bool, error) {
	var to, domain string
	err := g.db.QueryRowContext(ctx, `SELECT s.to_addr, l.domain FROM send_ledger s
		JOIN messages m ON m.id = s.message_id JOIN leads l ON l.id = m.lead_id
		WHERE m.lead_id = ? AND s.channel = 'email' AND s.confirmed_at IS NOT NULL AND (? OR s.message_id = ?)
		ORDER BY s.confirmed_at DESC, s.id DESC LIMIT 1`, u.leadID, u.replied, u.messageID).Scan(&to, &domain)
	if errors.Is(err, sql.ErrNoRows) {
		return fleetclient.Claim{}, false, nil
	}
	if err != nil {
		return fleetclient.Claim{}, false, fmt.Errorf("finding the address for action %d: %w", u.actionID, err)
	}
	return fleetClaim(to, domain, store.FromMs(u.atMs), u.replied), true, nil
}
