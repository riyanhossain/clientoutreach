package safety

import (
	"context"
	"fmt"
	"time"
)

// EffectiveCapAt returns the cap for channel and action on at's local day,
// from the same formula Authorize enforces, so the fleet can show tomorrow's
// capacity while the email ramp still moves it day by day.
func (g *Guard) EffectiveCapAt(ctx context.Context, channel, action string, at time.Time) (limit int, ramping bool, err error) {
	h, err := loadHours(ctx, g.settings)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s/%s cap: %w", channel, action, err)
	}
	limit, ramping, err = dailyCap(ctx, g.settings, channel, action, h, at)
	if err != nil {
		return 0, false, fmt.Errorf("reading the %s/%s cap: %w", channel, action, err)
	}
	return limit, ramping, nil
}
