package safety_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestSuppressedEmailBlocksEveryChannel(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.suppress(t, safety.Suppression{Kind: "email", Value: " Info@Example.COM ", Reason: "stop", LeadID: l.ID})

	channels := []string{"email", "linkedin", "x"}
	for _, channel := range channels {
		e.resume(t, channel)
		checkReason(t, e.authorize(t, e.send(t, l, channel, "first_contact", to)), "suppressed")
	}
	if blocked := e.actions(t, actionlog.SendBlocked); len(blocked) != len(channels) {
		t.Errorf("send.blocked actions = %+v, want one per channel", blocked)
	}
}

func TestSuppressedHandleBlocksThatHandle(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.suppress(t, safety.Suppression{Kind: "handle", Value: "@Example_Dental", Reason: "stop"})

	for _, channel := range []string{"linkedin", "x"} {
		e.resume(t, channel)
		checkReason(t, e.authorize(t, e.send(t, l, channel, "message", " @EXAMPLE_dental")), "suppressed")
	}
	if m := e.suppressed(t, l, "another_handle"); m != safety.MatchNone {
		t.Errorf("Suppressed(another_handle) = %q, want none", m)
	}
}

func TestSuppressedDomainBlocksOtherAddressesAtThatDomain(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	other := e.lead(t, "Example Clinic", "example.org", "US")
	e.suppress(t, safety.Suppression{Kind: "domain", Value: "https://www.Example.com/contact", Reason: "stop"})

	sends := []struct {
		lead leads.Lead
		to   string
	}{{l, to}, {l, "Jane.Doe@EXAMPLE.com"}, {other, "sales@example.com"}}
	for _, s := range sends {
		checkReason(t, e.authorize(t, e.send(t, s.lead, "email", "first_contact", s.to)), "suppressed")
	}
}

func TestFreeMailDomainCannotBeSuppressed(t *testing.T) {
	e := newEnv(t)

	err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "domain", Value: "Gmail.com", Reason: "stop"})

	if !errors.Is(err, safety.ErrFreeMailDomain) {
		t.Fatalf("Suppress(gmail.com) = %v, want ErrFreeMailDomain", err)
	}
	if n := e.count(t, "suppressions"); n != 0 {
		t.Errorf("suppressions = %d, want 0", n)
	}
	if added := e.actions(t, actionlog.SuppressionAdded); len(added) != 0 {
		t.Errorf("suppression.added actions = %+v, want none", added)
	}
	// An address at a free-mail domain suppresses only itself.
	e.suppress(t, safety.Suppression{Kind: "email", Value: "sam@gmail.com", Reason: "stop"})
	l := e.upsert(t, leads.NewLead{Kind: "person", Name: "Alex Example", Country: "US",
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "alex@gmail.com", Published: true}}})
	if m := e.suppressed(t, l, "alex@gmail.com"); m != safety.MatchNone {
		t.Errorf("Suppressed(alex@gmail.com) = %q, want none", m)
	}
}

func TestPossibleMatchBlocksAndAlerts(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	other := e.lead(t, "EXAMPLE DENTAL", "example.org", "US")
	e.suppress(t, safety.Suppression{Kind: "lead", LeadID: other.ID, Reason: "stop"})

	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "suppressed_possible")

	alerts := e.alerts(t)
	if len(alerts) != 1 || alerts[0].Kind != notify.KindNeedsReview || alerts[0].LeadID != l.ID {
		t.Errorf("alerts = %+v, want one needs_review alert for lead %d", alerts, l.ID)
	}
	checkBlocked(t, e, l.ID, "suppressed_possible")
}

