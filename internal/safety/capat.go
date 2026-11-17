package safety

import (
	"context"
	"fmt"
	"time"
)

// EffectiveCapAt returns the cap for channel and action on at's local day,
// from the same formula Authorize enforces, so the fleet can show tomorrow's
// capacity while a ramp still moves it day by day. With a pool, email's cap
// is the sum over the sendable mailboxes, their own_server first contacts
// held to the server-wide ramp, and ramping is true while any of those ramps
// still climbs.
func (g *Guard) EffectiveCapAt(ctx context.Context, channel, action string, at time.Time) (limit int, ramping bool, err error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s/%s cap: %w", channel, action, err)
	}
	if g.pool != nil && channel == "email" {
		limit, ramping, err = g.poolCap(ctx, action, h, at)
	} else {
		limit, ramping, err = dailyCap(ctx, g.settings, sender{channel: channel}, action, h, at)
	}
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s/%s cap: %w", channel, action, err)
	}
	return limit, ramping, nil
}
