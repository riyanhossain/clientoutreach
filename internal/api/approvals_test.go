package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestQueueGroupsRepliesFirstWithOldestWait(t *testing.T) {
	f := newApprovalsFixture(t)
	f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"}))
	f.clk.Advance(time.Hour)
	f.addSpotCheck(f.addLead(leads.NewLead{Name: "Barton Roofing", Website: "https://barton.example.com"}))
	f.clk.Advance(2*time.Hour + 10*time.Minute)
	f.addReplyItem(f.addLead(leads.NewLead{Name: "Harbour Dental", Website: "https://harbour.example.com"}),
		"Asks for a call on Friday", "Could you do a call Friday morning?", "Friday works.")

	var q approvalQueue
	f.ok(f.do(http.MethodGet, agentA, "/approvals", nil), &q)

	if q.Total != 3 || q.OldestWait != "3 h 10 m" {
		t.Errorf("total %d, oldest wait %q; want 3 and 3 h 10 m", q.Total, q.OldestWait)
	}
	want := map[string]int{"all": 3, "reply": 1, "spot": 1, "sequence": 1, "social": 0}
	for k, n := range want {
		if q.Counts[k] != n {
			t.Errorf("count of %s = %d, want %d", k, q.Counts[k], n)
		}
	}
	var got []string
	for _, g := range q.Groups {
		for _, row := range g.Items {
			got = append(got, g.Kind+": "+row.Name+": "+row.Line)
		}
	}
	if w := []string{
		"reply: Harbour Dental: Reply: Asks for a call on Friday",
		"spot: Barton Roofing: Spot check: first email already sent",
		"sequence: Brightside Physio: 3 emails, first one goes today",
	}; !slices.Equal(got, w) {
		t.Errorf("queue = %q, want %q", got, w)
	}
	if q.Groups[0].Title != "Replies, answer these first" || !q.Groups[0].Items[0].Urgent {
		t.Errorf("first group %q, urgent %v; want the urgent replies", q.Groups[0].Title, q.Groups[0].Items[0].Urgent)
	}

	f.ok(f.do(http.MethodGet, agentA, "/approvals?kind=spot", nil), &q)
	if len(q.Groups) != 1 || q.Groups[0].Kind != "spot" || q.Total != 3 {
		t.Errorf("kind=spot gives groups %+v of %d, want the spot checks of 3", q.Groups, q.Total)
	}
	f.errorCode(f.do(http.MethodGet, agentA, "/approvals?kind=nonsense", nil), http.StatusBadRequest)
}

