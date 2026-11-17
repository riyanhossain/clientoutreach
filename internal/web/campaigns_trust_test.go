package web_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestStreakShown(t *testing.T) {
	f := newCampaignFixture(t)
	c := f.saveCampaign(t, "Example clinics", nil)
	for range 14 {
		if _, err := f.log.Record(t.Context(), actionlog.Entry{Type: actionlog.ApprovalApproved, CampaignID: c.ID,
			Detail: map[string]any{"kind": "sequence", "edited": false, "cause": "owner"}}); err != nil {
			t.Fatalf("recording approval: %v", err)
		}
	}

	page := f.get(t, fmt.Sprintf("/campaigns/%d", c.ID))

	for _, want := range []string{"Review all", "Approved in a row without an edit 14 of 20",
		"6 more and this campaign becomes trusted.", "Replies always wait for you."} {
		if !strings.Contains(text(page), want) {
			t.Errorf("campaign page lacks %q", want)
		}
	}
	if strings.Contains(page, `name="review_all"`) {
		t.Error("a campaign at review all offers Back to review all")
	}
}

func TestBackToReviewAllButton(t *testing.T) {
	f := newCampaignFixture(t)
	c := f.saveCampaign(t, "Example clinics", nil)
	if err := f.approvals.SetTrust(t.Context(), c.ID, "trusted", "streak"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}
	path := fmt.Sprintf("/campaigns/%d", c.ID)
	page := f.get(t, path)
	if !strings.Contains(page, `name="review_all"`) || !strings.Contains(text(page), "Trusted since Mon 16 Nov") {
		t.Fatalf("trusted campaign page lacks its level or the Back to review all button:\n%s", text(page))
	}
	form := campaignForm("Example clinics")
	form.Set("review_all", "1")

	body := okBody(t, f.postForm(t, path, path, form))

	level, _, err := f.approvals.Trust(t.Context(), c.ID)
	if err != nil {
		t.Fatalf("Trust: %v", err)
	}
	if level != "review_all" {
		t.Errorf("trust = %q after Back to review all, want review_all", level)
	}
	if !strings.Contains(text(body), "Every sequence waits for you") {
		t.Errorf("the page after the button does not show review all:\n%s", text(body))
	}
	changes, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.CampaignTrustChanged}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	owner := false
	for _, e := range changes {
		owner = owner || (e.Detail["to"] == "review_all" && e.Detail["cause"] == "owner")
	}
	if !owner {
		t.Errorf("campaign.trust_changed actions = %v, want one to review_all by the owner", changes)
	}
}
