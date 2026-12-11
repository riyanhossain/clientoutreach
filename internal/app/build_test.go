package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// searcher records the queries it is asked and finds nothing.
type searcher struct{ queries []string }

func (s *searcher) Search(_ context.Context, query string) ([]verify.Result, error) {
	s.queries = append(s.queries, query)
	return nil, nil
}

func TestBuildHandsTheSearcherToVerification(t *testing.T) {
	s := &searcher{}
	o := testOptions(clock.NewFake(t0))
	o.Searcher = s
	o.Model = llmtest.NewFake(`{"verdict":"unsure","reason":"It has no website to check.","sources":[]}`)
	a, err := Build(t.Context(), testConfig(t), o)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	svc := a.Services()
	lead, _, err := svc.Leads.Upsert(t.Context(), leads.NewLead{Kind: "business", Name: "Harbor Dental",
		Country: "US", City: "Springfield", Segment: "A", Source: "test", SourceRef: "1"})
	if err != nil {
		t.Fatalf("adding a lead: %v", err)
	}

	if err := svc.Verify.HandleVerify(t.Context(), json.RawMessage(fmt.Sprintf(`{"lead_id":%d}`, lead.ID))); err != nil {
		t.Fatalf("lead.verify: %v", err)
	}
	if want := []string{"Harbor Dental Springfield"}; !slices.Equal(s.queries, want) {
		t.Errorf("the searcher was asked %q, want %q", s.queries, want)
	}
}

func TestBuildHandsTheCompanyDomainToTheGuardAndTheScreens(t *testing.T) {
	o := testOptions(clock.NewFake(t0))
	o.CompanyDomain = "example.org"
	a, err := Build(t.Context(), testConfig(t), o)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })

	if !a.Guard().IsCompanyDomain("sales@mail.example.org") {
		t.Error("the guard does not know the company domain")
	}
	if svc := a.Services(); svc.CompanyDomain != "example.org" || svc.MailCheck == nil {
		t.Errorf("Services has CompanyDomain %q and MailCheck %v, want example.org and the agent's checker",
			svc.CompanyDomain, svc.MailCheck)
	}
}

func TestBuildWithNoCompanyDomainKnowsNone(t *testing.T) {
	a := buildWith(t, testConfig(t))

	if a.Guard().IsCompanyDomain("sales@example.org") || a.Services().CompanyDomain != "" {
		t.Error("an agent built with no company domain has one")
	}
}
