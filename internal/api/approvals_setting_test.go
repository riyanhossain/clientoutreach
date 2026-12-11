package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// sendWithoutReview turns the setting as the owner's Settings screen does.
func (f approvalsFixture) sendWithoutReview(on bool) {
	f.t.Helper()
	var saved struct{ Saved bool }
	f.ok(f.do(http.MethodPatch, agentA, "/settings", map[string]bool{"send_without_review": on}), &saved)
}

// addTrustedSequence stores a sequence as addSequenceItem does, in a campaign
// that is trusted before it is submitted with its facts matched, so it is
// approved without the owner. It returns the campaign and message IDs.
func (f approvalsFixture) addTrustedSequence(lead leads.Lead) (int64, []int64) {
	f.t.Helper()
	campaignID, enrollmentID, ids := f.addSequenceDrafts(lead)
	if err := f.svc.Approvals.SetTrust(f.t.Context(), campaignID, "trusted", "streak"); err != nil {
		f.t.Fatalf("SetTrust: %v", err)
	}
	itemID, err := f.svc.Approvals.Submit(f.t.Context(), approval.Item{Kind: "sequence", EnrollmentID: enrollmentID,
		LeadID: lead.ID, FactsMatched: true}, ids)
	if err != nil {
		f.t.Fatalf("submitting sequence: %v", err)
	}
	if it, _ := f.item(itemID); it.Status != "approved" {
		f.t.Fatalf("trusted sequence is %s, want approved", it.Status)
	}
	return campaignID, ids
}

func (f approvalsFixture) trustLevel(campaignID int64) string {
	f.t.Helper()
	level, _, err := f.svc.Approvals.Trust(f.t.Context(), campaignID)
	if err != nil {
		f.t.Fatalf("Trust: %v", err)
	}
	return level
}

func (f approvalsFixture) statuses(ids []int64) []string {
	f.t.Helper()
	var got []string
	for _, id := range ids {
		m, err := f.svc.Messages.Get(f.t.Context(), id)
		if err != nil {
			f.t.Fatalf("getting message %d: %v", id, err)
		}
		got = append(got, m.Status)
	}
	return got
}

func TestSettingsListsTheCampaignsThatWillStart(t *testing.T) {
	f := newApprovalsFixture(t)
	trusted, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Trusted Dental"}))
	f.addSequenceItem(f.addLead(leads.NewLead{Name: "Review Dental"}))
	pausedID, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Paused Dental"}))
	var trustedCampaign, pausedCampaign int64
	for id, dest := range map[int64]*int64{trusted: &trustedCampaign, pausedID: &pausedCampaign} {
		if err := f.svc.DB.QueryRowContext(t.Context(), `SELECT e.campaign_id FROM approval_items i
			JOIN enrollments e ON e.id = i.enrollment_id WHERE i.id = ?`, id).Scan(dest); err != nil {
			t.Fatalf("reading campaign: %v", err)
		}
		if err := f.svc.Approvals.SetTrust(t.Context(), *dest, "trusted", "streak"); err != nil {
			t.Fatalf("SetTrust: %v", err)
		}
	}
	f.exec(`UPDATE campaigns SET status = 'paused' WHERE id = ?`, pausedCampaign)

	var got settingsResponse
	f.ok(f.do(http.MethodGet, agentA, "/settings", nil), &got)

	want := []willStartCampaign{{ID: trustedCampaign, Name: "Clinics for Trusted Dental"}}
	if got.SendWithoutReview || !slices.Equal(got.WillStart, want) {
		t.Errorf("settings = send_without_review %v, will_start %+v; want off and %+v",
			got.SendWithoutReview, got.WillStart, want)
	}
}

func TestTurningItOnRecordsSettingsChanged(t *testing.T) {
	f := newApprovalsFixture(t)

	f.sendWithoutReview(true)

	if on, err := f.svc.Settings.SendWithoutReview(t.Context()); err != nil || !on {
		t.Fatalf("send_without_review = %v, %v; want on", on, err)
	}
	es, err := f.svc.Log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SettingsChanged}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(es) != 1 || es[0].Detail["key"] != "send_without_review" {
		t.Errorf("settings.changed actions = %+v, want one for send_without_review", es)
	}
}

