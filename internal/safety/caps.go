package safety

import (
	"context"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// emailRamp is the email_ramp setting: the email first-contact cap climbs
// from StartPerDay to EndPerDay over Days days after the first live send.
type emailRamp struct{ StartPerDay, EndPerDay, Days int }

// limitReason checks today's cap for s, then working hours, and returns the
// failed check's reason with the start of the working window to retry at.
func (g *Guard) limitReason(ctx context.Context, s Send) (string, time.Time, error) {
	h, err := g.hours(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	now := g.clock.Now()
	used, limit, err := g.usage(ctx, s.Channel, s.Action, h, now)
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

// usage returns how many sends for channel and action count against the cap
// of now's local day, and that cap. A failed send does not count; one whose
// outcome is unknown does, because it may have gone out.
func (g *Guard) usage(ctx context.Context, channel, action string, h hours, now time.Time) (used, limit int, err error) {
	limit, err = g.dailyCap(ctx, channel, action, h, now)
	if err != nil {
		return 0, 0, err
	}
	err = g.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger
		WHERE channel = ? AND action = ? AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL`,
		channel, action, store.Ms(h.at(now, 0, 0)), store.Ms(h.at(now, 1, 0))).Scan(&used)
	if err != nil {
		return 0, 0, fmt.Errorf("counting today's %s/%s sends: %w", channel, action, err)
	}
	return used, limit, nil
}

// dailyCap returns the cap for channel and action on now's local day: the
// caps setting, except email first contacts, which follow the ramp from the
// day of the first confirmed email.
func (g *Guard) dailyCap(ctx context.Context, channel, action string, h hours, now time.Time) (int, error) {
	if channel != "email" || action != "first_contact" {
		return g.settings.CapFor(ctx, channel, action)
	}
	var r emailRamp
	if err := g.settings.Get(ctx, "email_ramp", &r); err != nil {
		return 0, err
	}
	var started time.Time
	if err := g.settings.Get(ctx, "ramp_started_at", &started); err != nil {
		return 0, err
	}
	if started.IsZero() {
		return r.StartPerDay, nil
	}
	day := h.daysBetween(started, now)
	if day >= r.Days {
		return r.EndPerDay, nil
	}
	return r.StartPerDay + (r.EndPerDay-r.StartPerDay)*day/r.Days, nil
}
