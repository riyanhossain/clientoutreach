package safety

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// WithPool makes the guard count email per mailbox of p (architecture-fleet
// §13): each mailbox has its own cap, ramp, usage, 90-second gap and next
// slot; a paused or removed mailbox sends nothing; an own_server mailbox
// waits for its preflight; and own_server first contacts together keep to
// the server-wide ramp. Every email Send must then name its mailbox. Without
// it the guard counts email per channel, as in version 1.
func WithPool(p *pool.Service) Option {
	return func(g *Guard) { g.pool = p }
}

// sender is whose sends a cap, the 90-second gap and the next slot count:
// a whole channel, as in version 1, or one mailbox of the pool.
type sender struct {
	channel string
	mailbox *pool.Mailbox // nil for the whole channel
}

// rows returns the send_ledger condition that picks sd's sends, and its
// argument. The condition is one of these two constants, never input.
func (sd sender) rows() (string, any) {
	if sd.mailbox == nil {
		return "channel = ?", sd.channel
	}
	return "mailbox_id = ?", sd.mailbox.ID
}

func (sd sender) String() string {
	if sd.mailbox == nil {
		return sd.channel
	}
	return fmt.Sprintf("mailbox %d", sd.mailbox.ID)
}

// senderOf returns whose sends s counts with: its mailbox when the guard has
// a pool and s is an email, else its channel. An email that names no mailbox
// of the pool is an error, so none sends past a paused one. A preflight test
// and an owner alert are always emails from a mailbox of the pool.
func (g *Guard) senderOf(ctx context.Context, s Send) (sender, error) {
	perMailbox := g.pool != nil && s.Channel == "email"
	switch {
	case ownerOnly(s.Action) && !perMailbox:
		return sender{}, fmt.Errorf("%s must be an email from a mailbox of the pool", s.Action)
	case !perMailbox:
		return sender{channel: s.Channel}, nil
	}
	return g.mailboxSender(ctx, s.MailboxID)
}

func (g *Guard) mailboxSender(ctx context.Context, id int64) (sender, error) {
	if g.pool == nil {
		return sender{}, fmt.Errorf("mailbox %d: the guard has no pool", id)
	}
	m, err := g.pool.Get(ctx, id)
	if err != nil {
		return sender{}, err
	}
	return sender{channel: "email", mailbox: &m}, nil
}

// mailboxReason refuses a send from sd's mailbox while it is paused or
// removed; except for the preflight test that makes it ready, before it is
// Ready; and when its address is at the company domain. No refusal has a
// retry time: only the owner lifts the first two, and the install the last.
func (g *Guard) mailboxReason(ctx context.Context, sd sender, action string) (string, error) {
	switch {
	case sd.mailbox == nil:
		return "", nil
	case sd.mailbox.Status != "ok":
		return reasonMailboxPaused, nil
	}
	if action != actionPreflightTest {
		ready, _, err := g.pool.Ready(ctx, sd.mailbox.ID)
		if err != nil {
			return "", err
		}
		if !ready {
			return reasonMailboxNotReady, nil
		}
	}
	if g.IsCompanyDomain(sd.mailbox.Address) {
		return reasonCompanyDomain, nil
	}
	return "", nil
}

// MailboxCap returns mailbox id's cap for action on at's local day, and
// whether its ramp is still climbing, from the formula Authorize and Begin
// enforce: first contacts climb from the email_ramp setting's start to the
// mailbox's cap_per_day over the ramp's days from its first confirmed send,
// and follow-ups and replies take the caps setting. The server-wide ramp,
// which all own_server mailboxes share, is not part of it.
func (g *Guard) MailboxCap(ctx context.Context, id int64, action string, at time.Time) (limit int, ramping bool, err error) {
	sd, err := g.mailboxSender(ctx, id)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s cap of mailbox %d: %w", action, id, err)
	}
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s cap of mailbox %d: %w", action, id, err)
	}
	limit, ramping, err = dailyCap(ctx, g.settings, sd, action, h, at)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s cap of mailbox %d: %w", action, id, err)
	}
	return limit, ramping, nil
}

// poolCap is the email cap for action on at's local day with a pool: the
// sum over the sendable mailboxes, with the own_server mailboxes' first
// contacts held to the server-wide ramp, and whether any of those ramps
// still climbs.
func (g *Guard) poolCap(ctx context.Context, action string, h hours, at time.Time) (int, bool, error) {
	mailboxes, err := g.pool.Sendable(ctx)
	if err != nil {
		return 0, false, err
	}
	other, own, ramping := 0, 0, false
	for _, m := range mailboxes {
		limit, r, err := dailyCap(ctx, g.settings, sender{channel: "email", mailbox: &m}, action, h, at)
		if err != nil {
			return 0, false, err
		}
		if m.Way == "own_server" {
			own += limit
		} else {
			other += limit
		}
		ramping = ramping || r
	}
	if action == "first_contact" {
		server, serverRamping, err := serverCap(ctx, g.db, h, at)
		if err != nil {
			return 0, false, err
		}
		if server < own {
			own, ramping = server, ramping || serverRamping
		}
	}
	return other + own, ramping, nil
}

// startMailboxRamp sets mailbox id's ramp_started_at to now unless its ramp
// has started. It runs inside Confirm's transaction, so the start commits
// with the send that made it; the pool offers no write inside a caller's
// transaction.
func startMailboxRamp(ctx context.Context, tx *sql.Tx, id int64, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE mailboxes SET ramp_started_at = ? WHERE id = ? AND ramp_started_at IS NULL`,
		store.Ms(now), id)
	if err != nil {
		return fmt.Errorf("starting the ramp of mailbox %d: %w", id, err)
	}
	return nil
}
