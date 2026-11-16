package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestApprovalsListShowsUrgentFirstWithContext(t *testing.T) {
	f := newApprovalsFixture(t)
	physio := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com",
		Country: "US", City: "Austin"})
	if err := f.leads.SetScore(t.Context(), physio.ID, 74, "Takes bookings online."); err != nil {
		t.Fatalf("SetScore: %v", err)
	}
	f.exec(t, `INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, ?, 'https://brightside.example.com', 200, 900, '[{"Code":"no_https","Detail":"Served over http"}]', '[]')`,
		physio.ID, store.Ms(t0))
	seqID, _ := f.addSequenceItem(t, physio)
	f.clk.Advance(time.Hour)
	dental := f.addLead(t, leads.NewLead{Name: "Harbour Dental", Website: "https://harbour.example.com", Country: "US"})
	f.addReply(t, dental, "<r1@example.com>", "interested", "Asks for a call on Friday", "Could you do a call Friday morning?")
	replyID, _ := f.addReplyItem(t, dental, "<r1@example.com>", "Friday works.")

	page := f.get(t, "/approvals")
	if i, j := strings.Index(page, "Harbour Dental"), strings.Index(page, "Brightside Physio"); i < 0 || j < 0 || i > j {
		t.Errorf("queue order: Harbour Dental at %d, Brightside Physio at %d; want the urgent reply first", i, j)
	}
	if !strings.Contains(page, `<span>Approvals</span><span class="count">2</span>`) {
		t.Error("the sidebar does not count the 2 pending items")
	}

	seq := f.get(t, fmt.Sprintf("/approvals?item=%d", seqID))
	for _, want := range []string{"Brightside Physio", "brightside.example.com", "Austin, US", "74",
		"Takes bookings online.", "No HTTPS", "Served over http", "Clinics for Brightside Physio",
		"Lead with the phone layout", "Step 1 subject", "Drafted step 3.", "Day 4, Fri 20 Nov", "Day 10, Thu 26 Nov"} {
		if !strings.Contains(seq, want) {
			t.Errorf("sequence item is missing %q", want)
		}
	}

	reply := f.get(t, fmt.Sprintf("/approvals?item=%d", replyID))
	for _, want := range []string{"Harbour Dental", "Could you do a call Friday morning?", "Interested",
		"Asks for a call on Friday", "Friday works."} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply item is missing %q", want)
		}
	}
}

func TestApproveViaPostMarksItemAndReturnsPartial(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, _ := f.addSequenceItem(t, lead)

	body := readOK(t, f.postForm(t, itemPath(itemID, "approve"), nil))

	if strings.Contains(body, "<html") {
		t.Error("approve returned a whole page, want the item partial")
	}
	if !strings.Contains(body, fmt.Sprintf(`id="item-%d"`, itemID)) || !strings.Contains(body, "Approved") {
		t.Errorf("approve partial does not replace the item with an approved notice:\n%s", body)
	}
	it, ms := f.item(t, itemID)
	if it.Status != "approved" {
		t.Errorf("item status = %q, want approved", it.Status)
	}
	for _, m := range ms {
		if m.Status != message.StatusApproved {
			t.Errorf("message %d status = %q, want approved", m.ID, m.Status)
		}
	}
}

func TestRejectWithoutReasonIsRefused(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, _ := f.addSequenceItem(t, lead)

	body := readOK(t, f.postForm(t, itemPath(itemID, "reject"), url.Values{"note": {"  "}}))
	if !strings.Contains(body, "Give a reason") {
		t.Errorf("refusal does not ask for a reason:\n%s", body)
	}
	if it, _ := f.item(t, itemID); it.Status != "pending" {
		t.Fatalf("item status after refusal = %q, want pending", it.Status)
	}

	readOK(t, f.postForm(t, itemPath(itemID, "reject"), url.Values{"pick": {"wrong tone"}, "note": {"too formal"}}))
	if it, _ := f.item(t, itemID); it.Status != "rejected" {
		t.Errorf("item status = %q, want rejected", it.Status)
	}
	var reason string
	if err := f.db.QueryRowContext(t.Context(), `SELECT reject_reason FROM approval_items WHERE id = ?`,
		itemID).Scan(&reason); err != nil {
		t.Fatalf("reading reason: %v", err)
	}
	if reason != "wrong tone: too formal" {
		t.Errorf("reject reason = %q, want %q", reason, "wrong tone: too formal")
	}
}

func TestEditSavesAndKeepsOriginalBody(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, ids := f.addSequenceItem(t, lead)

	page := f.get(t, fmt.Sprintf("/approvals?item=%d", itemID))
	if !strings.Contains(page, ">Drafted step 1.</textarea>") {
		t.Errorf("edit form does not show the body without its footer:\n%s", page)
	}

	body := readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", ids[0]),
		url.Values{"subject": {"A better subject"}, "body": {"Rewritten by the owner."}}))
	if !strings.Contains(body, "Saved") || strings.Contains(body, "<html") {
		t.Errorf("edit partial does not confirm the save:\n%s", body)
	}
	m, err := f.messages.Get(t.Context(), ids[0])
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	want := "Rewritten by the owner." + message.Footer(testProfile)
	if m.Subject != "A better subject" || m.Body != want {
		t.Errorf("stored subject %q body %q, want %q and %q", m.Subject, m.Body, "A better subject", want)
	}
	if orig := "Drafted step 1." + message.Footer(testProfile); m.OriginalBody != orig {
		t.Errorf("original body = %q, want %q", m.OriginalBody, orig)
	}
}

