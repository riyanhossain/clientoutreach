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

// Fleet is the registry an agent belongs to, as the guard calls it: its
// fleetclient.Client.
type Fleet interface {
	Check(ctx context.Context, r fleetclient.CheckRequest) (fleetclient.CheckResult, error)
	Suppress(ctx context.Context, s fleetclient.Suppression) error
	Claim(ctx context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error)
	PauseServer(ctx context.Context, p fleetclient.ServerPause) error
	ResumeServer(ctx context.Context, p fleetclient.ServerPause) error
}

// WithFleet makes the guard ask the registry f, as one agent among others:
// it asks f before every send, naming the owner's mail server for a send from
// an own_server mailbox; claims the address and business of every email it
// confirms; and shares every email and domain suppression, and every pause
// and resume of the mail server. Built WithSignals too, it does the same for
// handles on browser channels. Every agent's guard is built with it, since
// app.Build refuses an agent without its registry; only unit fixtures build a
// guard without it, which then asks no registry.
func WithFleet(f Fleet) Option {
	return func(g *Guard) { g.fleet = f }
}

// fleetReason asks the fleet whether s, to lead l, may go out, and returns ""
// when it may; it takes no place in the server's day. On a browser channel it
// names the channel and the action and asks about the lead's handle there
// (person). A suppressed answer also puts that address or handle on the local
// list. A held answer refuses until the hold lapses, or with no retry time
// when it never will. A paused mail server, or a stopped or not live browser
// account, refuses until the owner acts; a server's full day or a full
// account cap, until the next local day's working window. No answer at all
// refuses the send for five minutes: a bot never sends without the fleet's
// answer.
func (g *Guard) fleetReason(ctx context.Context, l leadInfo, s Send) (string, time.Time, error) {
	return g.askFleet(ctx, l, s, false)
}

// askFleet asks the fleet as fleetReason does. With reserve, as Begin asks,
// a send that names the mail server also takes its message's place in the
// server's day when the fleet allows it.
func (g *Guard) askFleet(ctx context.Context, l leadInfo, s Send, reserve bool) (string, time.Time, error) {
	if g.fleet == nil {
		return "", time.Time{}, nil
	}
	to, err := g.person(ctx, l, s)
	if err != nil {
		return "", time.Time{}, err
	}
	r := fleetclient.CheckRequest{To: to, Domain: l.domain, Name: l.name, Country: l.country}
	kind := "email"
	if g.browser(s.Channel, s.Action) {
		r.Channel, r.Action, kind = s.Channel, s.Action, "handle"
	}
	if err := g.nameServer(ctx, &r, s); err != nil {
		return "", time.Time{}, err
	}
	if reserve && r.ServerIPv4 != "" {
		r.MessageID, r.Reserve = s.MessageID, true
	}
	res, err := g.fleet.Check(ctx, r)
	switch {
	case err != nil:
		slog.WarnContext(ctx, "the fleet gave no answer; the send waits", "message_id", s.MessageID, "err", err)
		return reasonFleetUnreachable, g.clock.Now().Add(fleetRetry), nil
	case res.Allowed:
		return "", time.Time{}, nil
	case res.Reason == "suppressed":
		_, err := g.addSuppression(ctx, Suppression{Kind: kind, Value: to, Reason: "fleet", LeadID: l.id})
		return reasonFleetSuppressed, time.Time{}, err
	case res.Reason == "server_paused":
		return reasonFleetServerPaused, time.Time{}, nil
	case res.Reason == "server_cap":
		retryAt, err := g.serverCapRetry(ctx)
		return reasonFleetServerCap, retryAt, err
	case res.Reason == "account_stopped":
		return reasonFleetAccountStopped, time.Time{}, nil
	case res.Reason == "account_not_live":
		return reasonFleetAccountNotLive, time.Time{}, nil
	case res.Reason == "account_cap":
		retryAt, err := g.serverCapRetry(ctx)
		return reasonFleetAccountCap, retryAt, err
	}
	// Another bot holds the contact. A refusal this version does not know
	// is treated the same way: it still refuses. The retry at the lapse asks
	// the fleet again in full, so a hold renewed by then refuses again.
	return reasonFleetHeld, res.HeldUntil, nil
}

// recheckFleet asks the fleet again as Begin starts, so a stop that reached
// the fleet after Authorize still blocks the send, and an own_server send
// takes its place in the server's day there, so no two agents both take the
// twentieth. A place taken stays taken when the send then fails or Begin
// refuses it after all, and a retry takes another: a day may end below the
// ceiling and never above it. It runs before Begin's transaction because the
// database has one connection, which a call over the network must not hold.
// A post reaches no person, so it never asks.
func (g *Guard) recheckFleet(ctx context.Context, s Send) error {
	if g.fleet == nil || s.Action == actionPost {
		return nil
	}
	l, err := g.lead(ctx, s.LeadID)
	if err != nil {
		return err
	}
	reason, _, err := g.askFleet(ctx, l, s, true)
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("%w: the fleet's answer is %s", ErrNotNow, reason)
	}
	return nil
}

