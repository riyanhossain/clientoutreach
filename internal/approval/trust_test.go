package approval_test

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestTwentyUneditedMakeTrusted(t *testing.T) {
	f := newFixture(t)
	for range 19 {
		f.decide(t, "approve")
	}
	if level, streak := f.trust(t, f.campaignID); level != "review_all" || streak != 19 {
		t.Fatalf("after 19 approvals trust = %s with streak %d, want review_all with 19", level, streak)
	}

	f.clk.Advance(time.Minute)
	f.decide(t, "approve")

	if level, _ := f.trust(t, f.campaignID); level != "trusted" {
		t.Fatalf("after 20 approvals level = %s, want trusted", level)
	}
	if got, want := f.trustSince(t, f.campaignID), store.Ms(start.Add(time.Minute)); got != want {
		t.Errorf("trust_since_at = %d, want %d", got, want)
	}
	f.wantTrustChanged(t, f.campaignID, "review_all", "trusted", "streak")
}

func TestEditResetsStreak(t *testing.T) {
	for _, how := range []string{"edit", "reject"} {
		t.Run(how, func(t *testing.T) {
			f := newFixture(t)
			for range 19 {
				f.decide(t, "approve")
			}
			f.decide(t, how)
			if level, streak := f.trust(t, f.campaignID); level != "review_all" || streak != 0 {
				t.Fatalf("after 19 approvals and an %s trust = %s with streak %d, want review_all with 0",
					how, level, streak)
			}

			f.decide(t, "approve")
			if level, streak := f.trust(t, f.campaignID); level != "review_all" || streak != 1 {
				t.Errorf("after one more approval trust = %s with streak %d, want review_all with 1", level, streak)
			}
		})
	}
}

func TestStreakCountsOnlySinceTheLastChange(t *testing.T) {
	f := newFixture(t)
	for range 20 {
		f.decide(t, "approve")
	}
	if err := f.svc.SetTrust(t.Context(), f.campaignID, "review_all", "owner"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}
	f.wantTrustChanged(t, f.campaignID, "trusted", "review_all", "owner")

	f.decide(t, "approve")
	if level, streak := f.trust(t, f.campaignID); level != "review_all" || streak != 1 {
		t.Errorf("trust = %s with streak %d, want review_all with 1", level, streak)
	}
}

func TestTrustedDraftWithFactsMatchedIsApproved(t *testing.T) {
	f := newFixture(t)
	f.setTrusted(t, f.campaignID)
	f.sendWithoutReview(t, true)

	itemID, ids := f.newSequence(t, true)

	it := f.item(t, itemID)
	if it.Status != "approved" {
		t.Errorf("item status = %q, want approved", it.Status)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"approved", "approved"}) {
		t.Errorf("message statuses = %v, want approved", got)
	}
	if status, _ := f.enrollmentOf(t, it.EnrollmentID); status != "active" {
		t.Errorf("enrollment status = %q, want active", status)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if len(es) != 1 || es[0].CampaignID != f.campaignID || es[0].Detail["cause"] != "trusted" ||
		es[0].Detail["kind"] != "sequence" {
		t.Errorf("approval.approved actions = %+v, want one for the campaign with cause trusted", es)
	}
}

func TestSequenceWaitsUnlessTrustedMatchedAndSettingOn(t *testing.T) {
	cases := map[string]struct{ trusted, factsMatched, on bool }{
		"trusted campaign, facts not matched":             {trusted: true, on: true},
		"review all, facts matched":                       {factsMatched: true, on: true},
		"trusted, facts matched, send_without_review off": {trusted: true, factsMatched: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if c.trusted {
				f.setTrusted(t, f.campaignID)
			}
			f.sendWithoutReview(t, c.on)

			itemID, ids := f.newSequence(t, c.factsMatched)

			if got := f.item(t, itemID).Status; got != "pending" {
				t.Errorf("item status = %q, want pending", got)
			}
			if got := f.statuses(t, ids); !slices.Equal(got, []string{"draft", "draft"}) {
				t.Errorf("message statuses = %v, want draft", got)
			}
			if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
				t.Errorf("approval.approved actions = %d, want 0", n)
			}
		})
	}
}

func TestEveryTenthGetsSpotCheck(t *testing.T) {
	f := newFixture(t)
	f.setTrusted(t, f.campaignID)
	f.sendWithoutReview(t, true)
	var items []int64
	var messages [][]int64
	for i := range 21 {
		if i == 5 {
			// The owner approves this one, so it is not a trusted sequence and
			// is not counted.
			owned, _ := f.newSequence(t, false)
			if err := f.svc.Approve(t.Context(), owned); err != nil {
				t.Fatalf("Approve: %v", err)
			}
		}
		id, ids := f.newSequence(t, true)
		items = append(items, id)
		messages = append(messages, ids)
	}

	pending, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("Pending = %+v, want two spot checks", pending)
	}
	for i, n := range []int{9, 19} {
		sequence := f.item(t, items[n])
		sc, ms, err := f.svc.Get(t.Context(), pending[i].ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if sc.Kind != "spot_check" || sc.Status != "pending" || sc.EnrollmentID != sequence.EnrollmentID ||
			sc.LeadID != sequence.LeadID {
			t.Errorf("spot check %d = %+v, want a pending spot check for sequence %+v", i, sc, sequence)
		}
		var got []int64
		for _, m := range ms {
			got = append(got, m.ID)
		}
		if !slices.Equal(got, messages[n]) {
			t.Errorf("spot check %d messages = %v, want %v", i, got, messages[n])
		}
	}
}

