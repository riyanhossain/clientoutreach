package safety_test

import (
	"testing"
	"time"
)

func TestEffectiveCapAtFollowsTheRampDayByDay(t *testing.T) {
	e := newEnv(t)
	// Day 13 of the default ramp, 5 to 20 over 21 days: 5+15*13/21 = 14 today,
	// 5+15*14/21 = 15 tomorrow.
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -13))
	cases := []struct {
		name string
		at   time.Time
		want int
	}{
		{"today", t0, 14},
		{"tomorrow", t0.Add(24 * time.Hour), 15},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			limit, ramping, err := e.guard.EffectiveCapAt(t.Context(), "email", "first_contact", c.at)
			if err != nil {
				t.Fatalf("EffectiveCapAt: %v", err)
			}
			if limit != c.want || !ramping {
				t.Errorf("EffectiveCapAt = %d, ramping %v; want %d, ramping true", limit, ramping, c.want)
			}
		})
	}
}

func TestEffectiveCapAtTodayMatchesEffectiveCap(t *testing.T) {
	e := newEnv(t)
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -10))
	want, wantRamping := effectiveCap(t, e, "email", "first_contact")

	got, ramping, err := e.guard.EffectiveCapAt(t.Context(), "email", "first_contact", e.clock.Now())
	if err != nil {
		t.Fatalf("EffectiveCapAt: %v", err)
	}
	if got != want || ramping != wantRamping {
		t.Errorf("EffectiveCapAt(now) = %d, %v; EffectiveCap = %d, %v", got, ramping, want, wantRamping)
	}
}
