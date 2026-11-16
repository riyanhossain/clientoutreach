package safety_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// capacity begins email first contacts 90 seconds apart, Begin's minimum gap,
// until Authorize refuses one for the cap, and returns how many it allowed.
func capacity(t *testing.T, e env, l leads.Lead) int {
	t.Helper()
	for n := 0; n <= 25; n++ {
		s := e.send(t, l, "email", "first_contact", to)
		if d := e.authorize(t, s); !d.Allowed {
			checkReason(t, d, "cap_reached")
			return n
		}
		e.begin(t, s)
		e.clock.Advance(90 * time.Second)
	}
	t.Fatal("the first-contact cap was never reached")
	return 0
}

func TestRampCap(t *testing.T) {
	cases := []struct {
		name     string
		started  time.Time // zero: ramp_started_at is unset
		min, max int
	}{
		{"unset ramp start", time.Time{}, 5, 5},
		{"day 0", t0.Add(-time.Hour), 5, 5},
		{"day 10", t0.AddDate(0, 0, -10), 6, 19},
		{"day 21", t0.AddDate(0, 0, -21), 20, 20},
		{"day 40", t0.AddDate(0, 0, -40), 20, 20},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if !c.started.IsZero() {
				e.set(t, "ramp_started_at", c.started)
			}
			l := e.lead(t, "Example Dental", "example.com", "US")

			if got := capacity(t, e, l); got < c.min || got > c.max {
				t.Errorf("first-contact cap = %d, want %d to %d", got, c.min, c.max)
			}
		})
	}
}

func effectiveCap(t *testing.T, e env, channel, action string) (limit int, ramping bool) {
	t.Helper()
	limit, ramping, err := e.guard.EffectiveCap(t.Context(), channel, action)
	if err != nil {
		t.Fatalf("EffectiveCap(%s, %s): %v", channel, action, err)
	}
	return limit, ramping
}

func TestEffectiveCapDuringRampMatchesAuthorize(t *testing.T) {
	e := newEnv(t)
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -10)) // day 10 of the default 21-day ramp
	l := e.lead(t, "Example Dental", "example.com", "US")

	got, _ := effectiveCap(t, e, "email", "first_contact")

	if want := capacity(t, e, l); got != want {
		t.Errorf("EffectiveCap = %d, but Authorize allowed %d first contacts before refusing for the cap", got, want)
	}
}

func TestEffectiveCapAfterRampIsConfiguredCap(t *testing.T) {
	e := newEnv(t)
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -21)) // the default ramp lasts 21 days
	configured, err := e.settings.CapFor(t.Context(), "email", "first_contact")
	if err != nil {
		t.Fatalf("CapFor: %v", err)
	}

	if got, _ := effectiveCap(t, e, "email", "first_contact"); got != configured {
		t.Errorf("EffectiveCap = %d after the ramp, want the configured cap %d", got, configured)
	}
}

func TestFirstContactCapIsCappedBySettings(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "email", "first_contact", 10)          // below the ramp's end of 20
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -30)) // the 21-day ramp is over
	l := e.lead(t, "Example Dental", "example.com", "US")

	if got, _ := effectiveCap(t, e, "email", "first_contact"); got != 10 {
		t.Errorf("EffectiveCap = %d, want the configured 10", got)
	}
	if got := capacity(t, e, l); got != 10 {
		t.Errorf("Authorize allowed %d first contacts, want 10 and the 11th refused for the cap", got)
	}
}

func TestFirstContactCapDuringRampBelowSettings(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "email", "first_contact", 40)
	e.set(t, "ramp_started_at", t0.Add(-time.Hour)) // ramp day 0
	l := e.lead(t, "Example Dental", "example.com", "US")

	if got, _ := effectiveCap(t, e, "email", "first_contact"); got != 5 {
		t.Errorf("EffectiveCap = %d, want the ramp's start of 5", got)
	}
	if got := capacity(t, e, l); got != 5 {
		t.Errorf("Authorize allowed %d first contacts, want the ramp's start of 5", got)
	}
}

