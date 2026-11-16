package safety

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// emailRamp is the email_ramp setting: the email first-contact cap climbs
// from StartPerDay to EndPerDay over Days days after the first live send.
type emailRamp struct{ StartPerDay, EndPerDay, Days int }

// querier is what the cap reads run on: the pool, or Begin's transaction.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// limitReason checks today's cap for s, then working hours, and returns the
// failed check's reason with the start of the working window to retry at.
func (g *Guard) limitReason(ctx context.Context, s Send) (string, time.Time, error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return "", time.Time{}, err
	}
	now := g.clock.Now()
	used, limit, err := usage(ctx, g.db, g.settings, s.Channel, s.Action, h, now)
	if err != nil {
		return "", time.Time{}, err
	}
	if used >= limit {
		// The count stays full until local midnight, so a window later today
		// would be too early.
		retryAt, err := h.nextStart(h.at(now, 1, 0))
		return reasonCapReached, retryAt, err
	}
	if !h.contains(now) {
		retryAt, err := h.nextStart(now)
		return reasonOutsideHours, retryAt, err
	}
	return "", time.Time{}, nil
}

// recheckLimits repeats the cap check inside Begin's transaction and adds a
// fixed minimum gap since the last send on the channel and action. Authorize
// reads the ledger before any Begin writes, so jobs that authorize together,
// as after the Mac wakes, would otherwise all pass. The pool's one connection
// runs Begin transactions one at a time, so each sees the intents before it.
// The random pacing gap stays with Authorize and NextSlot.
func recheckLimits(ctx context.Context, tx *sql.Tx, st *settings.Store, s Send, now time.Time) error {
	h, err := loadHours(ctx, st)
	if err != nil {
		return err
	}
	used, limit, err := usage(ctx, tx, st, s.Channel, s.Action, h, now)
	if err != nil {
		return err
	}
	if used >= limit {
		return fmt.Errorf("%w: today's %s/%s cap of %d is reached", ErrNotNow, s.Channel, s.Action, limit)
	}
	var recent bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM send_ledger
		WHERE channel = ? AND action = ? AND failed_at IS NULL AND intent_at > ?)`,
		s.Channel, s.Action, store.Ms(now.Add(-minGap))).Scan(&recent)
	if err != nil {
		return fmt.Errorf("checking recent %s/%s sends: %w", s.Channel, s.Action, err)
	}
	if recent {
		return fmt.Errorf("%w: another %s/%s send began under %v ago", ErrNotNow, s.Channel, s.Action, minGap)
	}
	return nil
}

// usage returns how many sends for channel and action count against the cap
// of now's local day, and that cap, reading from q and st. A failed send does
// not count; one whose outcome is unknown does, because it may have gone out.
func usage(ctx context.Context, q querier, st *settings.Store, channel, action string, h hours, now time.Time) (
	used, limit int, err error) {
	limit, _, err = dailyCap(ctx, st, channel, action, h, now)
	if err != nil {
		return 0, 0, err
	}
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger
		WHERE channel = ? AND action = ? AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL`,
		channel, action, store.Ms(h.at(now, 0, 0)), store.Ms(h.at(now, 1, 0))).Scan(&used)
	if err != nil {
		return 0, 0, fmt.Errorf("counting today's %s/%s sends: %w", channel, action, err)
	}
	return used, limit, nil
}

// EffectiveCap returns today's cap for channel and action exactly as
// Authorize and Begin enforce it, the email ramp included, so the screens
// show the cap that applies rather than the configured one. ramping is true
// only for email first contacts while the ramp is still in progress.
func (g *Guard) EffectiveCap(ctx context.Context, channel, action string) (limit int, ramping bool, err error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return 0, false, fmt.Errorf("reading today's %s/%s cap: %w", channel, action, err)
	}
	limit, ramping, err = dailyCap(ctx, g.settings, channel, action, h, g.clock.Now())
	if err != nil {
		return 0, false, fmt.Errorf("reading today's %s/%s cap: %w", channel, action, err)
	}
	return limit, ramping, nil
}

// dailyCap returns the cap for channel and action on now's local day, and
// whether the email ramp is still in progress. It is the caps setting, except
// that email first contacts take the lower of it and the ramp's value, so a
// cap the owner sets always binds and the ramp only ever lowers it. It is the
// only cap formula: Authorize, Begin and EffectiveCap all read the cap here.
func dailyCap(ctx context.Context, st *settings.Store, channel, action string, h hours, now time.Time) (
	limit int, ramping bool, err error) {
	limit, err = st.CapFor(ctx, channel, action)
	if err != nil || channel != "email" || action != "first_contact" {
		return limit, false, err
	}
	ramp, ramping, err := rampValue(ctx, st, h, now)
	if err != nil {
		return 0, false, err
	}
	return min(limit, ramp), ramping, nil
}

// rampValue returns the email ramp's first-contact cap for now's local day,
// and whether the ramp is still in progress: the start value until the first
// confirmed email, then a straight line to the end value over the ramp's
// days, then the end value.
func rampValue(ctx context.Context, st *settings.Store, h hours, now time.Time) (int, bool, error) {
	var r emailRamp
	if err := st.Get(ctx, "email_ramp", &r); err != nil {
		return 0, false, err
	}
	var started time.Time
	if err := st.Get(ctx, "ramp_started_at", &started); err != nil {
		return 0, false, err
	}
	if started.IsZero() {
		return r.StartPerDay, true, nil
	}
	day := h.daysBetween(started, now)
	if day >= r.Days {
		return r.EndPerDay, false, nil
	}
	return r.StartPerDay + (r.EndPerDay-r.StartPerDay)*day/r.Days, true, nil
}
