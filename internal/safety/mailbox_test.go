package safety_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// untilRefused authorizes and begins next() 90 seconds apart, Begin's
// minimum gap, until Authorize refuses one, and returns how many it allowed
// and the refusal.
func untilRefused(t *testing.T, e env, next func() safety.Send) (int, safety.Decision) {
	t.Helper()
	for n := 0; n <= 60; n++ {
		s := next()
		if d := e.authorize(t, s); !d.Allowed {
			return n, d
		}
		e.begin(t, s)
		e.clock.Advance(90 * time.Second)
	}
	t.Fatal("no send was ever refused")
	return 0, safety.Decision{}
}

// capacityFrom is untilRefused for first contacts from mailbox id.
func capacityFrom(t *testing.T, e env, l leads.Lead, id int64) (int, safety.Decision) {
	t.Helper()
	return untilRefused(t, e, func() safety.Send { return e.mailSend(t, l, id, "first_contact") })
}

func (e env) mailboxCap(t *testing.T, id int64, action string, at time.Time) (limit int, ramping bool) {
	t.Helper()
	limit, ramping, err := e.guard.MailboxCap(t.Context(), id, action, at)
	if err != nil {
		t.Fatalf("MailboxCap(%d, %s): %v", id, action, err)
	}
	return limit, ramping
}

func TestEachMailboxOwnCapAndRamp(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	// warm's 30 is over the caps setting's 20 for email first contacts, which
	// no longer applies to a mailbox.
	warm := e.addMailbox(t, "other", "warm@example.org", 30)
	e.setRampStart(t, warm, t0.AddDate(0, 0, -21))
	fresh := e.addMailbox(t, "gmail", "fresh@example.org", 0)
	midway := e.addMailbox(t, "other", "midway@example.org", 12)
	e.setRampStart(t, midway, t0.AddDate(0, 0, -10))
	cases := []struct {
		name    string
		id      int64
		want    int
		ramping bool
	}{
		{"a warmed-up mailbox sends its cap_per_day", warm, 30, false},
		{"a new mailbox starts at the ramp's 5", fresh, 5, true},
		// Day 10 of a ramp from 5 to its own 12: 5+7*10/21 = 8.
		{"a mailbox on day 10 climbs toward its own cap", midway, 8, true},
	}
	// The cases share one env, so each mailbox's count shows the others'
	// sends do not use up its cap.
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if limit, ramping := e.mailboxCap(t, c.id, "first_contact", e.clock.Now()); limit != c.want || ramping != c.ramping {
				t.Errorf("MailboxCap = %d, ramping %v; want %d, ramping %v", limit, ramping, c.want, c.ramping)
			}
			n, d := capacityFrom(t, e, l, c.id)
			if n != c.want {
				t.Errorf("Authorize allowed %d first contacts, want %d", n, c.want)
			}
			checkReason(t, d, "cap_reached")
		})
	}
}

