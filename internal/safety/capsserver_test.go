package safety_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// flatMailboxRamp makes the email ramp start at perDay, so a mailbox whose
// cap_per_day is perDay sends all of it from its first day, and only the
// server-wide ramp holds it back.
func (e env) flatMailboxRamp(t *testing.T, perDay int) {
	t.Helper()
	e.set(t, "email_ramp", struct{ StartPerDay, EndPerDay, Days int }{perDay, perDay, 21})
}

// ownServer adds n own_server mailboxes on send.example.net with capPerDay,
// passes the domain's preflight, and returns their ids.
func (e env) ownServer(t *testing.T, n, capPerDay int) []int64 {
	t.Helper()
	ids := make([]int64, n)
	for i := range n {
		ids[i] = e.addMailbox(t, "own_server", fmt.Sprintf("sales%d@send.example.net", i+1), capPerDay)
	}
	e.passPreflight(t, "send.example.net")
	return ids
}

func TestServerRampBoundsOwnServer(t *testing.T) {
	t.Run("own_server first contacts stop at the server's 20 on its first day", func(t *testing.T) {
		e := newPoolEnv(t)
		e.flatMailboxRamp(t, 30)
		l := e.lead(t, "Example Dental", "example.com", "US")
		own := e.ownServer(t, 2, 30)
		gmail := e.addMailbox(t, "gmail", "owner@example.org", 20)

		for i, want := range []int{20, 0} {
			n, d := capacityFrom(t, e, l, own[i])
			if n != want {
				t.Errorf("own_server mailbox %d sent %d first contacts, want %d", own[i], n, want)
			}
			checkReason(t, d, "server_cap")
			if next := at(17, 9, 0); !d.RetryAt.Equal(next) {
				t.Errorf("RetryAt = %v, want the next local day's window at %v", d.RetryAt, next)
			}
		}
		// Only own_server first contacts share the server's ramp.
		checkReason(t, e.authorize(t, e.mailSend(t, l, gmail, "first_contact")), "")
		checkReason(t, e.authorize(t, e.mailSend(t, l, own[0], "follow_up")), "")
		// The own_server mailboxes' 60 is held to the server's 20; gmail adds its 20.
		if limit, _ := effectiveCap(t, e, "email", "first_contact"); limit != 40 {
			t.Errorf("EffectiveCap = %d, want 40", limit)
		}
	})

	t.Run("the server ramp climbs from the first own_server send", func(t *testing.T) {
		cases := []struct {
			name  string
			first time.Time // zero: no own_server send yet
			want  int
		}{
			{"before the first own_server send", time.Time{}, 20},
			{"day 0", t0.Add(-time.Hour), 20},
			{"day 21, halfway", t0.AddDate(0, 0, -21), 160}, // 20+280*21/42
			{"day 42, the end", t0.AddDate(0, 0, -42), 300},
			{"day 60", t0.AddDate(0, 0, -60), 300},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				e := newPoolEnv(t)
				e.flatMailboxRamp(t, 50)
				own := e.ownServer(t, 7, 50) // 350 a day between them, over the ramp's end
				if !c.first.IsZero() {
					e.setRampStart(t, own[0], c.first)
				}

				if limit, _ := effectiveCap(t, e, "email", "first_contact"); limit != c.want {
					t.Errorf("EffectiveCap = %d, want the server ramp's %d", limit, c.want)
				}
			})
		}
	})
}

func TestBeginRechecksServerRamp(t *testing.T) {
	e := newPoolEnv(t)
	e.flatMailboxRamp(t, 30)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.ownServer(t, 2, 30)
	for range 19 {
		e.begin(t, e.mailSend(t, l, own[0], "first_contact"))
		e.clock.Advance(90 * time.Second)
	}
	// One first contact is left under the server's 20, and two mailboxes
	// authorize it before either begins.
	first, second := e.mailSend(t, l, own[0], "first_contact"), e.mailSend(t, l, own[1], "first_contact")
	checkReason(t, e.authorize(t, first), "")
	checkReason(t, e.authorize(t, second), "")
	e.begin(t, first)

	if _, err := e.guard.Begin(t.Context(), second); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin over the server's ramp = %v, want ErrNotNow", err)
	}
}
