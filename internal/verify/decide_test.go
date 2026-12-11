package verify_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

func TestAVerdictIsReusedForNinetyDays(t *testing.T) {
	e := newEnv(t, setup{hosts: clinic(homePage), replies: []string{verifiedReply, verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")
	e.mustRun(l.ID)
	backToFound := func() {
		t.Helper()
		if err := e.leads.SetStage(t.Context(), l.ID, leads.StageFound, "manual: test"); err != nil {
			t.Fatalf("moving the lead back: %v", err)
		}
	}
	read := len(e.sites.urls())

	e.clock.Advance(89 * 24 * time.Hour)
	backToFound()
	e.mustRun(l.ID)

	if n := e.rows(l.ID); n != 1 {
		t.Errorf("verifications = %d, want the first one reused", n)
	}
	if got := len(e.sites.urls()); got != read || len(e.model.Requests()) != 1 {
		t.Errorf("requests %d (was %d), model calls %d; want nothing read or asked again", got, read, len(e.model.Requests()))
	}
	if got := e.stage(l.ID); got != leads.StageQualified {
		t.Errorf("stage = %s, want qualified by the reused verdict", got)
	}

	e.clock.Advance(2 * 24 * time.Hour)
	backToFound()
	e.mustRun(l.ID)

	if n := e.rows(l.ID); n != 2 || len(e.model.Requests()) != 2 {
		t.Errorf("verifications = %d, model calls = %d; want the lead checked again after 90 days", n, len(e.model.Requests()))
	}
}

func TestALeadNoLongerFoundIsLeftAlone(t *testing.T) {
	e := newEnv(t, setup{hosts: clinic(homePage)})
	l := e.addLead("Harbor Dental", "http://clinic.example/")
	if err := e.leads.SetStage(t.Context(), l.ID, leads.StageDisqualified, "manual: test"); err != nil {
		t.Fatalf("disqualifying: %v", err)
	}

	e.mustRun(l.ID)

	if n := e.rows(l.ID); n != 0 || len(e.sites.urls()) != 0 {
		t.Errorf("verifications = %d, requests = %v; want nothing done", n, e.sites.urls())
	}
}

func TestDecideStoresTheOwnersVerdictAndMovesTheLead(t *testing.T) {
	e := newEnv(t, setup{})
	ctx := t.Context()
	unsure := e.addLead("Harbor Dental", "")
	skipped := e.addLead("Seaside Smiles", "")

	if err := e.svc.Decide(ctx, unsure.ID, verify.Verified, "I called them."); err != nil {
		t.Fatalf("Decide verified: %v", err)
	}
	if err := e.svc.Decide(ctx, skipped.ID, verify.Reject, ""); err != nil {
		t.Fatalf("Decide reject: %v", err)
	}

	if v := e.latest(unsure.ID); v.Verdict != verify.Verified || v.DecidedBy != "owner" || v.Reason != "I called them." {
		t.Errorf("verdict = %+v, want the owner's verified with the note", v)
	}
	if got := e.stage(unsure.ID); got != leads.StageQualified {
		t.Errorf("stage = %s, want qualified", got)
	}
	if v := e.latest(skipped.ID); v.Verdict != verify.Reject || v.DecidedBy != "owner" || v.Reason != "The owner skipped it." {
		t.Errorf("verdict = %+v, want the owner's reject", v)
	}
	if got := e.stage(skipped.ID); got != leads.StageDisqualified {
		t.Errorf("stage = %s, want disqualified", got)
	}
	if a := e.actions(unsure.ID, actionlog.LeadVerified); len(a) != 1 || a[0].Detail["decided_by"] != "owner" {
		t.Errorf("lead.verified = %+v, want one by the owner", a)
	}

	// "It's real" is the way back for a rejected lead.
	if err := e.svc.Decide(ctx, skipped.ID, verify.Verified, ""); err != nil {
		t.Fatalf("Decide verified after reject: %v", err)
	}
	if got := e.stage(skipped.ID); got != leads.StageQualified {
		t.Errorf("stage = %s, want qualified again", got)
	}
	if err := e.svc.Decide(ctx, skipped.ID, "maybe", ""); err == nil || e.rows(skipped.ID) != 2 {
		t.Errorf("Decide(maybe) = %v with %d rows; want an error and nothing stored", err, e.rows(skipped.ID))
	}
}

func TestOwnersVerifiedNeverMovesALeadBack(t *testing.T) {
	e := newEnv(t, setup{})
	l := e.addLead("Harbor Dental", "")
	if err := e.leads.SetStage(t.Context(), l.ID, leads.StageContacted, "manual: test"); err != nil {
		t.Fatalf("moving to contacted: %v", err)
	}

	if err := e.svc.Decide(t.Context(), l.ID, verify.Verified, ""); err != nil {
		t.Fatalf("Decide: %v", err)
	}

	if got := e.stage(l.ID); got != leads.StageContacted {
		t.Errorf("stage = %s, want contacted still", got)
	}
}
