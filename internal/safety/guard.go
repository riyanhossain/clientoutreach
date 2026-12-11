// Package safety is the one gate every outbound message passes through. It
// keeps the do-not-contact list, the daily caps and pacing, the channel
// states and the send ledger, so that nobody who opted out is contacted, no
// message goes out twice, and no channel sends more than its cap or outside
// the owner's working hours.
package safety

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// Reasons Authorize refuses a send for, in the order it checks them. The
// fleet reasons come only from a guard built WithFleet, no_signal only from
// one built WithSignals, and the mailbox, preflight and server reasons only
// from one built WithPool.
const (
	reasonPaused              = "paused"
	reasonChannelStopped      = "channel_stopped"
	reasonMailboxPaused       = "mailbox_paused"    // its mailbox is paused or removed; only the owner resumes it
	reasonMailboxNotReady     = "mailbox_not_ready" // an own_server mailbox whose domain has not passed its preflight
	reasonCompanyDomain       = "company_domain"    // a mailbox at the company domain (WithCompanyDomain); only the install changes it
	reasonPreflightToLead     = "preflight_to_lead" // a preflight test or owner alert to a lead's address or domain
	reasonSuppressed          = "suppressed"
	reasonSuppressedPossible  = "suppressed_possible"
	reasonNoSignal            = "no_signal"              // a browser action the person's signals don't allow
	reasonFleetSuppressed     = "fleet_suppressed"       // on the fleet's shared do-not-contact list
	reasonFleetHeld           = "fleet_held"             // another bot is in touch with this contact
	reasonFleetUnreachable    = "fleet_unreachable"      // no answer from the fleet; retried five minutes on
	reasonFleetAccountStopped = "fleet_account_stopped"  // the browser account is stopped; only the owner restarts it
	reasonFleetAccountNotLive = "fleet_account_not_live" // the browser account is not live; only the owner makes it so
	reasonFleetAccountCap     = "fleet_account_cap"      // the shared account's cap is full; retried the next day
	reasonCountryUnknown      = "country_unknown"
	reasonCountryMode         = "country_mode"
	reasonCapReached          = "cap_reached"
	reasonServerCap           = "server_cap" // own_server first contacts reached the server-wide ramp today
	reasonOutsideHours        = "outside_hours"
)

// Send is a message about to go out: To is the address or handle on Channel,
// and Action is first_contact, follow_up or reply. On a browser network
// Action is comment, connect or message, and To is its target: the post's
// address for a comment, the person's handle otherwise. With a pool, an email
// names the mailbox it goes from. Action preflight_test is the owner's test
// of a mailbox, and owner_alert the owner's alert email: neither has a lead
// or a message, so LeadID and MessageID are 0.
// Action post hands post target PostTargetID to the social network Channel,
// and To is the network's name: it has no lead, message or mailbox.
type Send struct {
	Channel, Action   string
	LeadID, MessageID int64
	MailboxID         int64 // 0 when the guard has no pool or the channel is not email
	PostTargetID      int64 // 0 unless Action is post
	To                string
}

// Decision is Authorize's answer. A refusal carries its Reason, and a RetryAt
// when time alone lifts it: the start of the next working window.
type Decision struct {
	Allowed bool
	Reason  string
	RetryAt time.Time
}

// Guard decides whether each send may go out and keeps the ledger of sends.
// It has no method to remove a suppression or to skip a check.
type Guard struct {
	db       *sql.DB
	settings *settings.Store
	log      *actionlog.Log
	notify   *notify.Notifier
	clock    clock.Clock
	random   func() float64 // in [0, 1), for NextSlot's gap factor
	fleet    Fleet          // nil when the bot runs alone
	pool     *pool.Service  // nil when email is counted per channel, as in version 1
	signals  *signals.Store // nil when the guard knows no browser channel

	companyDomain string // "" when none is set; see WithCompanyDomain
}

// Option changes how a Guard is built.
type Option func(*Guard)

