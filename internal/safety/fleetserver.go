package safety

import (
	"context"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// Reasons the fleet refuses a send from the owner's mail server for
// (architecture-fleet §13.4). Like the other fleet reasons, they come only
// from a guard built WithFleet.
const (
	reasonFleetServerPaused = "fleet_server_paused" // a bot saw the server refused or blocklisted; only the owner lifts it
	reasonFleetServerCap    = "fleet_server_cap"    // every agent's own_server mailboxes sent the server's 20 today
)

// serverOf returns the owner's mail server's IPv4 address when mailboxID is
// an own_server mailbox of the pool, else "".
func (g *Guard) serverOf(ctx context.Context, mailboxID int64) (string, error) {
	if g.pool == nil || mailboxID == 0 {
		return "", nil
	}
	m, err := g.pool.Get(ctx, mailboxID)
	if err != nil {
		return "", err
	}
	if m.Way != "own_server" {
		return "", nil
	}
	return g.mailServer(ctx)
}

// mailServer returns the mail_server setting's IPv4 address, "" when unset.
func (g *Guard) mailServer(ctx context.Context) (string, error) {
	var srv settings.MailServer
	if err := g.settings.Get(ctx, "mail_server", &srv); err != nil {
		return "", err
	}
	return srv.IPv4, nil
}

// localDay returns at's date in the working hours' time zone: the day the
// caps count, and the day the fleet counts the server's sends on.
func (g *Guard) localDay(ctx context.Context, at time.Time) (string, error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return "", err
	}
	return at.In(h.loc).Format(time.DateOnly), nil
}

// nameServer adds to r the server, action and local day of s when s goes
// from an own_server mailbox, so the fleet holds it to the server's pause and
// its 20 a day. Any other send names no server, and nor does a preflight test or an
// owner alert: it reaches the owner, not a person, so it is not counted in
// the server's day, and the registry refuses any action but a send's named
// with a server.
func (g *Guard) nameServer(ctx context.Context, r *fleetclient.CheckRequest, s Send) error {
	if ownerOnly(s.Action) {
		return nil
	}
	ip, err := g.serverOf(ctx, s.MailboxID)
	if err != nil || ip == "" {
		return err
	}
	day, err := g.localDay(ctx, g.clock.Now())
	if err != nil {
		return err
	}
	r.ServerIPv4, r.Action, r.Day = ip, s.Action, day
	return nil
}

// serverCapRetry returns when a send the fleet's server_cap or account_cap
// refused may try again: the first working window of the next local day, as for the
// bot's own server_cap.
func (g *Guard) serverCapRetry(ctx context.Context) (time.Time, error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return time.Time{}, err
	}
	return h.nextStart(h.at(g.clock.Now(), 1, 0))
}

// countOnServer adds to c what lets the fleet count, once, the send of
// message messageID from mailbox mailboxID at at: the server and the send's
// local day, when it was an own_server first contact. Every own_server
// message, first contacts included, already took its place at Begin
// (recheckFleet), so the fleet counts this claim only for a send it missed
// there, such as one made before reserving existed.
func (g *Guard) countOnServer(ctx context.Context, c *fleetclient.Claim, mailboxID, messageID int64, action string, at time.Time) error {
	if action != "first_contact" {
		return nil
	}
	ip, err := g.serverOf(ctx, mailboxID)
	if err != nil || ip == "" {
		return err
	}
	day, err := g.localDay(ctx, at)
	if err != nil {
		return err
	}
	c.ServerIPv4, c.Day, c.MessageID = ip, day, messageID
	return nil
}

// reportServer tells the fleet what mailbox action u says about the owner's
// mail server. A pause for a reason that names the server (the sync reads
// no other) holds every bot; the owner's resume of a mailbox whose last
// pause named the server lifts that for every bot. A resume after any other
// pause, or any action while no mail server is set, reports nothing.
func (g *Guard) reportServer(ctx context.Context, u unclaimed) error {
	ip, err := g.mailServer(ctx)
	if err != nil || ip == "" {
		return err
	}
	if u.typ == actionlog.MailboxPaused {
		return g.fleet.PauseServer(ctx, fleetclient.ServerPause{ServerIPv4: ip, Reason: u.reason})
	}
	var named bool
	err = g.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT reason IN ('server_refused', 'blocklisted') FROM actions
		WHERE type = ? AND id < ? AND json_extract(detail_json, '$.mailbox_id') = ?
		ORDER BY id DESC LIMIT 1), 0)`, actionlog.MailboxPaused, u.actionID, u.mailboxID).Scan(&named)
	if err != nil {
		return fmt.Errorf("reading the last pause of mailbox %d: %w", u.mailboxID, err)
	}
	if !named {
		return nil
	}
	return g.fleet.ResumeServer(ctx, fleetclient.ServerPause{ServerIPv4: ip})
}
