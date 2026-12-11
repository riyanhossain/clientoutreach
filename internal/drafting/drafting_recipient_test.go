package drafting_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// withRecipientCheck is e's drafting service over campaigns that check
// recipient domains, as the app wires them.
func (e env) withRecipientCheck() *drafting.Service {
	c := clock.NewFake(t0)
	n := notify.New(e.db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	ld := leads.New(e.db, e.log, c)
	// Contactable only reads stored answers, so the checker needs no resolver.
	cs := campaign.New(e.db, e.settings, ld, safety.New(e.db, e.settings, e.log, n, c), e.log, c,
		campaign.WithRecipientCheck(mailcheck.New(nil)))
	return drafting.New(e.db, e.llm, e.settings, cs, ld, e.messages, e.approvals, n, e.log, c)
}

func TestDraftingNeverWritesToARefusedAddress(t *testing.T) {
	// The lead's own address, which drafting would otherwise prefer, is at a
	// domain with no mail server, and noreply@ is unattended.
	refused := []identity{{ownAddress, true}, {"noreply@mail.example.org", true}}
	cases := map[string]struct {
		ids  []identity
		want string // "": nothing is drafted and the enrolment stops
	}{
		"to the address left":       {ids: append(refused, identity{"dentist@mail.example.org", false}), want: "dentist@mail.example.org"},
		"to none when none is left": {ids: refused},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, c.ids, reply(t, cleanSteps()))
			e.exec(t, `INSERT INTO recipient_domains (domain, receives_mail, checked_at) VALUES (?, 0, ?), (?, 1, ?)`,
				leadDomain, store.Ms(t0), "mail.example.org", store.Ms(t0))

			err := e.withRecipientCheck().HandleSequence(t.Context(),
				json.RawMessage(fmt.Sprintf(`{"enrollment_id":%d}`, e.enrollment.ID)))
			if err != nil {
				t.Fatalf("draft.sequence: %v", err)
			}

			ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
			if err != nil {
				t.Fatalf("listing messages: %v", err)
			}
			if c.want == "" {
				if len(ms) != 0 || len(e.llm.Requests()) != 0 {
					t.Errorf("%d drafts and %d model requests, want none", len(ms), len(e.llm.Requests()))
				}
				e.assertStoppedInvalid(t)
				return
			}
			for _, m := range ms {
				if m.To != c.want {
					t.Errorf("step %d is to %s, want %s", m.StepNo, m.To, c.want)
				}
			}
			if len(ms) == 0 {
				t.Errorf("no drafts, want them to %s", c.want)
			}
		})
	}
}