// adoptOne makes the mailbox version 1 is set up with mailbox 1 of e's
// pool, as pool.Adopt does at start, and returns its id.
func adoptOne(t *testing.T, e env) int64 {
	t.Helper()
	e.set(t, "mailbox", settings.Mailbox{Way: "gmail", Address: "outreach@example.org", Login: "outreach@example.org",
		IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"})
	if err := e.pool.Adopt(t.Context(), config.Secrets{}); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	mailboxes, err := e.pool.List(t.Context())
	if err != nil || len(mailboxes) != 1 {
		t.Fatalf("List = %+v, %v; want the one adopted mailbox", mailboxes, err)
	}
	return mailboxes[0].ID
}

func TestPoolOfOneMatchesVersionOne(t *testing.T) {
	cases := []struct {
		name    string
		started time.Time // zero: ramp_started_at is unset
	}{
		{"before the first live send", time.Time{}},
		{"ramp day 0", t0.Add(-time.Hour)},
		{"ramp day 10", t0.AddDate(0, 0, -10)},
		{"after the ramp", t0.AddDate(0, 0, -30)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v1, one := newEnv(t, seeded()), newPoolEnv(t, seeded())
			if !c.started.IsZero() {
				v1.set(t, "ramp_started_at", c.started)
				one.set(t, "ramp_started_at", c.started)
			}
			id := adoptOne(t, one)
			l1, l := v1.lead(t, "Example Dental", "example.com", "US"), one.lead(t, "Example Dental", "example.com", "US")

			for _, action := range []string{"first_contact", "follow_up", "reply"} {
				for _, at := range []time.Time{t0, t0.Add(24 * time.Hour)} {
					want, wantRamping, err := v1.guard.EffectiveCapAt(t.Context(), "email", action, at)
					if err != nil {
						t.Fatalf("version 1 EffectiveCapAt: %v", err)
					}
					got, ramping, err := one.guard.EffectiveCapAt(t.Context(), "email", action, at)
					if err != nil {
						t.Fatalf("pool EffectiveCapAt: %v", err)
					}
					mailbox, mailboxRamping := one.mailboxCap(t, id, action, at)
					if got != want || ramping != wantRamping || mailbox != want || mailboxRamping != wantRamping {
						t.Errorf("%s on %v: pool EffectiveCapAt %d (%v), MailboxCap %d (%v); version 1 %d (%v)",
							action, at, got, ramping, mailbox, mailboxRamping, want, wantRamping)
					}
				}
			}

			n1, d1 := untilRefused(t, v1, func() safety.Send { return v1.send(t, l1, "email", "first_contact", to) })
			n, d := capacityFrom(t, one, l, id)
			if n != n1 || d != d1 {
				t.Errorf("pool allowed %d first contacts then %+v; version 1 allowed %d then %+v", n, d, n1, d1)
			}

			for range 5 {
				want, err := v1.guard.NextSlot(t.Context(), "email", "follow_up")
				if err != nil {
					t.Fatalf("NextSlot: %v", err)
				}
				got, err := one.guard.NextSlotFor(t.Context(), id, "follow_up")
				if err != nil {
					t.Fatalf("NextSlotFor: %v", err)
				}
				if !got.Equal(want) {
					t.Fatalf("NextSlotFor = %v, version 1's NextSlot = %v", got, want)
				}
				v1.advanceTo(t, want)
				one.advanceTo(t, want)
				v1.begin(t, v1.send(t, l1, "email", "follow_up", to))
				one.begin(t, one.mailSend(t, l, id, "follow_up"))
			}
		})
	}
}

func TestEffectiveCapSumsTheSendableMailboxes(t *testing.T) {
	e := newPoolEnv(t)
	warm := e.addMailbox(t, "gmail", "warm@example.org", 0)
	e.setRampStart(t, warm, t0.AddDate(0, 0, -30))
	e.addMailbox(t, "other", "fresh@example.org", 0)
	paused := e.addMailbox(t, "gmail", "paused@example.org", 0)
	if err := e.pool.Pause(t.Context(), paused, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	e.addMailbox(t, "own_server", "sales@send.example.net", 0) // not Ready: no preflight yet
	cases := []struct {
		action  string
		want    int
		ramping bool
	}{
		{"first_contact", 20 + 5, true}, // warm's full cap and fresh's first ramp day
		{"follow_up", 40 + 40, false},   // the caps setting's follow-up cap, per mailbox
	}
	for _, c := range cases {
		t.Run(c.action, func(t *testing.T) {
			if limit, ramping := effectiveCap(t, e, "email", c.action); limit != c.want || ramping != c.ramping {
				t.Errorf("EffectiveCap = %d, ramping %v; want %d, ramping %v", limit, ramping, c.want, c.ramping)
			}
		})
	}
}

func TestFirstConfirmedSendStartsItsMailboxRamp(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	sender, other := e.addMailbox(t, "gmail", "a@example.org", 0), e.addMailbox(t, "gmail", "b@example.org", 0)

	e.confirm(t, e.begin(t, e.mailSend(t, l, sender, "first_contact")), "<1@example.org>")
	e.clock.Advance(time.Hour)
	e.confirm(t, e.begin(t, e.mailSend(t, l, sender, "follow_up")), "<2@example.org>")

	if got := e.mailbox(t, sender).RampStartedAt; !got.Equal(t0) {
		t.Errorf("sending mailbox's ramp started at %v, want its first confirmed send at %v", got, t0)
	}
	if got := e.mailbox(t, other).RampStartedAt; !got.IsZero() {
		t.Errorf("other mailbox's ramp started at %v, want unset", got)
	}
}

func TestPausedMailboxRefused(t *testing.T) {
	cases := []struct {
		name string
		stop func(ctx context.Context, p *pool.Service, id int64) error
	}{
		{"paused", func(ctx context.Context, p *pool.Service, id int64) error { return p.Pause(ctx, id, "bounces") }},
		{"removed", func(ctx context.Context, p *pool.Service, id int64) error { return p.Remove(ctx, id) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPoolEnv(t)
			l := e.lead(t, "Example Dental", "example.com", "US")
			id := e.addMailbox(t, "gmail", "a@example.org", 0)
			if err := c.stop(t.Context(), e.pool, id); err != nil {
				t.Fatalf("stopping mailbox %d: %v", id, err)
			}

			// A paused mailbox sends nothing, replies included, until the
			// owner resumes it: no retry time lifts it.
			for _, action := range []string{"first_contact", "reply"} {
				d := e.authorize(t, e.mailSend(t, l, id, action))
				checkReason(t, d, "mailbox_paused")
				if !d.RetryAt.IsZero() {
					t.Errorf("%s RetryAt = %v, want none", action, d.RetryAt)
				}
			}
		})
	}
}

func TestBeginRefusesAMailboxPausedSinceAuthorize(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	id := e.addMailbox(t, "gmail", "a@example.org", 0)
	s := e.mailSend(t, l, id, "first_contact")
	checkReason(t, e.authorize(t, s), "")
	if err := e.pool.Pause(t.Context(), id, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin after a pause = %v, want ErrNotNow", err)
	}
	if n := e.count(t, "send_ledger"); n != 0 {
		t.Errorf("ledger rows = %d, want 0", n)
	}
}

func TestWaitsForPreflight(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	own := e.addMailbox(t, "own_server", "sales@send.example.net", 0)
	gmail := e.addMailbox(t, "gmail", "owner@example.org", 0)

	checkReason(t, e.authorize(t, e.mailSend(t, l, own, "first_contact")), "mailbox_not_ready")
	checkReason(t, e.authorize(t, e.mailSend(t, l, gmail, "first_contact")), "") // only own_server waits

	e.passPreflight(t, "send.example.net")
	checkReason(t, e.authorize(t, e.mailSend(t, l, own, "first_contact")), "")
}

func TestEmailWithoutAMailboxIsAnErrorWithAPool(t *testing.T) {
	e := newPoolEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.addMailbox(t, "gmail", "a@example.org", 0)
	s := e.send(t, l, "email", "first_contact", to) // no MailboxID

	if _, err := e.guard.Authorize(t.Context(), s); err == nil {
		t.Error("Authorize of an email from no mailbox succeeded, want an error")
	}
	if _, err := e.guard.Begin(t.Context(), s); err == nil {
		t.Error("Begin of an email from no mailbox succeeded, want an error")
	}
}

func TestOtherChannelsCountPerChannelWithAPool(t *testing.T) {
	e := newPoolEnv(t)
	e.resume(t, "linkedin")
	e.setCap(t, "linkedin", "first_contact", 1)
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.begin(t, e.send(t, l, "linkedin", "first_contact", "@exampledental"))
	e.clock.Advance(2 * time.Minute)

	checkReason(t, e.authorize(t, e.send(t, l, "linkedin", "first_contact", "@exampledental")), "cap_reached")
}

func TestMailboxCapsNeedAPool(t *testing.T) {
	e := newEnv(t)

	if _, _, err := e.guard.MailboxCap(t.Context(), 1, "first_contact", t0); err == nil {
		t.Error("MailboxCap without a pool succeeded, want an error")
	}
	if _, err := e.guard.NextSlotFor(t.Context(), 1, "first_contact"); err == nil {
		t.Error("NextSlotFor without a pool succeeded, want an error")
	}
}
