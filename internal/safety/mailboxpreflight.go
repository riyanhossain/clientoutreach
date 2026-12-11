package safety

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// actionPreflightTest is the owner's test of a mailbox (architecture-fleet
// §13.3): one plain message to an address the owner types, which makes an
// own_server mailbox Ready once the owner confirms it arrived. It goes the
// one path every message goes, Authorize, Begin, then Confirm or Fail, but
// it reaches no lead, so it has no message and no ledger row: the ledger
// keeps sends to leads from going out twice, and a repeated test is
// harmless.
const actionPreflightTest = "preflight_test"

// testInterval is the shortest time between two tests of one domain, and
// between two owner alerts of the agent.
const testInterval = time.Hour

// ownerReason checks owner-only send s from sd's mailbox (ownerOnly). It
// goes only to an address that is no lead's and at no lead's domain, and not
// on the do-not-contact list; the fleet must allow it; and it is refused
// with cap_reached until its hour is up (nextOwnerSend). The caps, ramps,
// gap, working hours and country rule govern messages to leads, so they do
// not apply.
func (g *Guard) ownerReason(ctx context.Context, sd sender, s Send) (string, time.Time, error) {
	lead, err := g.leadAddress(ctx, s.To)
	if err != nil {
		return "", time.Time{}, err
	}
	if lead {
		return reasonPreflightToLead, time.Time{}, nil
	}
	reason, err := g.suppressionReason(ctx, leadInfo{}, s.To)
	if err != nil || reason != "" {
		return reason, time.Time{}, err
	}
	reason, retryAt, err := g.fleetReason(ctx, leadInfo{}, s)
	if err != nil || reason != "" {
		return reason, retryAt, err
	}
	next, err := nextOwnerSend(ctx, g.db, s.Action, sd.mailbox.Domain)
	if err != nil {
		return "", time.Time{}, err
	}
	if g.clock.Now().Before(next) {
		return reasonCapReached, next, nil
	}
	return "", time.Time{}, nil
}

// leadAddress reports whether to is a lead's email address or at a lead's
// website domain, where a test would reach that lead's business.
func (g *Guard) leadAddress(ctx context.Context, to string) (bool, error) {
	email := leads.NormalizeEmail(to)
	_, domain, _ := strings.Cut(email, "@")
	var found bool
	err := g.db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM lead_identities WHERE kind = 'email' AND normalized = ?)
		OR EXISTS (SELECT 1 FROM leads WHERE domain = ?)`, email, domain).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("checking whether a test address is a lead's: %w", err)
	}
	return found, nil
}

// nextOwnerSend returns when owner-only action may next go from a mailbox on
// domain: an hour after the newest preflight.test_sent for that domain, or
// after the agent's newest alert.emailed from any mailbox, or the zero time
// when there is none. q is the pool or Begin's transaction.
func nextOwnerSend(ctx context.Context, q querier, action, domain string) (time.Time, error) {
	if action == actionOwnerAlert {
		domain = "" // the hour is the agent's
	}
	var last sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MAX(at) FROM actions
		WHERE type = ? AND (? = '' OR json_extract(detail_json, '$.domain') = ?)`,
		ownerType(action), domain, domain).Scan(&last)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the last %s from %s: %w", action, domain, err)
	}
	if !last.Valid {
		return time.Time{}, nil
	}
	return store.FromMs(last.Int64).Add(testInterval), nil
}

// beginOwner is Begin for owner-only send s from sd's mailbox: it asks the
// fleet again before its transaction, as Begin does, then checks the hour
// and records preflight.test_sent or alert.emailed with the mailbox and its
// domain, never the address. It returns that action's id negated, which
// Confirm and Fail take in place of a ledger id, so a caller handles it as
// any other send.
func (g *Guard) beginOwner(ctx context.Context, sd sender, s Send) (int64, error) {
	reason, _, err := g.fleetReason(ctx, leadInfo{}, s)
	if err != nil {
		return 0, err
	}
	if reason != "" {
		return 0, fmt.Errorf("%w: the fleet's answer is %s", ErrNotNow, reason)
	}
	var id int64
	err = store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		next, err := nextOwnerSend(ctx, tx, s.Action, sd.mailbox.Domain)
		if err != nil {
			return err
		}
		if g.clock.Now().Before(next) {
			return fmt.Errorf("%w: the last %s from %s went under %v ago", ErrNotNow, s.Action, sd.mailbox.Domain, testInterval)
		}
		id, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: ownerType(s.Action), Channel: "email",
			Detail: map[string]any{"mailbox_id": sd.mailbox.ID, "domain": sd.mailbox.Domain}})
		return err
	})
	return -id, err
}

// resolveOwner records e, send.succeeded or send.failed, as the outcome of
// the owner-only send whose preflight.test_sent or alert.emailed action is
// actionID, with its action, mailbox and domain. It has no ledger row to
// close, claims nothing with the fleet and starts no ramp.
func (g *Guard) resolveOwner(ctx context.Context, actionID int64, e actionlog.Entry) error {
	var typ, domain string
	var mailboxID int64
	err := g.db.QueryRowContext(ctx, `SELECT type, json_extract(detail_json, '$.mailbox_id'),
			json_extract(detail_json, '$.domain')
		FROM actions WHERE id = ? AND type IN (?, ?)`, actionID, actionlog.PreflightTestSent, actionlog.AlertEmailed).
		Scan(&typ, &mailboxID, &domain)
	if err != nil {
		return fmt.Errorf("reading owner-only send %d: %w", actionID, err)
	}
	e.Channel = "email"
	e.Detail = map[string]any{"action": ownerAction(typ), "mailbox_id": mailboxID, "domain": domain}
	if _, err := g.log.Record(ctx, e); err != nil {
		return fmt.Errorf("recording the outcome of owner-only send %d: %w", actionID, err)
	}
	return nil
}