func TestSuppressedMatches(t *testing.T) {
	doNotContact := func(t *testing.T, e env, l leads.Lead) {
		t.Helper()
		if err := e.leads.SetStage(t.Context(), l.ID, leads.StageDoNotContact, "manual: asked by phone"); err != nil {
			t.Fatalf("SetStage: %v", err)
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, e env, l leads.Lead)
		to    string
		want  safety.Match
	}{
		{"nothing suppressed", func(*testing.T, env, leads.Lead) {}, to, safety.MatchNone},
		{"lead at do_not_contact", doNotContact, to, safety.MatchExact},
		{"lead suppressed", func(t *testing.T, e env, l leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "lead", LeadID: l.ID, Reason: "stop"})
		}, to, safety.MatchExact},
		{"address suppressed", func(t *testing.T, e env, _ leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "email", Value: "INFO@example.com", Reason: "stop"})
		}, to, safety.MatchExact},
		{"domain of the address suppressed", func(t *testing.T, e env, _ leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "domain", Value: "example.net", Reason: "stop"})
		}, "owner@example.net", safety.MatchExact},
		{"own website's domain suppressed, address elsewhere", func(t *testing.T, e env, _ leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "domain", Value: "example.com", Reason: "stop"})
		}, "owner@example.net", safety.MatchPossible},
		{"same name and country at do_not_contact", func(t *testing.T, e env, _ leads.Lead) {
			doNotContact(t, e, e.lead(t, "example dental", "example.org", "US"))
		}, to, safety.MatchPossible},
		{"same name and country suppressed", func(t *testing.T, e env, _ leads.Lead) {
			other := e.lead(t, "EXAMPLE DENTAL", "example.org", "US")
			e.suppress(t, safety.Suppression{Kind: "lead", LeadID: other.ID, Reason: "stop"})
		}, to, safety.MatchPossible},
		{"same name in another country suppressed", func(t *testing.T, e env, _ leads.Lead) {
			other := e.lead(t, "Example Dental", "example.org", "CA")
			e.suppress(t, safety.Suppression{Kind: "lead", LeadID: other.ID, Reason: "stop"})
		}, to, safety.MatchNone},
		{"another name in the same country suppressed", func(t *testing.T, e env, _ leads.Lead) {
			other := e.lead(t, "Example Clinic", "example.org", "US")
			e.suppress(t, safety.Suppression{Kind: "lead", LeadID: other.ID, Reason: "stop"})
		}, to, safety.MatchNone},
		{"another address at the same domain suppressed", func(t *testing.T, e env, _ leads.Lead) {
			e.suppress(t, safety.Suppression{Kind: "email", Value: "sales@example.com", Reason: "stop"})
		}, to, safety.MatchNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			l := e.lead(t, "Example Dental", "example.com", "US")
			c.setup(t, e, l)

			if got := e.suppressed(t, l, c.to); got != c.want {
				t.Errorf("Suppressed(%q) = %q, want %q", c.to, got, c.want)
			}
		})
	}
}

func TestSuppressedNeedsAStoredLead(t *testing.T) {
	e := newEnv(t)

	if m, err := e.guard.Suppressed(t.Context(), 999, to); err == nil {
		t.Errorf("Suppressed(unknown lead) = %q, want an error", m)
	}
}

func TestSuppressNormalisesTheValue(t *testing.T) {
	e := newEnv(t)

	for _, s := range []safety.Suppression{
		{Kind: "email", Value: " Sam@Example.COM "},
		{Kind: "domain", Value: "HTTPS://www.Example.com/contact"},
		{Kind: "handle", Value: " @Sam_Example "},
		{Kind: "lead", LeadID: 42},
	} {
		e.suppress(t, s)
	}

	rows, err := e.db.QueryContext(t.Context(), `SELECT value FROM suppressions ORDER BY id`)
	if err != nil {
		t.Fatalf("reading suppressions: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("reading suppression: %v", err)
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading suppressions: %v", err)
	}
	if want := []string{"sam@example.com", "example.com", "sam_example", "42"}; !slices.Equal(got, want) {
		t.Errorf("stored values = %q, want %q", got, want)
	}
}

func TestSuppressRejectsAnInvalidEntry(t *testing.T) {
	cases := map[string]safety.Suppression{
		"unknown kind":       {Kind: "phone", Value: "555 0100"},
		"malformed address":  {Kind: "email", Value: "not-an-address"},
		"malformed domain":   {Kind: "domain", Value: "localhost"},
		"empty handle":       {Kind: "handle", Value: " @ "},
		"lead without an id": {Kind: "lead"},
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)

			if err := e.guard.Suppress(t.Context(), s); err == nil {
				t.Errorf("Suppress(%+v) = nil, want an error", s)
			}
			if n := e.count(t, "suppressions"); n != 0 {
				t.Errorf("suppressions = %d, want 0", n)
			}
		})
	}
}

func TestSuppressIsIdempotent(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.suppress(t, safety.Suppression{Kind: "email", Value: to, Reason: "stop", LeadID: l.ID})
	e.suppress(t, safety.Suppression{Kind: "email", Value: "INFO@example.com", Reason: "bounce"})

	if n := e.count(t, "suppressions"); n != 1 {
		t.Errorf("suppressions = %d, want 1", n)
	}
	added := e.actions(t, actionlog.SuppressionAdded)
	if len(added) != 1 || added[0].Reason != "stop" || added[0].LeadID != l.ID || added[0].Detail["kind"] != "email" {
		t.Errorf("suppression.added actions = %+v, want one email entry for lead %d with reason stop", added, l.ID)
	}
}

func TestGuardRefusesAnAddressThatNoLongerNormalizes(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")

	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", "jane..doe@example.com")), "suppressed")
	if m := e.suppressed(t, l, "@example_dental"); m != safety.MatchNone {
		t.Errorf("Suppressed(@example_dental) = %q, want none: a handle is not an address", m)
	}
}