func TestEditOfReplyKeepsItWhole(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Harbour Dental", Website: "https://harbour.example.com"})
	f.addReply(t, lead, "<r1@example.com>", "question", "Asks the price", "What would it cost?")
	_, msgID := f.addReplyItem(t, lead, "<r1@example.com>", "It starts small.\n\nSam Example")

	readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", msgID),
		url.Values{"subject": {"Re: Your site"}, "body": {"It depends on the pages.\n\nSam Example"}}))

	m, err := f.messages.Get(t.Context(), msgID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if m.Body != "It depends on the pages.\n\nSam Example" {
		t.Errorf("reply body = %q, want it stored as edited, with no footer", m.Body)
	}
}

func TestEditIsRefusedAfterProfileChanged(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, ids := f.addSequenceItem(t, lead)
	moved := testProfile
	moved.BusinessAddress = "2 New Road, Springfield"
	if err := f.settings.SetProfile(t.Context(), moved); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}

	if page := f.get(t, fmt.Sprintf("/approvals?item=%d", itemID)); !strings.Contains(page, "The profile changed after this was drafted") {
		t.Errorf("item does not say the profile changed:\n%s", page)
	}
	body := readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", ids[0]),
		url.Values{"subject": {"S"}, "body": {"New text."}}))
	if !strings.Contains(body, "The profile changed after this was drafted") {
		t.Errorf("edit was not refused:\n%s", body)
	}
	if m, _ := f.messages.Get(t.Context(), ids[0]); m.OriginalBody != "" {
		t.Errorf("message was edited: body %q", m.Body)
	}
}

func TestEditWithUnknownURLShowsProblemAndBlocksApproval(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, ids := f.addSequenceItem(t, lead)

	body := readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", ids[1]),
		url.Values{"subject": {"Step 2 subject"}, "body": {"See https://unknown.example.net/offer for more."}}))
	if !strings.Contains(body, "links to https://unknown.example.net/offer") {
		t.Errorf("edit partial does not show the link problem:\n%s", body)
	}

	body = readOK(t, f.postForm(t, itemPath(itemID, "approve"), nil))
	if !strings.Contains(body, "Fix the problems") {
		t.Errorf("approve was not refused:\n%s", body)
	}
	if it, _ := f.item(t, itemID); it.Status != "pending" {
		t.Errorf("item status = %q, want pending", it.Status)
	}
}

func TestSnoozeHidesItemUntilDue(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, _ := f.addSequenceItem(t, lead)

	body := readOK(t, f.postForm(t, itemPath(itemID, "snooze"), url.Values{"for": {"3d"}}))
	if !strings.Contains(body, "Snoozed") {
		t.Errorf("snooze partial:\n%s", body)
	}
	if page := f.get(t, "/approvals"); strings.Contains(page, "Brightside Physio") {
		t.Error("snoozed item is still listed")
	}
	f.clk.Advance(3*24*time.Hour - time.Minute)
	if page := f.get(t, "/approvals"); strings.Contains(page, "Brightside Physio") {
		t.Error("item is back before its snooze ended")
	}
	f.clk.Advance(time.Minute)
	if page := f.get(t, "/approvals"); !strings.Contains(page, "Brightside Physio") {
		t.Error("item is not back after its snooze ended")
	}
}

func TestSnoozeRefusesUnknownLength(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, _ := f.addSequenceItem(t, lead)

	if resp := f.postForm(t, itemPath(itemID, "snooze"), url.Values{"for": {"1y"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	if it, _ := f.item(t, itemID); it.Status != "pending" {
		t.Errorf("item status = %q, want pending", it.Status)
	}
}

func TestAlreadyDecidedItemShowsNotice(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, ids := f.addSequenceItem(t, lead)
	if err := f.approvals.Approve(t.Context(), itemID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	posts := map[string]url.Values{
		itemPath(itemID, "approve"):              nil,
		itemPath(itemID, "reject"):               {"pick": {"not a fit"}},
		itemPath(itemID, "snooze"):               {"for": {"1d"}},
		fmt.Sprintf("/messages/%d/edit", ids[0]): {"subject": {"S"}, "body": {"Late edit."}},
	}
	for path, form := range posts {
		body := readOK(t, f.postForm(t, path, form))
		if !strings.Contains(body, "already decided") {
			t.Errorf("POST %s does not say already decided:\n%s", path, body)
		}
		if !strings.Contains(body, fmt.Sprintf(`id="queue-%d" hx-swap-oob="delete"`, itemID)) {
			t.Errorf("POST %s does not remove the item from the queue:\n%s", path, body)
		}
	}
	if it, _ := f.item(t, itemID); it.Status != "approved" {
		t.Errorf("item status = %q, want approved", it.Status)
	}
}

func TestPostsRequireMatchingOrigin(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Brightside Physio", Website: "https://brightside.example.com"})
	itemID, ids := f.addSequenceItem(t, lead)

	evil := http.Header{"Origin": {"https://evil.example.com"}, "Referer": {"https://evil.example.com/"}}
	for _, path := range []string{itemPath(itemID, "approve"), itemPath(itemID, "reject"),
		itemPath(itemID, "snooze"), fmt.Sprintf("/messages/%d/edit", ids[0])} {
		if resp := f.post(t, path, evil, ""); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s from another origin: status %d, want 403", path, resp.StatusCode)
		}
	}
	it, ms := f.item(t, itemID)
	if it.Status != "pending" || ms[0].OriginalBody != "" {
		t.Errorf("item changed: status %q, message 1 original %q", it.Status, ms[0].OriginalBody)
	}
}
