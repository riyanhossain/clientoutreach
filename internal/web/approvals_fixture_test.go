package web_test

import (
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// testProfile is the owner every approvals test drafts for.
var testProfile = settings.OwnerProfile{Name: "Sam Example", BusinessName: "Example Studio",
	BusinessAddress: "1 Example Street, Springfield", BookingURL: "https://book.example.com/call"}

// approvalsFixture is a screen fixture with an owner profile and a way to
// queue items the way drafting and the inbox do.
type approvalsFixture struct {
	screenFixture
	approvals *approval.Service
}

func newApprovalsFixture(t *testing.T) approvalsFixture {
	t.Helper()
	f := approvalsFixture{screenFixture: newScreenFixture(t)}
	f.approvals = approval.New(f.db, f.settings, f.log, f.clk)
	if err := f.settings.SetProfile(t.Context(), testProfile); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	return f
}

// addSequenceItem queues a three-step sequence (days 0, 4 and 10) for lead,
// each body ending with the footer, and returns the item and message ids.
func (f approvalsFixture) addSequenceItem(t *testing.T, lead leads.Lead) (int64, []int64) {
	t.Helper()
	now := store.Ms(f.clk.Now())
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO campaigns (name, segment, source, source_config_json,
		channel, countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'osm', '{}', 'email', '["US"]', 20, 50, 'active', ?)`, "Clinics for "+lead.Name, now)
	if err != nil {
		t.Fatalf("inserting campaign: %v", err)
	}
	campaignID, _ := res.LastInsertId()
	for i, offset := range []int{0, 4, 10} {
		f.exec(t, `INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, ?, ?, 'Brief.')`,
			campaignID, i+1, offset)
	}
	res, err = f.db.ExecContext(t.Context(), `INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'Lead with the phone layout', 'Brief.', 1)`, campaignID)
	if err != nil {
		t.Fatalf("inserting variant: %v", err)
	}
	variantID, _ := res.LastInsertId()
	res, err = f.db.ExecContext(t.Context(), `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status,
		stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', ?, ?)`,
		lead.ID, campaignID, variantID, now, now)
	if err != nil {
		t.Fatalf("inserting enrollment: %v", err)
	}
	enrollmentID, _ := res.LastInsertId()

	var ids []int64
	for step := 1; step <= 3; step++ {
		ids = append(ids, f.addMessage(t, message.Message{LeadID: lead.ID, EnrollmentID: enrollmentID,
			Direction: message.DirectionOut, StepNo: step, To: "info@example.com", From: "sam@example.com",
			Subject: fmt.Sprintf("Step %d subject", step), Body: fmt.Sprintf("Drafted step %d.", step) + message.Footer(testProfile),
			Status: message.StatusDraft}))
	}
	itemID, err := f.approvals.Submit(t.Context(), approval.Item{Kind: "sequence", EnrollmentID: enrollmentID,
		LeadID: lead.ID}, ids)
	if err != nil {
		t.Fatalf("submitting sequence: %v", err)
	}
	return itemID, ids
}

// addReply stores an inbound reply from lead with its class and the
// classifier's summary, as the inbox does, and returns its id.
func (f approvalsFixture) addReply(t *testing.T, lead leads.Lead, externalID, class, summary, body string) int64 {
	t.Helper()
	id := f.addMessage(t, message.Message{LeadID: lead.ID, Direction: message.DirectionIn, To: "sam@example.com",
		From: "owner@example.com", Subject: "Re: Your site", Body: body, Status: message.StatusReceived,
		SentAt: f.clk.Now(), ExternalID: externalID, Classification: class})
	f.record(t, actionlog.Entry{Type: actionlog.ReplyClassified, Channel: "email", LeadID: lead.ID,
		Result: actionlog.ResultSuccess, Reason: class,
		Detail: map[string]any{"message_id": id, "class": class, "summary": summary}})
	return id
}

// addReplyItem queues an urgent drafted answer to the inbound message with
// externalID, and returns the item and message ids.
func (f approvalsFixture) addReplyItem(t *testing.T, lead leads.Lead, externalID, body string) (int64, int64) {
	t.Helper()
	id := f.addMessage(t, message.Message{LeadID: lead.ID, Direction: message.DirectionOut, To: "owner@example.com",
		From: "sam@example.com", Subject: "Re: Your site", Body: body, Status: message.StatusDraft, InReplyTo: externalID})
	itemID, err := f.approvals.Submit(t.Context(), approval.Item{Kind: "reply", LeadID: lead.ID, Urgent: true},
		[]int64{id})
	if err != nil {
		t.Fatalf("submitting reply: %v", err)
	}
	return itemID, id
}

func (f approvalsFixture) item(t *testing.T, id int64) (approval.Item, []message.Message) {
	t.Helper()
	it, ms, err := f.approvals.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("getting item %d: %v", id, err)
	}
	return it, ms
}

// readOK reads resp's body, failing unless the status is 200.
func readOK(t *testing.T, resp *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, body:\n%s", resp.StatusCode, body)
	}
	return string(body)
}

func itemPath(id int64, action string) string { return fmt.Sprintf("/approvals/%d/%s", id, action) }
