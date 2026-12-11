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
// mail server's ceiling holds it back.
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

func TestTheTwentiethMessageGoesAndTheTwentyFirstWaits(t *testing.T) {
	for _, action := range []string{"first_contact", "follow_up", "reply"} {
		t.Run(action, func(t *testing.T) {
			e := newPoolEnv(t)
			e.flatMailboxRamp(t, 30)
			l := e.lead(t, "Example Dental", "example.com", "US")
			own := e.ownServer(t, 2, 30)
			gmail := e.addMailbox(t, "gmail", "owner@example.org", 20)

			n, d := untilRefused(t, e, func() safety.Send { return e.mailSend(t, l, own[0], action) })

			if n != ceiling {
				t.Errorf("%d messages went, want %d", n, ceiling)
			}
			checkReason(t, d, "server_cap")
			if next := at(17, 9, 0); !d.RetryAt.Equal(next) {
				t.Errorf("RetryAt = %v, want the next local day's window at %v", d.RetryAt, next)
			}
			// The other own_server mailbox has room of its own, and still waits.
			s := e.mailSend(t, l, own[1], action)
			checkReason(t, e.authorize(t, s), "server_cap")
			if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrNotNow) {
				t.Errorf("Begin of a 21st message = %v, want ErrNotNow", err)
			}
			// A mailbox on another provider's servers is not the server's.
			checkReason(t, e.authorize(t, e.mailSend(t, l, gmail, action)), "")
		})
	}
}

// ceiling is the ceiling the tests expect, written out so a change to
// the constant fails them.
const ceiling = 20

func TestTheLimitIsStillTwentyOnDayFortyThree(t *testing.T) {
	e := newPoolEnv(t)
	e.flatMailboxRamp(t, 50)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.ownServer(t, 7, 50) // 350 a day between them
	e.setRampStart(t, own[0], t0.AddDate(0, 0, -43))

	if limit, _ := effectiveCap(t, e, "email", "first_contact"); limit != ceiling {
		t.Errorf("EffectiveCap on day 43 = %d, want %d", limit, ceiling)
	}
	if safety.ServerCeiling != ceiling {
		t.Errorf("safety.ServerCeiling = %d, want %d", safety.ServerCeiling, ceiling)
	}
	n, d := capacityFrom(t, e, l, own[0])
	if n != ceiling {
		t.Errorf("%d first contacts went on day 43, want %d", n, ceiling)
	}
	checkReason(t, d, "server_cap")
}

func TestThreeMailboxesWithRoomOfTheirOwnCannotPassTwenty(t *testing.T) {
	e := newPoolEnv(t)
	e.flatMailboxRamp(t, 30)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.ownServer(t, 3, 30)
	actions := []string{"first_contact", "follow_up", "reply"}

	i := 0
	n, d := untilRefused(t, e, func() safety.Send {
		s := e.mailSend(t, l, own[i%3], actions[i/3%3])
		i++
		return s
	})

	if n != ceiling {
		t.Errorf("three mailboxes sent %d messages between them, want %d", n, ceiling)
	}
	checkReason(t, d, "server_cap")
	for _, action := range actions {
		if limit, _ := effectiveCap(t, e, "email", action); limit != ceiling {
			t.Errorf("EffectiveCap for %s = %d, want %d: the mailboxes are held to the server", action, limit, ceiling)
		}
	}
}

func TestBeginRechecksTheServerCeiling(t *testing.T) {
	e := newPoolEnv(t)
	e.flatMailboxRamp(t, 30)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.ownServer(t, 2, 30)
	for range 19 {
		e.begin(t, e.mailSend(t, l, own[0], "follow_up"))
		e.clock.Advance(90 * time.Second)
	}
	// One message is left under the server's 20, and two mailboxes
	// authorize one each before either begins.
	first, second := e.mailSend(t, l, own[0], "reply"), e.mailSend(t, l, own[1], "first_contact")
	checkReason(t, e.authorize(t, first), "")
	checkReason(t, e.authorize(t, second), "")
	e.begin(t, first)

	if _, err := e.guard.Begin(t.Context(), second); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin of a 21st message = %v, want ErrNotNow", err)
	}
}

func TestPreflightTestAndOwnerAlertAreNotCounted(t *testing.T) {
	e := newPoolEnv(t)
	e.flatMailboxRamp(t, 30)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.ownServer(t, 1, 30)[0]
	ownerSends := func() {
		t.Helper()
		for _, s := range []safety.Send{testSend(own, owner), alertSend(own, owner)} {
			checkReason(t, e.authorize(t, s), "")
			e.confirm(t, e.begin(t, s), "<owner@send.example.net>")
		}
	}

	ownerSends()
	n, d := capacityFrom(t, e, l, own)
	if n != ceiling {
		t.Errorf("%d first contacts went after a test and an alert, want %d", n, ceiling)
	}
	checkReason(t, d, "server_cap")

	// With the server's day full, both still reach the owner.
	e.clock.Advance(time.Hour)
	ownerSends()
}
