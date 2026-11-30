package safety

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ramp is a cap that climbs: StartPerDay until the ramp starts, then a
// straight line to EndPerDay over Days days, then EndPerDay. The email_ramp
// setting is one, and the server-wide ramp another.
type ramp struct{ StartPerDay, EndPerDay, Days int }

// at returns r's value on now's local day for a ramp that started at
// started, the zero time when it has not, and whether it is still climbing.
func (r ramp) at(h hours, started, now time.Time) (int, bool) {
	if started.IsZero() {
		return r.StartPerDay, true
	}
	day := h.daysBetween(started, now)
	if day >= r.Days {
		return r.EndPerDay, false
	}
	return r.StartPerDay + (r.EndPerDay-r.StartPerDay)*day/r.Days, true
}

// querier is what the cap reads run on: the pool, or Begin's transaction.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// limitReason checks today's cap for action from sd, then the server-wide
// ramp, then working hours, and returns the failed check's reason with the
// start of the working window to retry at.
func (g *Guard) limitReason(ctx context.Context, sd sender, action string) (string, time.Time, error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return "", time.Time{}, err
	}
	now := g.clock.Now()
	used, limit, err := usage(ctx, g.db, g.settings, sd, action, h, now)
	if err != nil {
		return "", time.Time{}, err
	}
	// Both counts stay full until local midnight, so a window later today
	// would be too early.
	if used >= limit {
		retryAt, err := h.nextStart(h.at(now, 1, 0))
		return reasonCapReached, retryAt, err
	}
	full, err := serverFull(ctx, g.db, sd, action, h, now)
	if err != nil {
		return "", time.Time{}, err
	}
	if full {
		retryAt, err := h.nextStart(h.at(now, 1, 0))
		return reasonServerCap, retryAt, err
	}
	if !h.contains(now) {
		retryAt, err := h.nextStart(now)
		return reasonOutsideHours, retryAt, err
	}
	return "", time.Time{}, nil
}

// recheckLimits repeats the cap checks inside Begin's transaction and adds a
// fixed minimum gap since sd's last send of action. Authorize reads the
// ledger before any Begin writes, so jobs that authorize together, as after
// the Mac wakes, would otherwise all pass. The pool's one connection runs
// Begin transactions one at a time, so each sees the intents before it. The
// random pacing gap stays with Authorize and NextSlot.
func recheckLimits(ctx context.Context, tx *sql.Tx, st *settings.Store, sd sender, action string, now time.Time) error {
	h, err := loadHours(ctx, st)
	if err != nil {
		return err
	}
	used, limit, err := usage(ctx, tx, st, sd, action, h, now)
	if err != nil {
		return err
	}
	if used >= limit {
		return fmt.Errorf("%w: today's %s/%s cap of %d is reached", ErrNotNow, sd, action, limit)
	}
	full, err := serverFull(ctx, tx, sd, action, h, now)
	if err != nil {
		return err
	}
	if full {
		return fmt.Errorf("%w: today's server-wide ramp for own_server first contacts is reached", ErrNotNow)
	}
	cond, arg := sd.rows()
	var recent bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM send_ledger
		WHERE `+cond+` AND action = ? AND failed_at IS NULL AND intent_at > ?)`,
		arg, action, store.Ms(now.Add(-minGap))).Scan(&recent)
	if err != nil {
		return fmt.Errorf("checking recent %s/%s sends: %w", sd, action, err)
	}
	if recent {
		return fmt.Errorf("%w: another %s/%s send began under %v ago", ErrNotNow, sd, action, minGap)
	}
	return nil
}

// usage returns how many of sd's sends of action count against the cap of
// now's local day, and that cap, reading from q and st. A failed send does
// not count; one whose outcome is unknown does, because it may have gone out.
func usage(ctx context.Context, q querier, st *settings.Store, sd sender, action string, h hours, now time.Time) (
	used, limit int, err error) {
	limit, _, err = dailyCap(ctx, st, sd, action, h, now)
	if err != nil {
		return 0, 0, err
	}
	cond, arg := sd.rows()
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger
		WHERE `+cond+` AND action = ? AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL`,
		arg, action, store.Ms(h.at(now, 0, 0)), store.Ms(h.at(now, 1, 0))).Scan(&used)
	if err != nil {
		return 0, 0, fmt.Errorf("counting today's %s/%s sends: %w", sd, action, err)
	}
	return used, limit, nil
}

// EffectiveCap returns today's cap for channel and action exactly as
// Authorize and Begin enforce it, the email ramp included, so the screens
// show the cap that applies rather than the configured one. ramping is true
// only for email first contacts while a ramp is still in progress. With a
// pool, email's cap is the sum over the sendable mailboxes (EffectiveCapAt).
// For a post, channel is the network and the cap is its post cap.
func (g *Guard) EffectiveCap(ctx context.Context, channel, action string) (limit int, ramping bool, err error) {
	return g.EffectiveCapAt(ctx, channel, action, g.clock.Now())
}

// dailyCap returns sd's cap for action on now's local day, and whether the
// email ramp is still in progress. It is the caps setting, except that email
// first contacts take the lower of their configured cap and the ramp's
// value, so a cap the owner sets always binds and the ramp only ever lowers
// it. For the whole email channel, as in version 1, that cap is the caps
// setting's and the ramp climbs from ramp_started_at to email_ramp's end.
// For a mailbox both are its cap_per_day, which replaces the caps setting's
// first-contact cap, and its ramp runs from its own ramp_started_at. It is
// the only cap formula: Authorize, Begin, NextSlot, MailboxCap and
// EffectiveCap all read the cap here.
func dailyCap(ctx context.Context, st *settings.Store, sd sender, action string, h hours, now time.Time) (
	limit int, ramping bool, err error) {
	if sd.channel != "email" || action != "first_contact" {
		limit, err = st.CapFor(ctx, sd.channel, action)
		return limit, false, err
	}
	var r ramp
	if err := st.Get(ctx, "email_ramp", &r); err != nil {
		return 0, false, err
	}
	var started time.Time
	if sd.mailbox != nil {
		limit, started, r.EndPerDay = sd.mailbox.CapPerDay, sd.mailbox.RampStartedAt, sd.mailbox.CapPerDay
	} else {
		if limit, err = st.CapFor(ctx, sd.channel, action); err != nil {
			return 0, false, err
		}
		if err := st.Get(ctx, "ramp_started_at", &started); err != nil {
			return 0, false, err
		}
	}
	value, ramping := r.at(h, started, now)
	return min(limit, value), ramping, nil
}
