package campaign_test

import (
	"math/rand/v2"
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// withVerdicts rebuilds e's campaign service to read the owner's verdicts
// from a verify service, and returns that service. Nothing here makes a
// request or asks a model: only the owner decides.
func (e env) withVerdicts(t *testing.T) (env, *verify.Service) {
	t.Helper()
	ld := leads.New(e.db, e.log, e.clock)
	v := verify.New(e.db, &http.Client{}, nil, ld, e.log, e.clock)
	e.svc = campaign.New(e.db, settings.New(e.db), ld, e.guard, e.log, e.clock,
		campaign.WithRand(rand.New(rand.NewPCG(1, 2))), campaign.WithRecipientCheck(mailcheck.New(e.dns)),
		campaign.WithOwnerVerdicts(v))
	return e, v
}

// noSiteLead stores a found lead with no website and a score of 0, as one
// that was never scored.
func (e env) noSiteLead(t *testing.T, name string) int64 {
	t.Helper()
	id := e.lead(t, leadSpec{name: name, stage: "found"})
	e.exec(t, `UPDATE leads SET website = '', score = 0 WHERE id = ?`, id)
	return id
}

func TestOwnerVerifiedLeadMeetsMinScore(t *testing.T) {
	e, v := newEnv(t).withVerdicts(t)
	spec := validCampaign("Dentists")
	spec.MinScore = 50
	c := e.campaign(t, spec)
	id := e.noSiteLead(t, "owned")
	if err := v.Decide(t.Context(), id, verify.Verified, ""); err != nil {
		t.Fatalf("deciding: %v", err)
	}

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"owned"}) {
		t.Fatalf("enrolled = %v, want [owned], the lead the owner marked real", got)
	}
}

func TestAgentVerifiedLowScoreStillFiltered(t *testing.T) {
	e, _ := newEnv(t).withVerdicts(t)
	spec := validCampaign("Dentists")
	spec.MinScore = 50
	c := e.campaign(t, spec)
	id := e.lead(t, leadSpec{name: "agent", score: 30})
	e.exec(t, `INSERT INTO verifications (lead_id, verdict, decided_by, reason, signals_json, sources_json,
		model, checked_at) VALUES (?, 'verified', 'agent', 'The site names it.', '{}', '[]', '', ?)`,
		id, store.Ms(e.clock.Now()))

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); len(got) != 0 {
		t.Fatalf("enrolled = %v, want none: the agent's verdict does not lift a score under the minimum", got)
	}
}
