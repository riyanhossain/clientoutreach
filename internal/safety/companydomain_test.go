package safety_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// company is the owner's company domain in these tests: example.org, which
// outreach never sends from.
const company = "example.org"

// newCompanyEnv returns a pool env whose guard knows the company domain, with
// the lead Example Dental at example.com.
func newCompanyEnv(t *testing.T) (env, leads.Lead) {
	t.Helper()
	e := newPoolEnv(t, safety.WithCompanyDomain(company))
	return e, e.lead(t, "Example Dental", "example.com", "US")
}

// sendOf is a send of action from mailbox id: an owner-only one to the
// owner's own address, any other to lead l's published address.
func (e env) sendOf(t *testing.T, l leads.Lead, id int64, action string) safety.Send {
	t.Helper()
	if action == "preflight_test" || action == "owner_alert" {
		return safety.Send{Channel: "email", Action: action, MailboxID: id, To: owner}
	}
	return e.mailSend(t, l, id, action)
}

func TestGuardRefusesEverySendFromTheCompanyDomain(t *testing.T) {
	for _, address := range []string{"sales@example.org", "sales@mail.example.org"} {
		for _, action := range []string{"first_contact", "follow_up", "reply", "preflight_test", "owner_alert"} {
			t.Run(address+" "+action, func(t *testing.T) {
				e, l := newCompanyEnv(t)
				id := e.addMailbox(t, "gmail", address, 0) // a gmail mailbox is Ready: only the domain refuses

				d := e.authorize(t, e.sendOf(t, l, id, action))

				checkReason(t, d, "company_domain")
				if !d.RetryAt.IsZero() {
					t.Errorf("RetryAt = %v, want none: time never lifts it", d.RetryAt)
				}
			})
		}
	}
}

// The check comes right after mailbox_not_ready: a paused or unready company
// mailbox gives the mailbox's reason first.
func TestCompanyDomainIsCheckedAfterTheMailboxState(t *testing.T) {
	e, l := newCompanyEnv(t)
	unready := e.addMailbox(t, "own_server", "sales@example.org", 0)
	paused := e.addMailbox(t, "gmail", "info@example.org", 0)
	if err := e.pool.Pause(t.Context(), paused, "login_rejected"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	checkReason(t, e.authorize(t, e.mailSend(t, l, unready, "first_contact")), "mailbox_not_ready")
	checkReason(t, e.authorize(t, e.mailSend(t, l, paused, "first_contact")), "mailbox_paused")
	// A preflight test skips readiness, so the domain refuses it.
	checkReason(t, e.authorize(t, e.sendOf(t, l, unready, "preflight_test")), "company_domain")
}

func TestGuardAllowsTheOutreachDomainWithACompanyDomainSet(t *testing.T) {
	// notexample.org only ends with the company's letters; it is another domain.
	for _, address := range []string{"sales@send.example.net", "sales@notexample.org"} {
		t.Run(address, func(t *testing.T) {
			e, l := newCompanyEnv(t)
			id := e.addMailbox(t, "gmail", address, 0)

			checkReason(t, e.authorize(t, e.mailSend(t, l, id, "first_contact")), "")
			checkReason(t, e.authorize(t, e.sendOf(t, l, id, "owner_alert")), "")
		})
	}
}

func TestGuardWithNoCompanyDomainRefusesNothingNew(t *testing.T) {
	for name, opts := range map[string][]safety.Option{"no option": nil, "empty": {safety.WithCompanyDomain("")}} {
		t.Run(name, func(t *testing.T) {
			e := newPoolEnv(t, opts...)
			l := e.lead(t, "Example Dental", "example.com", "US")
			id := e.addMailbox(t, "gmail", "sales@example.org", 0)

			checkReason(t, e.authorize(t, e.mailSend(t, l, id, "first_contact")), "")
			if e.guard.IsCompanyDomain("sales@example.org") {
				t.Error("IsCompanyDomain = true with no company domain, want false")
			}
		})
	}
}

// Only a mailbox's address is checked: the server it sends through may be
// named under the company domain.
func TestAMailServerNamedUnderTheCompanyDomainIsAllowed(t *testing.T) {
	e, l := newCompanyEnv(t)
	e.set(t, "mail_server", settings.MailServer{Host: "mail.example.org", IPv4: "192.0.2.10"})
	id := e.addMailbox(t, "own_server", "sales@send.example.net", 0)
	e.passPreflight(t, "send.example.net")

	checkReason(t, e.authorize(t, e.mailSend(t, l, id, "first_contact")), "")
}

func TestIsCompanyDomainMatchesTheDomainAndItsSubdomains(t *testing.T) {
	e := newEnv(t, safety.WithCompanyDomain(company))
	cases := map[string]bool{
		"sales@example.org":          true,
		"Sales@Example.ORG":          true,
		"sales@mail.example.org":     true,
		"sales@notexample.org":       false,
		"sales@example.org.example.": false,
		"sales@example.org.net":      false,
		"sales@example.net":          false,
		"example.org":                false, // not an address
		"":                           false,
	}
	for address, want := range cases {
		if got := e.guard.IsCompanyDomain(address); got != want {
			t.Errorf("IsCompanyDomain(%q) = %v, want %v", address, got, want)
		}
	}
}