// WithRand makes NextSlot draw its random gap factor from r, so tests can
// seed it. A *rand.Rand is not safe for concurrent use, so a Guard built with
// one must not run NextSlot from two goroutines at once.
func WithRand(r *rand.Rand) Option {
	return func(g *Guard) { g.random = r.Float64 }
}

// New returns a Guard over db. Without WithRand it draws from math/rand/v2's
// shared source, which is safe for concurrent use.
func New(db *sql.DB, s *settings.Store, l *actionlog.Log, n *notify.Notifier, c clock.Clock, opts ...Option) *Guard {
	g := &Guard{db: db, settings: s, log: l, notify: n, clock: c, random: rand.Float64}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// Authorize decides whether s may go out now. It checks, in order: the global
// pause; the channel's state; with a pool, that the email's mailbox is
// neither paused nor removed, is Ready, and is not at the company domain
// (WithCompanyDomain); the do-not-contact list; with signals, on a browser
// channel, the person's signals (WithSignals); in a fleet, the fleet's
// answer; for email, the lead's country and that country's email mode;
// today's cap; with a pool, the server-wide ramp for own_server first
// contacts; and working hours. A preflight test and an owner alert take
// ownerReason's checks after the mailbox's, and a preflight test skips
// Ready, since it is what makes a mailbox Ready. A post takes only the
// pause, its network's state, its network's post cap and working hours, and
// a malformed one is an error (checkPost). The first check that fails refuses the send
// and records send.blocked with its reason; a possible do-not-contact match
// also raises a needs_review alert. An error means the checks did not
// finish, and the send must not go out.
func (g *Guard) Authorize(ctx context.Context, s Send) (Decision, error) {
	what := subject(s.Action, s.MessageID, s.PostTargetID)
	reason, retryAt, err := g.check(ctx, s)
	if err != nil {
		return Decision{}, fmt.Errorf("authorizing %s: %w", what, err)
	}
	if reason == "" {
		return Decision{Allowed: true}, nil
	}
	_, err = g.log.Record(ctx, actionlog.Entry{
		Type: actionlog.SendBlocked, Channel: s.Channel, LeadID: s.LeadID,
		Result: actionlog.ResultSkipped, Reason: reason, Detail: detail(s.Action, s.MessageID, s.PostTargetID),
	})
	if err != nil {
		return Decision{}, fmt.Errorf("authorizing %s: %w", what, err)
	}
	return Decision{Reason: reason, RetryAt: retryAt}, nil
}

// check runs Authorize's checks in order and returns the first failure's
// reason and retry time, or "" when every check passes.
func (g *Guard) check(ctx context.Context, s Send) (string, time.Time, error) {
	if err := checkPost(s); err != nil {
		return "", time.Time{}, err
	}
	paused, err := g.settings.Paused(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if paused {
		return reasonPaused, time.Time{}, nil
	}
	state, err := g.ChannelState(ctx, s.Channel)
	if err != nil {
		return "", time.Time{}, err
	}
	if state.Status != statusOK {
		return reasonChannelStopped, time.Time{}, nil
	}
	if s.Action == actionPost {
		return g.limitReason(ctx, sender{channel: s.Channel}, s.Action)
	}
	sd, err := g.senderOf(ctx, s)
	if err != nil {
		return "", time.Time{}, err
	}
	reason, err := g.mailboxReason(ctx, sd, s.Action)
	if err != nil || reason != "" {
		return reason, time.Time{}, err
	}
	if ownerOnly(s.Action) {
		return g.ownerReason(ctx, sd, s)
	}
	l, err := g.lead(ctx, s.LeadID)
	if err != nil {
		return "", time.Time{}, err
	}
	reason, err = g.contactReason(ctx, l, s)
	if err != nil || reason != "" {
		return reason, time.Time{}, err
	}
	reason, retryAt, err := g.fleetReason(ctx, l, s)
	if err != nil || reason != "" {
		return reason, retryAt, err
	}
	if s.Channel == "email" {
		reason, err = g.countryReason(ctx, l, s.To)
		if err != nil || reason != "" {
			return reason, time.Time{}, err
		}
	}
	return g.limitReason(ctx, sd, s.Action)
}

// leadInfo is what the checks need to know about a lead.
type leadInfo struct {
	id                                 int64
	kind, name, domain, country, stage string
}

func (g *Guard) lead(ctx context.Context, id int64) (leadInfo, error) {
	l := leadInfo{id: id}
	err := g.db.QueryRowContext(ctx, `SELECT kind, name, domain, country, stage FROM leads WHERE id = ?`, id).
		Scan(&l.kind, &l.name, &l.domain, &l.country, &l.stage)
	if err != nil {
		return leadInfo{}, fmt.Errorf("reading lead %d: %w", id, err)
	}
	return l, nil
}

// contactReason checks the do-not-contact list for whom s reaches (person),
// then, on a browser channel, the person's signals.
func (g *Guard) contactReason(ctx context.Context, l leadInfo, s Send) (string, error) {
	to, err := g.person(ctx, l, s)
	if err != nil {
		return "", err
	}
	reason, err := g.suppressionReason(ctx, l, to)
	if err != nil || reason != "" || !g.browser(s.Channel, s.Action) {
		return reason, err
	}
	return g.signalReason(ctx, l, to, s)
}

// suppressionReason checks the do-not-contact list for a send to the address
// to for lead l, and raises a needs_review alert on a possible match.
func (g *Guard) suppressionReason(ctx context.Context, l leadInfo, to string) (string, error) {
	m, err := g.suppressed(ctx, l, to)
	if err != nil {
		return "", err
	}
	switch m {
	case MatchExact:
		return reasonSuppressed, nil
	case MatchPossible:
		err := g.notify.Alert(ctx, notify.KindNeedsReview, "Possible do-not-contact match",
			"A send to this lead was blocked: it may be the same person or business as someone on the "+
				"do-not-contact list. Check the lead before contacting it.", l.id)
		return reasonSuppressedPossible, err
	}
	return "", nil
}

// countryReason applies the email rule of lead l's country to an email to the
// address to, and returns "" when the rule allows it.
func (g *Guard) countryReason(ctx context.Context, l leadInfo, to string) (string, error) {
	c, ok, err := g.settings.Country(ctx, l.country)
	if err != nil {
		return "", err
	}
	if !ok {
		return reasonCountryUnknown, nil
	}
	switch c.EmailMode {
	case "on":
		return "", nil
	case "published_only":
		published, err := g.published(ctx, l.id, to)
		if err != nil || published {
			return "", err
		}
	case "companies_only":
		// The address rule alone cannot tell a company from a sole trader,
		// whom these countries protect like a person.
		if companyAddress(l, to) && endsWithCompanyForm(l.country, l.name) {
			return "", nil
		}
	}
	return reasonCountryMode, nil
}

// published reports whether to is one of the lead's email addresses that the
// lead published itself.
func (g *Guard) published(ctx context.Context, leadID int64, to string) (bool, error) {
	var published bool
	err := g.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM lead_identities
		WHERE lead_id = ? AND kind = 'email' AND normalized = ? AND published = 1)`,
		leadID, leads.NormalizeEmail(to)).Scan(&published)
	if err != nil {
		return false, fmt.Errorf("reading the addresses of lead %d: %w", leadID, err)
	}
	return published, nil
}

// companyAddress reports whether to is a role address, such as info@, at a
// business lead's own domain: the address companies_only countries allow.
func companyAddress(l leadInfo, to string) bool {
	local, domain, _ := strings.Cut(leads.NormalizeEmail(to), "@")
	return l.kind == "business" && domain == l.domain && !leads.IsFreeMail(domain) && roleAddress(local)
}

// roleAddress reports whether local names a role rather than a person.
func roleAddress(local string) bool {
	switch local {
	case "info", "contact", "hello", "office", "sales", "admin", "support", "enquiries", "inquiries", "mail", "team":
		return true
	}
	return false
}