func TestEffectiveCapRampingFlag(t *testing.T) {
	cases := []struct {
		name    string
		started time.Time // zero: ramp_started_at is unset
		action  string
		want    bool
	}{
		{"before the first live send", time.Time{}, "first_contact", true},
		{"ramp day 0", t0.Add(-time.Hour), "first_contact", true},
		{"ramp day 20, the last", t0.AddDate(0, 0, -20), "first_contact", true},
		{"day 21, the ramp is over", t0.AddDate(0, 0, -21), "first_contact", false},
		{"a follow-up during the ramp", t0.AddDate(0, 0, -7), "follow_up", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if !c.started.IsZero() {
				e.set(t, "ramp_started_at", c.started)
			}

			if _, got := effectiveCap(t, e, "email", c.action); got != c.want {
				t.Errorf("ramping = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCapCountsUnresolvedButNotFailed(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "email", "follow_up", 2)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.begin(t, e.send(t, l, "email", "follow_up", to)) // unresolved: may have gone out
	e.clock.Advance(90 * time.Second)
	e.fail(t, e.begin(t, e.send(t, l, "email", "follow_up", to)), "connection refused")

	next := e.send(t, l, "email", "follow_up", to)
	checkReason(t, e.authorize(t, next), "")
	e.begin(t, next)

	checkReason(t, e.authorize(t, e.send(t, l, "email", "follow_up", to)), "cap_reached")
}

func TestCapReachedRetriesAtTheNextDaysWindow(t *testing.T) {
	e := newEnvAt(t, at(16, 7, 0)) // before Monday's window opens
	e.setCap(t, "email", "follow_up", 1)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.begin(t, e.send(t, l, "email", "follow_up", to))

	d := e.authorize(t, e.send(t, l, "email", "follow_up", to))

	checkReason(t, d, "cap_reached")
	if want := at(17, 9, 0); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v: today's window would still be over the cap", d.RetryAt, want)
	}
}

// newYork returns an env starting at start with working hours 09:00–17:00
// every day in New York, a cap of two follow-ups a day, and a lead.
func newYork(t *testing.T, start time.Time) (env, leads.Lead) {
	t.Helper()
	e := newEnvAt(t, start)
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "America/New_York", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{0, 1, 2, 3, 4, 5, 6}})
	e.setCap(t, "email", "follow_up", 2)
	return e, e.lead(t, "Example Dental", "example.com", "US")
}

func followUp(t *testing.T, e env, l leads.Lead) {
	t.Helper()
	e.begin(t, e.send(t, l, "email", "follow_up", to))
}

func TestLocalDayAcrossDaylightSavingChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("loading America/New_York: %v", err)
	}

	t.Run("the 25-hour day when clocks go back", func(t *testing.T) {
		// Clocks go back from 02:00 to 01:00 on Sunday 1 November 2026.
		e, l := newYork(t, time.Date(2026, 10, 31, 23, 30, 0, 0, ny))
		followUp(t, e, l) // Saturday: not today
		e.advanceTo(t, time.Date(2026, 11, 1, 0, 30, 0, 0, ny))
		followUp(t, e, l) // before the change
		e.advanceTo(t, time.Date(2026, 11, 1, 23, 30, 0, 0, ny))
		followUp(t, e, l) // after 23:00, which is 24 hours after midnight

		e.advanceTo(t, time.Date(2026, 11, 1, 23, 50, 0, 0, ny))
		d := e.authorize(t, e.send(t, l, "email", "follow_up", to))
		checkReason(t, d, "cap_reached")
		if want := time.Date(2026, 11, 2, 9, 0, 0, 0, ny); !d.RetryAt.Equal(want) {
			t.Errorf("RetryAt = %v, want %v", d.RetryAt, want)
		}

		e.advanceTo(t, time.Date(2026, 11, 2, 0, 10, 0, 0, ny))
		checkReason(t, e.authorize(t, e.send(t, l, "email", "follow_up", to)), "outside_hours")
	})

	t.Run("the 23-hour day when clocks go forward", func(t *testing.T) {
		// Clocks go forward from 02:00 to 03:00 on Sunday 8 March 2026.
		e, l := newYork(t, time.Date(2026, 3, 7, 23, 30, 0, 0, ny))
		followUp(t, e, l) // Saturday: not today
		e.advanceTo(t, time.Date(2026, 3, 8, 0, 30, 0, 0, ny))
		followUp(t, e, l) // before the change

		e.advanceTo(t, time.Date(2026, 3, 8, 10, 0, 0, 0, ny))
		checkReason(t, e.authorize(t, e.send(t, l, "email", "follow_up", to)), "")
		followUp(t, e, l)
		d := e.authorize(t, e.send(t, l, "email", "follow_up", to))
		checkReason(t, d, "cap_reached")
		if want := time.Date(2026, 3, 9, 9, 0, 0, 0, ny); !d.RetryAt.Equal(want) {
			t.Errorf("RetryAt = %v, want %v", d.RetryAt, want)
		}
	})

	t.Run("the window after the change opens at 09:00 local time", func(t *testing.T) {
		e, _ := newYork(t, time.Date(2026, 3, 7, 18, 0, 0, 0, ny))

		if got, want := e.nextSlot(t, "email", "follow_up"), time.Date(2026, 3, 8, 9, 0, 0, 0, ny); !got.Equal(want) {
			t.Errorf("NextSlot = %v, want %v", got, want)
		}
	})
}
