package safety_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func seeded() safety.Option { return safety.WithRand(rand.New(rand.NewPCG(1, 2))) }

func TestNextSlotSpreadsAndNeverUnderNinetySeconds(t *testing.T) {
	t.Run("spreads the cap over the day", func(t *testing.T) {
		e := newEnv(t, seeded())
		e.setCap(t, "email", "follow_up", 20)
		l := e.lead(t, "Example Dental", "example.com", "US")
		windowEnd := at(16, 17, 0)

		var sends []time.Time
		for range 20 {
			slot := e.nextSlot(t, "email", "follow_up")
			if !slot.Before(windowEnd) {
				// The last gap ran past today's window: the slot moves to the next one.
				if want := at(17, 9, 0); !slot.Equal(want) {
					t.Fatalf("slot after the window = %v, want %v", slot, want)
				}
				break
			}
			e.advanceTo(t, slot)
			e.begin(t, e.send(t, l, "email", "follow_up", to))
			sends = append(sends, slot)
		}

		if len(sends) < 15 {
			t.Fatalf("%d sends fit in the day, want most of the 20", len(sends))
		}
		if last := sends[len(sends)-1]; last.Before(at(16, 15, 0)) {
			t.Errorf("last send at %v, want the sends spread into the afternoon", last)
		}
		shortest, longest := time.Duration(1<<62), time.Duration(0)
		for i := 1; i < len(sends); i++ {
			gap := sends[i].Sub(sends[i-1])
			shortest, longest = min(shortest, gap), max(longest, gap)
		}
		if shortest < 90*time.Second {
			t.Errorf("shortest gap = %v, want at least 90s", shortest)
		}
		// An even split would make every gap about the same length.
		if longest < shortest*5/4 {
			t.Errorf("gaps run from %v to %v, want irregular gaps", shortest, longest)
		}
	})

	t.Run("never under ninety seconds", func(t *testing.T) {
		e := newEnvAt(t, at(16, 16, 50), seeded())
		e.setCap(t, "email", "follow_up", 40)
		l := e.lead(t, "Example Dental", "example.com", "US")
		e.begin(t, e.send(t, l, "email", "follow_up", to))

		// Ten minutes left for 39 sends would be a gap of about 15 seconds.
		if got, want := e.nextSlot(t, "email", "follow_up"), at(16, 16, 50).Add(90*time.Second); !got.Equal(want) {
			t.Errorf("NextSlot = %v, want %v", got, want)
		}
	})
}

func TestNextSlotOutsideHoursIsNextWindow(t *testing.T) {
	cases := []struct {
		name      string
		now, want time.Time
	}{
		{"before Monday's window", at(16, 7, 0), at(16, 9, 0)},
		{"as Monday's window closes", at(16, 17, 0), at(17, 9, 0)},
		{"Friday evening", at(20, 18, 0), at(23, 9, 0)},
		{"Saturday", at(21, 12, 0), at(23, 9, 0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvAt(t, c.now, seeded())

			if got := e.nextSlot(t, "email", "follow_up"); !got.Equal(c.want) {
				t.Errorf("NextSlot = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNextSlotWithNoCapLeftIsTheNextDaysWindow(t *testing.T) {
	e := newEnvAt(t, at(16, 7, 0), seeded())
	e.setCap(t, "email", "follow_up", 1)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.begin(t, e.send(t, l, "email", "follow_up", to))

	if got, want := e.nextSlot(t, "email", "follow_up"), at(17, 9, 0); !got.Equal(want) {
		t.Errorf("NextSlot = %v, want %v: today's window would still be over the cap", got, want)
	}
}

func TestNextSlotPastTheWindowsEndIsTheNextWindow(t *testing.T) {
	e := newEnvAt(t, at(16, 16, 59), seeded())
	e.setCap(t, "email", "follow_up", 2)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.begin(t, e.send(t, l, "email", "follow_up", to))

	// The 90-second minimum gap ends at 17:00:30, after the window closes.
	if got, want := e.nextSlot(t, "email", "follow_up"), at(17, 9, 0); !got.Equal(want) {
		t.Errorf("NextSlot = %v, want %v", got, want)
	}
}
