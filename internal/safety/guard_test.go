package safety_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestAuthorizeOrderOfChecks(t *testing.T) {
	tuesdayMorning := at(17, 9, 0)
	// Each row breaks its own check and every check after it, so getting the
	// row's reason shows that its check runs before all the later ones.
	checks := []struct {
		reason  string
		retryAt time.Time
		breakIt func(t *testing.T, e env, l leads.Lead)
	}{
		{"paused", time.Time{}, func(t *testing.T, e env, _ leads.Lead) { e.set(t, "paused", true) }},
		{"channel_stopped", time.Time{}, func(t *testing.T, e env, _ leads.Lead) {
			if err := e.guard.StopChannel(t.Context(), "email", "login failed"); err != nil {
				t.Fatalf("StopChannel: %v", err)
			}
		}},
		{"suppressed", time.Time{}, func(t *testing.T, e env, _ leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "email", Value: to, Reason: "stop"})
		}},
		{"suppressed_possible", time.Time{}, func(t *testing.T, e env, _ leads.Lead) {
			other := e.lead(t, "Example Dental", "example.org", "US")
			e.suppress(t, safety.Suppression{Kind: "lead", LeadID: other.ID, Reason: "stop"})
		}},
		{"country_unknown", time.Time{}, func(t *testing.T, e env, _ leads.Lead) {
			if _, err := e.db.ExecContext(t.Context(), `DELETE FROM countries WHERE code = 'US'`); err != nil {
				t.Fatalf("removing US: %v", err)
			}
		}},
		{"country_mode", time.Time{}, func(t *testing.T, e env, _ leads.Lead) {
			if err := e.settings.SetCountryEmailMode(t.Context(), "US", "off", ""); err != nil {
				t.Fatalf("turning US off: %v", err)
			}
		}},
		{"cap_reached", tuesdayMorning, func(t *testing.T, e env, l leads.Lead) {
			e.setCap(t, "email", "follow_up", 1)
			e.begin(t, e.send(t, l, "email", "follow_up", to))
		}},
		{"outside_hours", tuesdayMorning, func(t *testing.T, e env, _ leads.Lead) { e.advanceTo(t, at(16, 18, 0)) }},
	}
	for i, c := range checks {
		t.Run(c.reason, func(t *testing.T) {
			e := newEnv(t)
			l := e.lead(t, "Example Dental", "example.com", "US")
			// Later checks are broken first: US must have its mode set before
			// it is removed.
			for j := len(checks) - 1; j >= i; j-- {
				checks[j].breakIt(t, e, l)
			}

			d := e.authorize(t, e.send(t, l, "email", "follow_up", to))

			checkReason(t, d, c.reason)
			if !d.RetryAt.Equal(c.retryAt) {
				t.Errorf("RetryAt = %v, want %v", d.RetryAt, c.retryAt)
			}
			checkBlocked(t, e, l.ID, c.reason)
		})
	}
}

func TestAuthorizeAllowsASendThatPassesEveryCheck(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, "")
	if !d.RetryAt.IsZero() {
		t.Errorf("RetryAt = %v, want none", d.RetryAt)
	}
	if blocked := e.actions(t, actionlog.SendBlocked); len(blocked) != 0 {
		t.Errorf("send.blocked actions = %+v, want none", blocked)
	}
}

func TestAuthorizeAppliesCountryRulesOnlyToEmail(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "linkedin")
	e.setCap(t, "linkedin", "message", 5)
	l := e.upsert(t, leads.NewLead{Kind: "person", Name: "Sam Example",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "sam-example"}}})

	checkReason(t, e.authorize(t, e.send(t, l, "linkedin", "message", "sam-example")), "")
	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", "sam@example.com")), "country_unknown")
}

func TestOutsideHoursRetriesAtTheNextWindow(t *testing.T) {
	e := newEnvAt(t, at(16, 7, 0))
	l := e.lead(t, "Example Dental", "example.com", "US")

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, "outside_hours")
	if want := at(16, 9, 0); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v, the start of today's window", d.RetryAt, want)
	}
}

