package app

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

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