func TestEditedSpotCheckReturnsToReviewAll(t *testing.T) {
	f := newFixture(t)
	_, ids := f.spotCheck(t)
	f.clk.Advance(time.Minute)

	if err := f.svc.EditMessage(t.Context(), ids[1], "Step subject", "A better second email."); err != nil {
		t.Fatalf("EditMessage: %v", err)
	}

	if level, _ := f.trust(t, f.campaignID); level != "review_all" {
		t.Errorf("level = %s, want review_all", level)
	}
	if got, want := f.trustSince(t, f.campaignID), store.Ms(start.Add(time.Minute)); got != want {
		t.Errorf("trust_since_at = %d, want %d", got, want)
	}
	f.wantTrustChanged(t, f.campaignID, "trusted", "review_all", "spot_check_edited")
	if m := f.message(t, ids[1]); m.Body != "A better second email." || m.Status != "scheduled" {
		t.Errorf("message = body %q, status %q; want the edit, still scheduled", m.Body, m.Status)
	}
}

func TestEditOfSentSpotCheckMessageIsRefused(t *testing.T) {
	f := newFixture(t)
	_, ids := f.spotCheck(t)

	if err := f.svc.EditMessage(t.Context(), ids[0], "Step subject", "Too late."); err == nil {
		t.Fatal("EditMessage of a sent message succeeded, want an error")
	}
	if m := f.message(t, ids[0]); m.Body != "First email." || m.OriginalBody != "" {
		t.Errorf("message changed: body %q, original %q", m.Body, m.OriginalBody)
	}
	if level, _ := f.trust(t, f.campaignID); level != "trusted" {
		t.Errorf("level = %s, want trusted", level)
	}
	if n := len(f.actions(t, actionlog.ApprovalEdited)); n != 0 {
		t.Errorf("approval.edited actions = %d, want 0", n)
	}
}