func TestCountryModes(t *testing.T) {
	published := func(addr string) leads.Identity {
		return leads.Identity{Channel: "email", Kind: "email", Value: addr, Published: true}
	}
	unpublished := func(addr string) leads.Identity {
		return leads.Identity{Channel: "email", Kind: "email", Value: addr}
	}
	cases := []struct {
		name, kind, site, country string
		identity                  leads.Identity
		to, want                  string
	}{
		{"off", "business", "example.com", "GB", published(to), to, "country_mode"},
		{"on", "business", "example.com", "US", published(to), to, ""},
		{"published_only with a published identity", "business", "example.com", "CA", published(to), to, ""},
		{"published_only with an unpublished identity", "business", "example.com", "CA", unpublished(to), to, "country_mode"},
		{"published_only with an address the lead does not have", "business", "example.com", "CA", published(to),
			"sales@example.com", "country_mode"},
		{"unknown country", "business", "example.com", "JP", published(to), to, "country_unknown"},
		{"no country", "business", "example.com", "", published(to), to, "country_unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			l := e.upsert(t, leads.NewLead{Kind: c.kind, Name: "Example Dental", Website: "https://" + c.site,
				Country: c.country, Identities: []leads.Identity{c.identity}})

			checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", c.to)), c.want)
		})
	}
}

// Every lead here is named with a GB company form, so only the address rule
// can refuse it.
func TestCompaniesOnlyStillRequiresRoleAddressAtOwnDomain(t *testing.T) {
	published := func(addr string) leads.Identity {
		return leads.Identity{Channel: "email", Kind: "email", Value: addr, Published: true}
	}
	cases := []struct {
		name, kind, site string
		identity         leads.Identity
		to, want         string
	}{
		{"info@ at the own domain", "business", "example.com", published(to), to, ""},
		{"a personal address", "business", "example.com", published("jane@example.com"), "jane@example.com",
			"country_mode"},
		{"a role address at another domain", "business", "example.com", published("info@example.org"),
			"info@example.org", "country_mode"},
		{"a free-mail address", "business", "example.com", published("info@gmail.com"), "info@gmail.com",
			"country_mode"},
		{"a site on a free-mail domain", "business", "gmail.com", published("info@gmail.com"), "info@gmail.com",
			"country_mode"},
		{"a person", "person", "example.com", published(to), to, "country_mode"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.companiesOnly(t, "GB")
			l := e.upsert(t, leads.NewLead{Kind: c.kind, Name: "Example Dental Ltd", Website: "https://" + c.site,
				Country: "GB", Identities: []leads.Identity{c.identity}})

			checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", c.to)), c.want)
		})
	}
}

func TestWorkingHoursWithoutAValidWeekdayIsAnError(t *testing.T) {
	e := newEnv(t)
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{9}})
	l := e.lead(t, "Example Dental", "example.com", "US")

	if d, err := e.guard.Authorize(t.Context(), e.send(t, l, "email", "first_contact", to)); err == nil {
		t.Errorf("Authorize = %+v, want an error", d)
	}
	if slot, err := e.guard.NextSlot(t.Context(), "email", "first_contact"); err == nil {
		t.Errorf("NextSlot = %v, want an error", slot)
	}
}

func TestGuardReturnsErrorsWhenTheStoreFails(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	if err := e.db.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}
	ctx := t.Context()

	calls := []struct {
		name string
		call func() error
	}{
		{"Authorize", func() error { _, err := e.guard.Authorize(ctx, s); return err }},
		{"Begin", func() error { _, err := e.guard.Begin(ctx, s); return err }},
		{"Confirm", func() error { return e.guard.Confirm(ctx, 1, "") }},
		{"Fail", func() error { return e.guard.Fail(ctx, 1, "refused") }},
		{"Unresolved", func() error { _, err := e.guard.Unresolved(ctx); return err }},
		{"Suppress", func() error { return e.guard.Suppress(ctx, safety.Suppression{Kind: "email", Value: to}) }},
		{"Suppressed", func() error { _, err := e.guard.Suppressed(ctx, l.ID, to); return err }},
		{"NextSlot", func() error { _, err := e.guard.NextSlot(ctx, "email", "first_contact"); return err }},
		{"StopChannel", func() error { return e.guard.StopChannel(ctx, "email", "login failed") }},
		{"ResumeChannel", func() error { return e.guard.ResumeChannel(ctx, "email") }},
		{"ChannelState", func() error { _, err := e.guard.ChannelState(ctx, "email"); return err }},
	}
	for _, c := range calls {
		if err := c.call(); err == nil {
			t.Errorf("%s on a closed database: got no error", c.name)
		}
	}
}
