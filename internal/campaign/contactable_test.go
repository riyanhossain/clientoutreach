package campaign_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const day = 24 * time.Hour

// address gives lead leadID the email identity value, stored as a row from
// before R9 could be, unattended or not.
func (e env) address(t *testing.T, leadID int64, value string) {
	t.Helper()
	e.exec(t, `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
		VALUES (?, 'email', 'email', ?, ?, 1)`, leadID, value, value)
}

// answer stores DNS's answer for domain, given at at.
func (e env) answer(t *testing.T, domain string, receives bool, at time.Time) {
	t.Helper()
	e.exec(t, `INSERT INTO recipient_domains (domain, receives_mail, checked_at) VALUES (?, ?, ?)`,
		domain, receives, store.Ms(at))
}

func TestContactableGivesTheFirstReasonThatApplies(t *testing.T) {
	cases := map[string]struct {
		addresses  []string
		suppressed string
		want       []string
		reason     string
	}{
		"one address on the list keeps every other from a first email": {
			addresses:  []string{"owner@live.example.com", "info@dead.example.com"},
			suppressed: "info@dead.example.com",
			reason:     "do_not_contact",
		},
		"no email address": {reason: "no_address"},
		"only unattended addresses": {
			addresses: []string{"noreply@live.example.com", "jobs@live.example.com"},
			reason:    "unattended_address",
		},
		"the attended address is at a domain with no mail server": {
			addresses: []string{"noreply@live.example.com", "info@dead.example.com"},
			reason:    "no_mail_server",
		},
		"an attended address is at a domain not checked yet": {
			addresses: []string{"info@dead.example.com", "info@new.example.com"},
			reason:    "not_checked",
		},
		"attended, at a domain that receives mail": {
			addresses: []string{"info@dead.example.com", "noreply@live.example.com", "owner@live.example.com"},
			want:      []string{"owner@live.example.com"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.answer(t, "live.example.com", true, t0)
			e.answer(t, "dead.example.com", false, t0)
			id := e.lead(t, leadSpec{name: "shop", noEmail: true})
			for _, a := range c.addresses {
				e.address(t, id, a)
			}
			if c.suppressed != "" {
				err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: c.suppressed, Reason: "stop"})
				if err != nil {
					t.Fatalf("suppressing: %v", err)
				}
			}

			got, reason, err := e.svc.Contactable(t.Context(), id)
			if err != nil {
				t.Fatalf("Contactable: %v", err)
			}
			if !slices.Equal(got, c.want) || reason != c.reason {
				t.Errorf("Contactable = %v, %q; want %v, %q", got, reason, c.want, c.reason)
			}
		})
	}
}

func TestEnrolSkipsALeadWhoseDomainHasNoMailServer(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	e.dns.none = map[string]bool{"lapsed.example.com": true}
	lapsed := e.lead(t, leadSpec{name: "lapsed"})
	e.lead(t, leadSpec{name: "open"})

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"open"}) {
		t.Errorf("enrolled = %v, want only [open]", got)
	}
	if _, reason, err := e.svc.Contactable(t.Context(), lapsed); err != nil || reason != "no_mail_server" {
		t.Errorf("Contactable(lapsed) reason = %q, %v; want no_mail_server", reason, err)
	}
}

func TestALeadWhoseLookupTimedOutIsEnrolledByALaterRun(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	e.dns.failing = map[string]bool{"slow.example.com": true}
	e.lead(t, leadSpec{name: "slow"})

	e.runEnroll(t)
	if got := e.enrolledNames(t, c.ID); len(got) != 0 {
		t.Fatalf("enrolled after the timeout = %v, want none", got)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM recipient_domains`); n != 0 {
		t.Fatalf("stored answers after the timeout = %d, want 0", n)
	}

	e.dns.failing = nil
	e.clock.Advance(time.Hour)
	e.runEnroll(t)
	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"slow"}) {
		t.Errorf("enrolled by the next run = %v, want [slow]", got)
	}
}

func TestEnrolLooksUpAtMostFiftyDomainsARun(t *testing.T) {
	e := newEnv(t)
	// Two campaigns of 30 leads each: the limit is the run's, not a campaign's.
	for _, country := range []string{"US", "CA"} {
		c := validCampaign("Dentists " + country)
		c.Countries = []string{country}
		e.campaign(t, c)
		for i := range 30 {
			e.lead(t, leadSpec{name: fmt.Sprintf("%s%02d", country, i), country: country})
		}
	}

	e.runEnroll(t)
	if n, enrolled := len(e.dns.asked), e.count(t, `SELECT COUNT(*) FROM enrollments`); n != 50 || enrolled != 50 {
		t.Fatalf("first run: %d lookups and %d enrolled, want 50 and 50", n, enrolled)
	}
	e.clock.Advance(time.Hour)
	e.runEnroll(t)
	if n, enrolled := len(e.dns.asked), e.count(t, `SELECT COUNT(*) FROM enrollments`); n != 60 || enrolled != 60 {
		t.Errorf("after the second run: %d lookups and %d enrolled, want 60 and 60", n, enrolled)
	}
}

func TestADomainsAnswerIsReusedForThirtyDaysOrSeven(t *testing.T) {
	cases := map[string]struct {
		receives bool
		keptFor  time.Duration
	}{
		"a yes for thirty days": {receives: true, keptFor: 30 * day},
		"a no for seven days":   {receives: false, keptFor: 7 * day},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.campaign(t, validCampaign("Dentists"))
			if !c.receives {
				e.dns.none = map[string]bool{"shared.example.com": true}
			}
			// A new lead at the domain each run, since an enrolled lead is no
			// longer a candidate.
			for i, step := range []struct {
				wait    time.Duration
				lookups int
			}{{0, 1}, {c.keptFor - time.Hour, 1}, {2 * time.Hour, 2}} {
				e.clock.Advance(step.wait)
				e.lead(t, leadSpec{name: fmt.Sprintf("lead%d", i), email: fmt.Sprintf("desk%d@shared.example.com", i)})
				e.runEnroll(t)
				if n := len(e.dns.asked); n != step.lookups {
					t.Errorf("%v after the first run: %d lookups, want %d", e.clock.Now().Sub(t0), n, step.lookups)
				}
			}
		})
	}
}

func TestFreeMailDomainsAreNotLookedUp(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	e.lead(t, leadSpec{name: "solo", email: "owner.solo@gmail.com"})

	e.runEnroll(t)

	if len(e.dns.asked) != 0 {
		t.Errorf("looked up %v, want nothing", e.dns.asked)
	}
	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"solo"}) {
		t.Errorf("enrolled = %v, want [solo]", got)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM recipient_domains`); n != 0 {
		t.Errorf("stored answers = %d, want 0", n)
	}
}