func TestItemShowsTheEmailsAndWhyTheLeadQualified(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com",
		Country: "US", City: "Austin"})
	if err := f.svc.Leads.SetScore(t.Context(), lead.ID, 74, "Takes bookings online."); err != nil {
		t.Fatalf("SetScore: %v", err)
	}
	f.exec(`INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, ?, 'https://brightside.example.com', 200, 900, '[{"Code":"no_https","Detail":"Served over http"}]', '[]')`,
		lead.ID, store.Ms(approvalsT0))
	f.exec(`INSERT INTO evidence (lead_id, quote, page_url, bears_on, found_at) VALUES (?, ?, ?, 'need', ?)`,
		lead.ID, "Book your appointment online.", "https://brightside.example.com/book", store.Ms(approvalsT0))
	itemID, ids := f.addSequenceItem(lead)

	var it approvalItem
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", itemID), nil), &it)

	if it.Kind != "sequence" || !it.Pending || it.Name != "Brightside Physio" ||
		it.Place != "brightside.example.com, Austin, US" || it.To != "info@example.com" {
		t.Errorf("head = %q %v %q %q %q", it.Kind, it.Pending, it.Name, it.Place, it.To)
	}
	if it.Score != 74 || it.ScoreReason != "Takes bookings online." || !it.Checked ||
		len(it.Findings) != 1 || it.Findings[0].Label != "No HTTPS" || it.Findings[0].Detail != "Served over http" {
		t.Errorf("why this lead = %d %q %v %+v", it.Score, it.ScoreReason, it.Checked, it.Findings)
	}
	if len(it.Quotes) != 1 || it.Quotes[0].Quote != "Book your appointment online." ||
		it.Quotes[0].PageURL != "https://brightside.example.com/book" {
		t.Errorf("quotes = %+v", it.Quotes)
	}
	if it.Campaign != "Clinics for Brightside Physio" || it.Variant != "Lead with the phone layout" ||
		it.Planned != "Today, then Fri 20 Nov and Thu 26 Nov" {
		t.Errorf("plan = %q %q %q", it.Campaign, it.Variant, it.Planned)
	}
	if len(it.Messages) != 3 {
		t.Fatalf("%d messages, want 3", len(it.Messages))
	}
	m := it.Messages[1]
	if m.ID != ids[1] || m.Heading != "Step 2" || m.Planned != "Day 4, Fri 20 Nov" || m.Day != 4 ||
		m.Subject != "Step 2 subject" || m.Body != "Drafted step 2." || m.Words != 3 || m.ReadOnly {
		t.Errorf("step 2 = %+v", m)
	}
	if footer := it.Messages[0].Footer; !strings.Contains(footer, message.OptOutLine) || it.Messages[1].Footer != "" ||
		!it.Messages[1].SameFooter {
		t.Errorf("the opt-out line is shown once, under step 1: %q, then %q", footer, it.Messages[1].Footer)
	}

	f.errorCode(f.do(http.MethodGet, agentA, "/approvals/999", nil), http.StatusNotFound)
}

func TestSpotCheckShowsWhatWentOutAndTheTrust(t *testing.T) {
	f := newApprovalsFixture(t)
	spotID, _ := f.addSpotCheck(f.addLead(leads.NewLead{Name: "Barton Roofing", Website: "https://barton.example.com"}))

	var it approvalItem
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", spotID), nil), &it)

	if it.Kind != "spot" || it.FirstSent != "11:42" || it.TrustedSince != "Mon 16 Nov" || it.CampaignID == 0 {
		t.Errorf("spot check = %q, first sent %q, trusted since %q", it.Kind, it.FirstSent, it.TrustedSince)
	}
	if first := it.Messages[0]; !first.Sent || !first.ReadOnly || first.Planned != "Sent today at 11:42" {
		t.Errorf("the email already sent = %+v, want sent and read-only", first)
	}
	if it.Messages[1].ReadOnly {
		t.Error("an email still to come cannot be edited")
	}
}

func TestReplyItemShowsWhatTheyWrote(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, _ := f.addReplyItem(f.addLead(leads.NewLead{Name: "Harbour Dental"}),
		"Asks for a call on Friday", "Could you do a call Friday morning?", "Friday works.")

	var it approvalItem
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", itemID), nil), &it)

	if it.Kind != "reply" || it.Inbound == nil || it.Inbound.Body != "Could you do a call Friday morning?" ||
		it.Inbound.ClassLabel != "Interested" || it.Inbound.Summary != "Asks for a call on Friday" {
		t.Fatalf("reply = %q, inbound %+v", it.Kind, it.Inbound)
	}
	if len(it.Messages) != 1 || it.Messages[0].Heading != "Your answer" || it.Messages[0].Body != "Friday works." {
		t.Errorf("answer = %+v", it.Messages)
	}
}

func TestApproveGoesThroughTheApprovalService(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))
	path := fmt.Sprintf("/approvals/%d/approve", itemID)

	var done approvalDone
	f.ok(f.do(http.MethodPost, agentA, path, nil), &done)

	if done.Text != "Approved. Nothing is sent now: the agent sends each email on its planned day." {
		t.Errorf("answer %q", done.Text)
	}
	it, ms := f.item(itemID)
	if it.Status != "approved" {
		t.Errorf("item status = %q, want approved", it.Status)
	}
	for _, m := range ms {
		if m.Status != message.StatusApproved {
			t.Errorf("message %d status = %q, want approved", m.ID, m.Status)
		}
	}
	es, err := f.svc.Log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.ApprovalApproved}})
	if err != nil || len(es) != 1 {
		t.Errorf("approval.approved actions = %d (%v), want 1", len(es), err)
	}
	if body := f.errorCode(f.do(http.MethodPost, agentA, path, nil), http.StatusConflict); body.Error.Code != "already_decided" {
		t.Errorf("approving twice = %q, want already_decided", body.Error.Code)
	}
}

