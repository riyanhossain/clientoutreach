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

// testInterval is the shortest time between two tests of one domain.
const testInterval = time.Hour

// testReason checks preflight test s from sd's mailbox. It goes only to an
// address that is no lead's and at no lead's domain, and not on the
// do-not-contact list; the fleet must allow it; and its mailbox's domain has
// one test an hour, refused with cap_reached until the hour is up. The
// caps, ramps, gap, working hours and country rule govern messages to leads,
// so they do not apply.
func (g *Guard) testReason(ctx context.Context, sd sender, s Send) (string, time.Time, error) {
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
	next, err := nextTest(ctx, g.db, sd.mailbox.Domain)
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

// nextTest returns when domain may next be tested: an hour after the newest
// preflight.test_sent for it, or the zero time when there is none. q is the
// pool or Begin's transaction.
func nextTest(ctx context.Context, q querier, domain string) (time.Time, error) {
	var last sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MAX(at) FROM actions
		WHERE type = ? AND json_extract(detail_json, '$.domain') = ?`, actionlog.PreflightTestSent, domain).Scan(&last)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the last test of %s: %w", domain, err)
	}
	if !last.Valid {
		return time.Time{}, nil
	}
	return store.FromMs(last.Int64).Add(testInterval), nil
}

// beginTest is Begin for preflight test s from sd's mailbox: it asks the
// fleet again before its transaction, as Begin does, then checks the
// domain's hour and records preflight.test_sent with the mailbox and its
// domain, never the address. It returns that action's id negated, which
// Confirm and Fail take in place of a ledger id, so a caller handles a test
// as any other send.
func (g *Guard) beginTest(ctx context.Context, sd sender, s Send) (int64, error) {
	reason, _, err := g.fleetReason(ctx, leadInfo{}, s)
	if err != nil {
		return 0, err
	}
	if reason != "" {
		return 0, fmt.Errorf("%w: the fleet's answer is %s", ErrNotNow, reason)
	}
	var id int64
	err = store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		next, err := nextTest(ctx, tx, sd.mailbox.Domain)
		if err != nil {
			return err
		}
		if g.clock.Now().Before(next) {
			return fmt.Errorf("%w: %s was tested under %v ago", ErrNotNow, sd.mailbox.Domain, testInterval)
		}
		id, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.PreflightTestSent, Channel: "email",
			Detail: map[string]any{"mailbox_id": sd.mailbox.ID, "domain": sd.mailbox.Domain}})
		return err
	})
	return -id, err
}

// resolveTest records e, send.succeeded or send.failed, as the outcome of
// the preflight test whose preflight.test_sent action is actionID, with the
// test's mailbox and domain. A test has no ledger row to close, claims
// nothing with the fleet and starts no ramp.
func (g *Guard) resolveTest(ctx context.Context, actionID int64, e actionlog.Entry) error {
	var mailboxID int64
	var domain string
	err := g.db.QueryRowContext(ctx, `SELECT json_extract(detail_json, '$.mailbox_id'),
			json_extract(detail_json, '$.domain')
		FROM actions WHERE id = ? AND type = ?`, actionID, actionlog.PreflightTestSent).Scan(&mailboxID, &domain)
	if err != nil {
		return fmt.Errorf("reading preflight test %d: %w", actionID, err)
	}
	e.Channel = "email"
	e.Detail = map[string]any{"action": actionPreflightTest, "mailbox_id": mailboxID, "domain": domain}
	if _, err := g.log.Record(ctx, e); err != nil {
		return fmt.Errorf("recording the outcome of preflight test %d: %w", actionID, err)
	}
	return nil
}
