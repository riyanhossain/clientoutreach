package web_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSpotCheckShownAsAlreadySent(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Barton Roofing", Website: "https://barton.example.com"})
	spotID, ids := f.addSpotCheck(t, lead)

	page := f.get(t, fmt.Sprintf("/approvals?item=%d", spotID))

	if row := element(t, page, "a", "Spot check: first email already sent"); !strings.Contains(row, "Barton Roofing") {
		t.Errorf("queue row %q does not name the lead", row)
	}
	for _, want := range []string{
		"Spot check: this sequence was not held for you. Its first email went out at 11:42, because Clinics for Barton Roofing is trusted.",
		"Sent today at 11:42",
		"Looks right keeps the campaign trusted.",
		"Edit changes the emails still to come, and sends Clinics for Barton Roofing back to review all",
		"Reject stops this sequence, so nothing more goes to this lead, and sends the campaign back to review all.",
	} {
		if !strings.Contains(text(page), want) {
			t.Errorf("spot check lacks %q", want)
		}
	}
	if strings.Contains(page, fmt.Sprintf("/messages/%d/edit", ids[0])) {
		t.Error("the email already sent can be edited")
	}
	if !strings.Contains(page, fmt.Sprintf("/messages/%d/edit", ids[1])) {
		t.Error("an email still to come cannot be edited")
	}
	for _, gone := range []string{"Approve sequence", `name="for"`} {
		if strings.Contains(page, gone) {
			t.Errorf("spot check offers %q, which only a waiting sequence has", gone)
		}
	}
}

func TestRejectingSpotCheckReturnsCampaignToReviewAll(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Barton Roofing", Website: "https://barton.example.com"})
	spotID, ids := f.addSpotCheck(t, lead)

	body := readOK(t, f.postForm(t, itemPath(spotID, "reject"), url.Values{"pick": {"wrong facts"}}))

	if want := "Nothing more goes to this lead, and the campaign is back to review all."; !strings.Contains(body, want) {
		t.Errorf("reject partial lacks %q:\n%s", want, body)
	}
	var trust string
	if err := f.db.QueryRowContext(t.Context(), `SELECT c.trust FROM messages m JOIN enrollments e ON e.id = m.enrollment_id
		JOIN campaigns c ON c.id = e.campaign_id WHERE m.id = ?`, ids[0]).Scan(&trust); err != nil {
		t.Fatalf("reading trust: %v", err)
	}
	if trust != "review_all" {
		t.Errorf("campaign trust = %q after a rejected spot check, want review_all", trust)
	}
}

// addSpotCheck does what a trusted campaign does with a sequence whose
// checks all passed: approves it, sends its first email, and queues the same
// messages as a spot check. It returns the spot check and the message ids.
func (f approvalsFixture) addSpotCheck(t *testing.T, lead leads.Lead) (int64, []int64) {
	t.Helper()
	seqID, ids := f.addSequenceItem(t, lead)
	if err := f.approvals.Approve(t.Context(), seqID); err != nil {
		t.Fatalf("approving sequence: %v", err)
	}
	var campaignID, enrollmentID int64
	if err := f.db.QueryRowContext(t.Context(), `SELECT e.campaign_id, e.id FROM approval_items i
		JOIN enrollments e ON e.id = i.enrollment_id WHERE i.id = ?`, seqID).Scan(&campaignID, &enrollmentID); err != nil {
		t.Fatalf("reading the sequence's campaign: %v", err)
	}
	if err := f.approvals.SetTrust(t.Context(), campaignID, "trusted", "streak"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}
	now := store.Ms(f.clk.Now())
	f.exec(t, `UPDATE messages SET status = 'sent', sent_at = ? WHERE id = ?`, now, ids[0])
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO approval_items (kind, enrollment_id, lead_id, urgent,
		status, reject_reason, created_at) VALUES ('spot_check', ?, ?, 0, 'pending', '', ?)`, enrollmentID, lead.ID, now)
	if err != nil {
		t.Fatalf("inserting spot check: %v", err)
	}
	spotID, _ := res.LastInsertId()
	for _, id := range ids {
		f.exec(t, `INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, spotID, id)
	}
	return spotID, ids
}