func TestSpotCheckLooksRightChangesOnlyTheItem(t *testing.T) {
	f := newFixture(t)
	sc, ids := f.spotCheck(t)
	f.exec(t, `UPDATE messages SET status = 'sent' WHERE id = ?`, ids[1])
	f.exec(t, `UPDATE enrollments SET status = 'completed' WHERE id = ?`, sc.EnrollmentID)

	if err := f.svc.Approve(t.Context(), sc.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	if got := f.item(t, sc.ID).Status; got != "approved" {
		t.Errorf("spot check status = %q, want approved", got)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"sent", "sent"}) {
		t.Errorf("message statuses = %v, want sent", got)
	}
	if status, _ := f.enrollmentOf(t, sc.EnrollmentID); status != "completed" {
		t.Errorf("enrollment status = %q, want completed", status)
	}
	if level, _ := f.trust(t, f.campaignID); level != "trusted" {
		t.Errorf("level = %s, want trusted", level)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if e := es[0]; e.CampaignID != f.campaignID || e.Detail["kind"] != "spot_check" || e.Detail["cause"] != "owner" {
		t.Errorf("newest approval.approved = %+v, want the owner's, for the spot check", e)
	}
}

func TestRejectedSpotCheckStopsEnrollment(t *testing.T) {
	cases := map[string]struct {
		completed              bool
		wantStatus, wantReason string
		wantMessages           []string
	}{
		"active enrolment": {wantStatus: "stopped", wantReason: "spot_check_rejected",
			wantMessages: []string{"sent", "cancelled"}},
		"completed enrolment": {completed: true, wantStatus: "completed",
			wantMessages: []string{"sent", "sent"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			sc, ids := f.spotCheck(t)
			if c.completed {
				f.exec(t, `UPDATE messages SET status = 'sent' WHERE id = ?`, ids[1])
				f.exec(t, `UPDATE enrollments SET status = 'completed' WHERE id = ?`, sc.EnrollmentID)
			}

			if err := f.svc.Reject(t.Context(), sc.ID, "Wrong tone."); err != nil {
				t.Fatalf("Reject: %v", err)
			}

			if got := f.item(t, sc.ID).Status; got != "rejected" {
				t.Errorf("spot check status = %q, want rejected", got)
			}
			if status, reason := f.enrollmentOf(t, sc.EnrollmentID); status != c.wantStatus || reason != c.wantReason {
				t.Errorf("enrollment = %s/%q, want %s/%q", status, reason, c.wantStatus, c.wantReason)
			}
			if got := f.statuses(t, ids); !slices.Equal(got, c.wantMessages) {
				t.Errorf("message statuses = %v, want %v", got, c.wantMessages)
			}
			if level, _ := f.trust(t, f.campaignID); level != "review_all" {
				t.Errorf("level = %s, want review_all", level)
			}
			f.wantTrustChanged(t, f.campaignID, "trusted", "review_all", "spot_check_rejected")
		})
	}
}

func TestSpotCheckDecisionsAreNotInTheStreak(t *testing.T) {
	f := newFixture(t)
	sc, _ := f.spotCheck(t)
	if err := f.svc.SetTrust(t.Context(), f.campaignID, "review_all", "owner"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}

	if err := f.svc.Approve(t.Context(), sc.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	if _, streak := f.trust(t, f.campaignID); streak != 0 {
		t.Errorf("streak = %d, want 0", streak)
	}
}

func TestRepliesAlwaysWait(t *testing.T) {
	for _, on := range []bool{false, true} {
		t.Run(map[bool]string{false: "send_without_review off", true: "send_without_review on"}[on], func(t *testing.T) {
			f := newFixture(t)
			f.setTrusted(t, f.campaignID)
			f.sendWithoutReview(t, on)
			id := f.draft(t, 0, "A reply.")

			itemID, err := f.svc.Submit(t.Context(),
				approval.Item{Kind: "reply", LeadID: f.leadID, Urgent: true, FactsMatched: true}, []int64{id})
			if err != nil {
				t.Fatalf("Submit: %v", err)
			}

			if got := f.item(t, itemID).Status; got != "pending" {
				t.Errorf("item status = %q, want pending", got)
			}
			if got := f.message(t, id).Status; got != "draft" {
				t.Errorf("message status = %q, want draft", got)
			}
			if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
				t.Errorf("approval.approved actions = %d, want 0", n)
			}
		})
	}
}

func TestOwnerApprovesAReply(t *testing.T) {
	f := newFixture(t)
	id := f.draft(t, 0, "A reply.")
	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "reply", LeadID: f.leadID}, []int64{id})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	if err := f.svc.Approve(t.Context(), itemID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	if got := f.message(t, id).Status; got != "approved" {
		t.Errorf("message status = %q, want approved", got)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if len(es) != 1 || es[0].CampaignID != 0 || es[0].Detail["kind"] != "reply" {
		t.Errorf("approval.approved actions = %+v, want one for a reply with no campaign", es)
	}
}

func TestReviewAllReturnsEveryCampaign(t *testing.T) {
	f := newFixture(t)
	other := f.newCampaign(t, "Plumbers")
	f.setTrusted(t, f.campaignID)
	f.setTrusted(t, other)
	f.clk.Advance(time.Minute)

	if err := f.svc.ReviewAll(t.Context(), "stop_requests"); err != nil {
		t.Fatalf("ReviewAll: %v", err)
	}

	for _, id := range []int64{f.campaignID, other} {
		if level, _ := f.trust(t, id); level != "review_all" {
			t.Errorf("campaign %d level = %s, want review_all", id, level)
		}
		if got, want := f.trustSince(t, id), store.Ms(start.Add(time.Minute)); got != want {
			t.Errorf("campaign %d trust_since_at = %d, want %d", id, got, want)
		}
	}
	var changed []int64
	for _, e := range f.actions(t, actionlog.CampaignTrustChanged) {
		if e.Detail["from"] != "trusted" || e.Detail["to"] != "review_all" || e.Detail["cause"] != "stop_requests" {
			t.Errorf("campaign.trust_changed detail = %v, want trusted to review_all for stop_requests", e.Detail)
		}
		changed = append(changed, e.CampaignID)
	}
	slices.Sort(changed)
	if want := []int64{f.campaignID, other}; !slices.Equal(changed, want) {
		t.Errorf("campaign.trust_changed campaigns = %v, want %v", changed, want)
	}
}

func TestSetTrustRefusesUnknownLevelAndCampaign(t *testing.T) {
	f := newFixture(t)

	if err := f.svc.SetTrust(t.Context(), f.campaignID, "always", "owner"); err == nil {
		t.Error("SetTrust to an unknown level succeeded, want an error")
	}
	if err := f.svc.SetTrust(t.Context(), 999, "review_all", "owner"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("SetTrust of a missing campaign error = %v, want sql.ErrNoRows", err)
	}
	if level, _ := f.trust(t, f.campaignID); level != "review_all" {
		t.Errorf("level = %s, want review_all", level)
	}
	if n := len(f.actions(t, actionlog.CampaignTrustChanged)); n != 0 {
		t.Errorf("campaign.trust_changed actions = %d, want 0", n)
	}
}

func TestTrustOfMissingCampaignIsAnError(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.svc.Trust(t.Context(), 999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Trust error = %v, want sql.ErrNoRows", err)
	}
}