// claimSend tells the fleet that the confirmed send in row went out at at:
// an email's address and business, naming the server for an own_server
// first contact (countOnServer), or on a browser channel the person's
// handle. It never fails the send: SyncFleet claims every confirmed send
// again, so a claim the fleet missed is made later, and the fleet counts a
// send once.
func (g *Guard) claimSend(ctx context.Context, row ledgerRow, at time.Time) {
	if g.fleet == nil {
		return
	}
	var c fleetclient.Claim
	switch {
	case g.browser(row.channel, row.action):
		var ok bool
		var err error
		if c, ok, err = g.handleClaim(ctx, row.leadID, row.channel, at, false); err != nil || !ok {
			slog.WarnContext(ctx, "claiming the handle failed; the next sync tries again", "message_id", row.messageID, "err", err)
			return
		}
	case row.channel == "email":
		c = fleetClaim(row.to, row.domain, at, false)
		if err := g.countOnServer(ctx, &c, row.mailboxID, row.messageID, row.action, at); err != nil {
			slog.WarnContext(ctx, "reading the send's mail server failed; the next sync claims it", "message_id", row.messageID, "err", err)
			return
		}
	default:
		return
	}
	if _, err := g.fleet.Claim(ctx, c); err != nil {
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

// shareSuppression sends a local email or domain entry, or with signals a
// handle entry, to the fleet's shared list. One the fleet misses stays after
// its cursor, so SyncFleet sends it later.
func (g *Guard) shareSuppression(ctx context.Context, kind, value, reason string) {
	shared := kind == "email" || kind == "domain" || (kind == "handle" && g.signals != nil)
	if g.fleet == nil || !shared {
		return
	}
	if err := g.fleet.Suppress(ctx, fleetclient.Suppression{Kind: kind, Value: value, Reason: reason}); err != nil {
		slog.WarnContext(ctx, "the fleet missed a suppression; the next sync sends it", "kind", kind, "err", err)
	}
}

// SyncFleet sends the fleet what it may have missed, in id order: every
// local email and domain suppression after fleet_suppression_cursor; with
// signals, every handle suppression after fleet_handle_cursor; then, after
// fleet_claim_cursor, a claim for every email that went out and every reply
// received, and with signals for every browser send and reply, and a report
// of every mail server pause and of the owner's resume (reportServer). Each
// cursor moves past an entry once the fleet has answered for it, so the
// first error ends the run and the next run starts there. The first run
// sends the bot's whole history, as when a version 1 bot joins a fleet; the
// handle cursor starts at 0 for every bot, so handle entries made before
// they were shared are sent too. Without a fleet it does nothing.
func (g *Guard) SyncFleet(ctx context.Context) error {
	if g.fleet == nil {
		return nil
	}
	if err := g.syncSuppressions(ctx, "fleet_suppression_cursor", sharedKinds); err != nil {
		return fmt.Errorf("sending suppressions to the fleet: %w", err)
	}
	if g.signals != nil {
		if err := g.syncSuppressions(ctx, "fleet_handle_cursor", handleKind); err != nil {
			return fmt.Errorf("sending handle suppressions to the fleet: %w", err)
		}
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

// The kinds of entry each suppression cursor walks, as SQL conditions.
const (
	sharedKinds = `kind IN ('email', 'domain')` // fleet_suppression_cursor's
	handleKind  = `kind = 'handle'`             // fleet_handle_cursor's
)

// syncSuppressions sends the fleet the entries of kinds after the cursor
// setting cursorKey, moving it past each one the fleet accepts.
func (g *Guard) syncSuppressions(ctx context.Context, cursorKey, kinds string) error {
	var cursor int64
	if err := g.settings.Get(ctx, cursorKey, &cursor); err != nil {
		return err
	}
	entries, err := g.unsentSuppressions(ctx, cursor, kinds)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := g.fleet.Suppress(ctx, fleetclient.Suppression{Kind: e.kind, Value: e.value, Reason: e.reason}); err != nil {
			return err
		}
		if err := g.settings.Set(ctx, cursorKey, e.id); err != nil {
			return err
		}
	}
	return nil
}

// unsentSuppressions returns the entries of kinds after cursor, in id order.
// They are read in full before any is sent, because open rows would hold
// the one connection that advancing the cursor needs.
func (g *Guard) unsentSuppressions(ctx context.Context, cursor int64, kinds string) ([]unsent, error) {
	// kinds is one of the constants above, never input.
	rows, err := g.db.QueryContext(ctx, `SELECT id, kind, value, reason FROM suppressions
		WHERE id > ? AND `+kinds+` ORDER BY id`, cursor)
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

// unclaimed is an action SyncFleet has not yet sent the fleet: a send or a
// reply on channel, with the message it names, or a mailbox's pause or
// resume, with the mailbox and the pause's reason.
type unclaimed struct {
	actionID, leadID, messageID, mailboxID, atMs int64
	typ, reason, channel                         string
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
		if err := g.syncAction(ctx, u); err != nil {
			return err
		}
		if err := g.settings.Set(ctx, "fleet_claim_cursor", u.actionID); err != nil {
			return err
		}
	}
	return nil
}

// syncAction sends the fleet what u tells it: a report about the mail
// server for a mailbox's pause or resume, else the claim for a send or a
// reply. A held answer is an answer too: the fleet knows of the contact.
func (g *Guard) syncAction(ctx context.Context, u unclaimed) error {
	if u.typ == actionlog.MailboxPaused || u.typ == actionlog.MailboxResumed {
		return g.reportServer(ctx, u)
	}
	claim, ok, err := g.claimFor(ctx, u)
	if err != nil || !ok {
		return err
	}
	_, err = g.fleet.Claim(ctx, claim)
	return err
}

// unclaimedActions returns, after cursor and in id order, the email
// send.succeeded and reply.received actions, and with signals those of every
// browser channel, the mailbox.paused actions for a reason that names the
// mail server, and every mailbox.resumed action, read in full as
// unsentSuppressions is. A post's actions have no lead, so none is a claim.
func (g *Guard) unclaimedActions(ctx context.Context, cursor int64) ([]unclaimed, error) {
	rows, err := g.db.QueryContext(ctx, `SELECT id, COALESCE(lead_id, 0), at, type, reason, channel,
			COALESCE(json_extract(detail_json, '$.message_id'), 0), COALESCE(json_extract(detail_json, '$.mailbox_id'), 0)
		FROM actions WHERE id > ? AND (
			(type IN (?, ?) AND lead_id IS NOT NULL AND (channel = 'email' OR ?))
			OR (channel = 'email' AND ((type = ? AND reason IN ('server_refused', 'blocklisted')) OR type = ?)))
		ORDER BY id`, cursor, actionlog.SendSucceeded, actionlog.ReplyReceived, g.signals != nil,
		actionlog.MailboxPaused, actionlog.MailboxResumed)
	if err != nil {
		return nil, fmt.Errorf("listing sends, replies and mailbox pauses after action %d: %w", cursor, err)
	}
	defer rows.Close()
	var entries []unclaimed
	for rows.Next() {
		var u unclaimed
		if err := rows.Scan(&u.actionID, &u.leadID, &u.atMs, &u.typ, &u.reason, &u.channel, &u.messageID,
			&u.mailboxID); err != nil {
			return nil, fmt.Errorf("listing sends, replies and mailbox pauses after action %d: %w", cursor, err)
		}
		entries = append(entries, u)
	}
	return entries, rows.Err()
}

// claimFor returns the claim for u: the address its send went to, counted
// on the mail server when it was an own_server first contact, or, for a
// reply, the address of the lead's latest confirmed email; with the lead's
// website domain. ok is false for a reply from a lead this bot never emailed.
// On a browser channel the claim is the lead's handle there, and ok is false
// when it has none.
func (g *Guard) claimFor(ctx context.Context, u unclaimed) (fleetclient.Claim, bool, error) {
	replied := u.typ == actionlog.ReplyReceived
	if u.channel != "email" {
		return g.handleClaim(ctx, u.leadID, u.channel, store.FromMs(u.atMs), replied)
	}
	var to, domain, action string
	var messageID, mailboxID int64
	err := g.db.QueryRowContext(ctx, `SELECT s.to_addr, l.domain, s.action, s.message_id, COALESCE(s.mailbox_id, 0)
		FROM send_ledger s JOIN messages m ON m.id = s.message_id JOIN leads l ON l.id = m.lead_id
		WHERE m.lead_id = ? AND s.channel = 'email' AND s.confirmed_at IS NOT NULL AND (? OR s.message_id = ?)
		ORDER BY s.confirmed_at DESC, s.id DESC LIMIT 1`, u.leadID, replied, u.messageID).
		Scan(&to, &domain, &action, &messageID, &mailboxID)
	if errors.Is(err, sql.ErrNoRows) {
		return fleetclient.Claim{}, false, nil
	}
	if err != nil {
		return fleetclient.Claim{}, false, fmt.Errorf("finding the address for action %d: %w", u.actionID, err)
	}
	c := fleetClaim(to, domain, store.FromMs(u.atMs), replied)
	if !replied {
		if err := g.countOnServer(ctx, &c, mailboxID, messageID, action, c.At); err != nil {
			return fleetclient.Claim{}, false, fmt.Errorf("finding the mail server for action %d: %w", u.actionID, err)
		}
	}
	return c, true, nil
}