func TestApproveRefusesEmailsWithProblems(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))
	f.exec(`UPDATE messages SET body = ? WHERE id = ?`, "Write to me at sam@example.com."+message.Footer(approvalsProfile), ids[0])

	body := f.errorCode(f.do(http.MethodPost, agentA, fmt.Sprintf("/approvals/%d/approve", itemID), nil), http.StatusConflict)

	if body.Error.Code != "blocked" || body.Error.Message != "Fix the problems in the emails before approving." {
		t.Errorf("error = %+v", body.Error)
	}
	if it, _ := f.item(itemID); it.Status != "pending" {
		t.Errorf("item status = %q, want pending", it.Status)
	}
}

func TestRejectAndSnoozeAsToday(t *testing.T) {
	f := newApprovalsFixture(t)
	rejectID, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))
	snoozeID, _ := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Harbour Dental",
		Website: "https://harbour.example.com"}))
	reject := fmt.Sprintf("/approvals/%d/reject", rejectID)
	snooze := fmt.Sprintf("/approvals/%d/snooze", snoozeID)

	if body := f.errorCode(f.do(http.MethodPost, agentA, reject, map[string]string{"pick": " "}),
		http.StatusUnprocessableEntity); body.Error.Fields["reason"] == "" {
		t.Errorf("a reject without a reason = %+v, want a reason field error", body.Error)
	}
	var done approvalDone
	f.ok(f.do(http.MethodPost, agentA, reject, map[string]string{"pick": "wrong tone", "note": "too formal"}), &done)
	if done.Text != "Rejected: wrong tone: too formal. It will not be sent." {
		t.Errorf("reject answer %q", done.Text)
	}
	var status, reason string
	if err := f.svc.DB.QueryRowContext(t.Context(), `SELECT status, reject_reason FROM approval_items WHERE id = ?`,
		rejectID).Scan(&status, &reason); err != nil || status != "rejected" || reason != "wrong tone: too formal" {
		t.Errorf("rejected item = %q %q (%v)", status, reason, err)
	}

	if body := f.errorCode(f.do(http.MethodPost, agentA, snooze, map[string]string{"for": "2d"}),
		http.StatusUnprocessableEntity); body.Error.Fields["for"] != "Choose 1 day, 3 days or 1 week." {
		t.Errorf("a snooze of 2 days = %+v", body.Error)
	}
	f.ok(f.do(http.MethodPost, agentA, snooze, map[string]string{"for": "3d"}), &done)
	if done.Text != "Snoozed until Thu 19 Nov 11:42. It comes back to the queue then." {
		t.Errorf("snooze answer %q", done.Text)
	}
	var until int64
	if err := f.svc.DB.QueryRowContext(t.Context(), `SELECT status, snoozed_until FROM approval_items WHERE id = ?`,
		snoozeID).Scan(&status, &until); err != nil || status != "snoozed" ||
		!store.FromMs(until).Equal(approvalsT0.AddDate(0, 0, 3)) {
		t.Errorf("snoozed item = %q until %v (%v)", status, store.FromMs(until), err)
	}
}

