package approval_test

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func (f fixture) socialDraft(t *testing.T, channel, action, to, body string) int64 {
	t.Helper()
	id, err := f.messages.Insert(t.Context(), message.Message{
		LeadID: f.leadID, Channel: channel, Direction: message.DirectionOut,
		Action: action, To: to, Body: body, Status: message.StatusDraft,
		PromptID: "social.v1", PromptVersion: 1, Model: "llmtest/fake",
	})
	if err != nil {
		t.Fatalf("inserting social draft: %v", err)
	}
	return id
}

func TestSocialItemIsNeverAutoApproved(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "auto_mode", map[string]bool{
		"linkedin/comment": true,
		"linkedin/connect": true,
		"linkedin/message": true,
	}); err != nil {
		t.Fatalf("setting auto_mode: %v", err)
	}
	msgID := f.socialDraft(t, "linkedin", "comment",
		"https://www.linkedin.com/feed/update/urn:li:activity:1",
		"Happy to share how we structure that.")

	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	if got := f.item(t, itemID).Status; got != "pending" {
		t.Errorf("item status = %q, want pending", got)
	}
	if got := f.message(t, msgID).Status; got != message.StatusDraft {
		t.Errorf("message status = %q, want draft", got)
	}
	if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
		t.Errorf("approval.approved actions = %d, want 0", n)
	}
}

func TestSocialItemIsNeverTrustedOrSpotChecked(t *testing.T) {
	f := newFixture(t)
	f.setTrusted(t, f.campaignID)

	// Even with a trusted campaign, an enrolment id and FactsMatched set,
	// social items never auto-approve and never create spot checks.
	for i := range 12 {
		msgID := f.socialDraft(t, "linkedin", "comment",
			"https://www.linkedin.com/feed/update/urn:li:activity:1",
			"One practical tip on that setup.")
		it := approval.Item{Kind: "social", LeadID: f.leadID, FactsMatched: true}
		if i == 0 {
			it.EnrollmentID = f.enrollmentID
		}
		itemID, err := f.svc.Submit(t.Context(), it, []int64{msgID})
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		if got := f.item(t, itemID).Status; got != "pending" {
			t.Fatalf("item status = %q, want pending", got)
		}
		if got := f.message(t, msgID).Status; got != message.StatusDraft {
			t.Fatalf("message status = %q, want draft", got)
		}
	}
	if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
		t.Errorf("approval.approved actions = %d, want 0", n)
	}
	pending, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	for _, it := range pending {
		if it.Kind != "social" {
			t.Errorf("unexpected pending item kind %q, want only social", it.Kind)
		}
	}

	// Approving 20 social items unedited never promotes a campaign to trusted.
	if err := f.svc.SetTrust(t.Context(), f.campaignID, "review_all", "owner"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}
	for range 20 {
		msgID := f.socialDraft(t, "linkedin", "message", "in/sam-example", "Thanks for connecting.")
		itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		if err := f.svc.Approve(t.Context(), itemID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
	}
	if level, streak := f.trust(t, f.campaignID); level != "review_all" || streak != 0 {
		t.Errorf("campaign trust = %s (streak %d), want review_all (streak 0)", level, streak)
	}
}

func TestSocialItemApproveSetsMessagesApprovedWithNoEnrollment(t *testing.T) {
	f := newFixture(t)
	msgID := f.socialDraft(t, "linkedin", "comment",
		"https://www.linkedin.com/feed/update/urn:li:activity:2", "Helpful comment.")
	var itemID int64
	err := store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		var err error
		itemID, err = f.svc.SubmitTx(t.Context(), tx, approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
		return err
	})
	if err != nil {
		t.Fatalf("SubmitTx: %v", err)
	}
	if err := f.svc.Approve(t.Context(), itemID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got := f.message(t, msgID).Status; got != message.StatusApproved {
		t.Errorf("message status = %q, want approved", got)
	}
	if got := f.item(t, itemID); got.Status != "approved" || got.EnrollmentID != 0 {
		t.Errorf("item = %+v, want approved with no enrolment", got)
	}
	if status, _ := f.enrollment(t); status != "pending_approval" {
		t.Errorf("unrelated enrollment status = %q, want pending_approval", status)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if len(es) != 1 || es[0].CampaignID != 0 || es[0].Detail["kind"] != "social" || es[0].Detail["cause"] != "owner" {
		t.Errorf("approval.approved = %+v, want one social owner approval with no campaign", es)
	}
}

func TestSocialItemRejectRequiresReasonAndMarksRejected(t *testing.T) {
	f := newFixture(t)
	msgID := f.socialDraft(t, "linkedin", "connect", "in/sam-example", "Saw your reply.")
	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := f.svc.Reject(t.Context(), itemID, "  "); err == nil {
		t.Fatal("Reject with blank reason succeeded, want error")
	}
	if err := f.svc.Reject(t.Context(), itemID, "Too generic."); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got := f.message(t, msgID).Status; got != message.StatusRejected {
		t.Errorf("message status = %q, want rejected", got)
	}
	if got := f.item(t, itemID).Status; got != "rejected" {
		t.Errorf("item status = %q, want rejected", got)
	}
	es := f.actions(t, actionlog.ApprovalRejected)
	if len(es) != 1 || es[0].Detail["kind"] != "social" || es[0].Reason != "Too generic." {
		t.Errorf("approval.rejected = %+v, want one social rejection", es)
	}
}

func TestSocialItemSnoozeHidesUntilFutureTime(t *testing.T) {
	f := newFixture(t)
	msgID := f.socialDraft(t, "linkedin", "message", "in/sam-example", "Happy to chat.")
	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := f.svc.Snooze(t.Context(), itemID, start.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if items, err := f.svc.Pending(t.Context()); err != nil || len(items) != 0 {
		t.Fatalf("Pending while snoozed = %+v, %v; want empty", items, err)
	}
	f.clk.Advance(time.Hour)
	items, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending after snooze: %v", err)
	}
	if len(items) != 1 || items[0].ID != itemID || items[0].Kind != "social" {
		t.Errorf("Pending after snooze = %+v, want item %d (social)", items, itemID)
	}
}

func TestSocialItemEditKeepsFirstOriginalBody(t *testing.T) {
	f := newFixture(t)
	msgID := f.socialDraft(t, "linkedin", "message", "in/sam-example", "Original message.")
	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "social", LeadID: f.leadID}, []int64{msgID})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if err := f.svc.EditMessage(t.Context(), msgID, "", "Edited once."); err != nil {
		t.Fatalf("first EditMessage: %v", err)
	}
	if err := f.svc.EditMessage(t.Context(), msgID, "", "Edited twice."); err != nil {
		t.Fatalf("second EditMessage: %v", err)
	}
	m := f.message(t, msgID)
	if m.OriginalBody != "Original message." || m.Body != "Edited twice." {
		t.Errorf("message = original %q, body %q", m.OriginalBody, m.Body)
	}
	if err := f.svc.Approve(t.Context(), itemID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if len(es) != 1 || es[0].Detail["edited"] != true {
		t.Errorf("approval.approved = %+v, want edited=true", es)
	}
	if got := f.statuses(t, []int64{msgID}); !slices.Equal(got, []string{message.StatusApproved}) {
		t.Errorf("statuses = %v, want [approved]", got)
	}
}