func TestTurningItOffReturnsCampaignsToReviewAll(t *testing.T) {
	f := newApprovalsFixture(t)
	f.sendWithoutReview(true)
	a, _ := f.addTrustedSequence(f.addLead(leads.NewLead{Name: "First Dental"}))
	b, _ := f.addTrustedSequence(f.addLead(leads.NewLead{Name: "Second Dental"}))

	f.sendWithoutReview(false)

	for _, id := range []int64{a, b} {
		if level := f.trustLevel(id); level != "review_all" {
			t.Errorf("campaign %d trust = %s, want review_all", id, level)
		}
	}
	es, err := f.svc.Log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.CampaignTrustChanged}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(es) == 0 || es[0].Detail["cause"] != "send_without_review_off" {
		t.Errorf("newest campaign.trust_changed = %+v, want cause send_without_review_off", es)
	}
}

func TestSavingItOffAgainLeavesTrustAlone(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Trusted Dental"}))
	it, _ := f.item(itemID)
	var campaignID int64
	if err := f.svc.DB.QueryRowContext(t.Context(), `SELECT campaign_id FROM enrollments WHERE id = ?`,
		it.EnrollmentID).Scan(&campaignID); err != nil {
		t.Fatalf("reading campaign: %v", err)
	}
	if err := f.svc.Approvals.SetTrust(t.Context(), campaignID, "trusted", "streak"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}

	f.sendWithoutReview(false)

	if level := f.trustLevel(campaignID); level != "trusted" {
		t.Errorf("trust after saving off while off = %s, want trusted", level)
	}
	if it, _ := f.item(itemID); it.Status != "pending" {
		t.Errorf("waiting sequence is %s, want still pending", it.Status)
	}
}

func TestTurningItOffPutsUnreviewedUnsentStepsBackInApprovals(t *testing.T) {
	f := newApprovalsFixture(t)
	f.sendWithoutReview(true)
	_, alone := f.addTrustedSequence(f.addLead(leads.NewLead{Name: "Alone Dental"}))
	f.exec(`UPDATE messages SET status = 'sent', sent_at = 1 WHERE id = ?`, alone[0])
	f.exec(`UPDATE messages SET status = 'scheduled' WHERE id = ?`, alone[1])
	ownedID, owned := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Owned Dental"}))
	if err := f.svc.Approvals.Approve(t.Context(), ownedID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	f.exec(`UPDATE messages SET status = 'scheduled' WHERE id = ?`, owned[0])

	f.sendWithoutReview(false)

	if got, want := f.statuses(alone), []string{"sent", "draft", "draft"}; !slices.Equal(got, want) {
		t.Errorf("unreviewed sequence = %v, want %v", got, want)
	}
	if got, want := f.statuses(owned), []string{"scheduled", "approved", "approved"}; !slices.Equal(got, want) {
		t.Errorf("owner-approved sequence = %v, want %v: a step a person approved stays scheduled", got, want)
	}
	pending, err := f.svc.Approvals.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Kind != "sequence" {
		t.Fatalf("pending items = %+v, want the unreviewed sequence", pending)
	}
	_, ms := f.item(pending[0].ID)
	if len(ms) != 2 || ms[0].ID != alone[1] || ms[1].ID != alone[2] || ms[0].Status != message.StatusDraft {
		t.Errorf("returned item's messages = %+v, want steps 2 and 3 as drafts", ms)
	}
}

func TestSettingsRampRoundTripsAsStored(t *testing.T) {
	f := newApprovalsFixture(t)
	var got settingsResponse
	f.ok(f.do(http.MethodGet, agentA, "/settings", nil), &got)
	if want := (emailRamp{StartPerDay: 5, EndPerDay: 20, Days: 21}); got.EmailRamp != want {
		t.Errorf("GET email_ramp = %+v, want the stored default %+v", got.EmailRamp, want)
	}

	var saved struct{ Saved bool }
	f.ok(f.do(http.MethodPatch, agentA, "/settings", map[string]any{
		"caps":       []map[string]any{{"channel": "email", "action": "first_contact", "per_day": 12}},
		"email_ramp": map[string]int{"start_per_day": 3, "end_per_day": 15, "days": 14},
	}), &saved)

	var stored string
	if err := f.svc.DB.QueryRowContext(t.Context(), `SELECT value_json FROM settings WHERE key = 'email_ramp'`).
		Scan(&stored); err != nil {
		t.Fatalf("reading the stored ramp: %v", err)
	}
	if want := `{"StartPerDay":3,"EndPerDay":15,"Days":14}`; stored != want {
		t.Errorf("stored email_ramp = %s, want %s", stored, want)
	}
}