func TestEditStepChangesOnlyThatStep(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))

	var it approvalItem
	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/messages/%d", ids[1]),
		map[string]string{"subject": "A new subject", "body": "A new body.\r\nOn two lines."}), &it)

	if it.ID != itemID || it.Messages[1].Body != "A new body.\nOn two lines." || it.Messages[1].Subject != "A new subject" {
		t.Errorf("the item after the edit = %d, step 2 %+v", it.ID, it.Messages[1])
	}
	_, ms := f.item(itemID)
	for i, m := range ms {
		wantSubject, wantBody := fmt.Sprintf("Step %d subject", i+1), fmt.Sprintf("Drafted step %d.", i+1)
		if i == 1 {
			wantSubject, wantBody = "A new subject", "A new body.\nOn two lines."
		}
		if m.Subject != wantSubject || m.Body != wantBody+message.Footer(approvalsProfile) {
			t.Errorf("step %d = %q %q, want %q and %q with the footer", i+1, m.Subject, m.Body, wantSubject, wantBody)
		}
	}

	f.errorCode(f.do(http.MethodPost, agentA, "/messages/999", map[string]string{"subject": "x", "body": "y"}),
		http.StatusNotFound)
}

func TestApprovalRoutesKeepAgentsApart(t *testing.T) {
	f := newApprovalsFixture(t)
	itemID, ids := f.addSequenceItem(f.addLead(leads.NewLead{Name: "Brightside Physio",
		Website: "https://brightside.example.com"}))

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/approvals", agentA, agentB, "Brightside Physio")
	apitest.CrossAgent(t, f.h, fmt.Sprintf("/api/agents/{id}/approvals/%d", itemID), agentA, agentB, "Brightside Physio")

	for path, body := range map[string]any{
		fmt.Sprintf("/approvals/%d/approve", itemID): nil,
		fmt.Sprintf("/approvals/%d/reject", itemID):  map[string]string{"pick": "wrong tone"},
		fmt.Sprintf("/approvals/%d/snooze", itemID):  map[string]string{"for": "1d"},
		fmt.Sprintf("/messages/%d", ids[0]):          map[string]string{"subject": "Changed", "body": "Changed."},
	} {
		if rec := f.do(http.MethodPost, agentB, path, body); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s as agent B = %d, want 404", path, rec.Code)
		}
	}
	it, ms := f.item(itemID)
	if it.Status != "pending" || ms[0].Subject != "Step 1 subject" {
		t.Errorf("agent B's requests changed A's item: %q, %q", it.Status, ms[0].Subject)
	}
}

func TestApprovalMarksTheEvidenceStepOneIsBuiltOn(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	f.exec(`INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, ?, 'https://brightside.example.com', 200, 900,
		'[{"Code":"no_https","Detail":"Served over http"},{"Code":"slow","Detail":"Loads in 6 s"}]', '[]')`,
		lead.ID, store.Ms(approvalsT0))
	var quoteIDs []int64
	for _, q := range []string{"Book your appointment online.", "Open on Saturdays."} {
		quoteIDs = append(quoteIDs, f.exec(`INSERT INTO evidence (lead_id, quote, page_url, bears_on, found_at)
			VALUES (?, ?, 'https://brightside.example.com/about', 'need', ?)`, lead.ID, q, store.Ms(approvalsT0)))
	}
	itemID, ids := f.addSequenceItem(lead)
	// Step 2's value proves only step 1's is read.
	f.exec(`UPDATE messages SET built_on = ? WHERE id = ?`, "no_https", ids[1])

	cases := []struct {
		name, builtOn  string
		quote, finding int // the marked one's index, or -1
	}{
		{"a quote by its id", fmt.Sprint(quoteIDs[1]), 1, -1},
		{"a finding by its code", "slow", -1, 1},
		{"an older draft with none", "", -1, -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f.exec(`UPDATE messages SET built_on = ? WHERE id = ?`, c.builtOn, ids[0])
			var it approvalItem
			f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", itemID), nil), &it)
			if len(it.Quotes) != 2 || len(it.Findings) != 2 {
				t.Fatalf("quotes %d, findings %d; want 2 and 2", len(it.Quotes), len(it.Findings))
			}
			for i, q := range it.Quotes {
				if q.BuiltOn != (i == c.quote) {
					t.Errorf("quote %d built_on = %v", i, q.BuiltOn)
				}
			}
			for i, fd := range it.Findings {
				if fd.BuiltOn != (i == c.finding) {
					t.Errorf("finding %s built_on = %v", fd.Code, fd.BuiltOn)
				}
			}
		})
	}
}
