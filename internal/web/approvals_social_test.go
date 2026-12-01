package web_test

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func (f approvalsFixture) addSocialItem(t *testing.T, lead leads.Lead, sg signals.Signal, action, to, body string) (int64, int64) {
	t.Helper()
	sigStore := signals.New(f.db, f.log, f.clk)
	sg.LeadID = lead.ID
	if sg.Channel == "" {
		sg.Channel = "linkedin"
	}
	if sg.At.IsZero() {
		sg.At = f.clk.Now()
	}
	sigID, _, err := sigStore.Record(t.Context(), sg)
	if err != nil {
		t.Fatalf("recording signal: %v", err)
	}
	msgID := f.addMessage(t, message.Message{
		LeadID: lead.ID, Channel: sg.Channel, Direction: message.DirectionOut,
		Action: action, To: to, Body: body, Status: message.StatusDraft,
		PromptID: "social.v1", PromptVersion: 1, Model: "example/draft",
	})
	f.record(t, actionlog.Entry{
		Type: actionlog.DraftCreated, Channel: sg.Channel, CampaignID: sg.CampaignID,
		LeadID: lead.ID, PromptID: "social.v1", PromptVersion: 1, Model: "example/draft",
		Result: actionlog.ResultSuccess,
		Detail: map[string]any{"message_id": msgID, "signal_id": sigID, "action": action},
	})
	itemID, err := f.approvals.Submit(t.Context(), approval.Item{Kind: "social", LeadID: lead.ID}, []int64{msgID})
	if err != nil {
		t.Fatalf("submitting social item: %v", err)
	}
	return itemID, msgID
}

func TestApprovalsShowsTheSignalBesideTheDraft(t *testing.T) {
	f := newApprovalsFixture(t)

	nowMs := store.Ms(f.clk.Now())
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO campaigns (name, segment, source, source_config_json,
		channel, countries_json, daily_cap, min_score, status, created_at)
		VALUES ('Austin clinic owners on LinkedIn', 'B', 'posts', '{"phrases":["patients calling to book"]}',
		'linkedin', '["US"]', 10, 0, 'active', ?)`, nowMs)
	if err != nil {
		t.Fatalf("inserting posts campaign: %v", err)
	}
	campID, _ := res.LastInsertId()

	maya := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Maya Lin", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/maya-lin",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/maya-lin", Published: true}},
	})
	devon := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Devon Brooks", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/devon-brooks",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/devon-brooks", Published: true}},
	})
	priya := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Priya Nair", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/priya-nair",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/priya-nair", Published: true}},
	})
	carlos := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Carlos Mendez", City: "Round Rock", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/carlos-mendez",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/carlos-mendez", Published: true}},
	})

	postURL := "https://linkedin.example/posts/maya-lin-booking-7269"
	commentID, commentMsgID := f.addSocialItem(t, maya, signals.Signal{
		CampaignID: campID, Kind: "intent_post", URL: postURL, ExternalID: "post-7269",
		Text: `Patients keep calling to book because our phone form breaks <script>alert(1)</script>`,
	}, "comment", postURL, "Keeping your scheduler and rebuilding only the mobile screen works well.")

	replyURL := "https://linkedin.example/posts/devon-brooks-intake-7264"
	connectDraft := "Hi Devon, following up on your question on my comment: yes, they kept their existing scheduler behind the new mobile screen."
	connectID, connectMsgID := f.addSocialItem(t, devon, signals.Signal{
		CampaignID: campID, Kind: "comment_reply", URL: replyURL, ExternalID: "reply-7264",
		Text: "Did they keep their existing scheduler behind the new page?",
	}, "connect", "in/devon-brooks", connectDraft)

	acceptID, _ := f.addSocialItem(t, priya, signals.Signal{
		CampaignID: campID, Kind: "connection_accepted", URL: "javascript:alert(1)", ExternalID: "acc-7251",
		Text: "",
	}, "message", "in/priya-nair", "Thanks for connecting, Priya. My calendar is at https://book.example.com/call.")

	inMsgID := f.addMessage(t, message.Message{
		LeadID: carlos.ID, Channel: "linkedin", Direction: message.DirectionIn,
		From: "in/carlos-mendez", Body: "Rough ballpark, what does fixing the phone appointment page cost?",
		Status: message.StatusReceived, SentAt: f.clk.Now(), ExternalID: "msg-901", Classification: "question",
	})
	f.record(t, actionlog.Entry{
		Type: actionlog.ReplyClassified, Channel: "linkedin", LeadID: carlos.ID,
		Result: actionlog.ResultSuccess, Reason: "question",
		Detail: map[string]any{"message_id": inMsgID, "class": "question", "summary": "Asks about price"},
	})
	answerID, _ := f.addSocialItem(t, carlos, signals.Signal{
		CampaignID: campID, Kind: "message", ExternalID: "msg-901",
		Text: "Rough ballpark, what does fixing the phone appointment page cost?",
	}, "message", "in/carlos-mendez", "Happy to take a look at your appointment page; pick a time at https://book.example.com/call.")

	// 1. Comment on post: plain action, signal quote (escaped), safe link, draft, and Approve/Edit/Reject/Snooze.
	rawComment := f.get(t, fmt.Sprintf("/approvals?kind=social&item=%d", commentID))
	if strings.Contains(rawComment, "<script>alert(1)</script>") {
		t.Fatalf("post text was not escaped:\n%s", rawComment)
	}
	commentPage := text(rawComment)
	for _, want := range []string{
		"Social 4",
		"Maya Lin",
		"LinkedIn · Comment on post",
		"Signal that allows this action",
		"Matching post",
		`Matched campaign phrase "patients calling to book" in Austin clinic owners on LinkedIn`,
		"Patients keep calling to book because our phone form breaks <script>alert(1)</script>",
		"Allows a comment on that post, or a connection request",
		"Drafted comment",
		"Keeping your scheduler and rebuilding only the mobile screen works well.",
		"Approve", "Edit", "Reject", "Snooze",
	} {
		if !strings.Contains(commentPage, want) {
			t.Errorf("comment item page lacks %q:\n%s", want, commentPage)
		}
	}
	linkRe := regexp.MustCompile(`<a [^>]*href="` + regexp.QuoteMeta(postURL) + `"[^>]*target="_blank"[^>]*rel="noopener noreferrer"`)
	if !linkRe.MatchString(rawComment) {
		t.Errorf("comment item lacks new-tab noopener link to %s:\n%s", postURL, rawComment)
	}

	// 2. Connection request: reply signal, 200-character limit (CO-124), and no raw handle.
	rawConnect := f.get(t, fmt.Sprintf("/approvals?item=%d", connectID))
	connectPage := text(rawConnect)
	for _, want := range []string{
		"Devon Brooks",
		"LinkedIn · Connection request",
		"Replied to your comment",
		"Did they keep their existing scheduler behind the new page?",
		"Connection request · Note",
		fmt.Sprintf("%d of 200 characters · plain text, no links", len(connectDraft)),
		connectDraft,
	} {
		if !strings.Contains(connectPage, want) {
			t.Errorf("connect item page lacks %q:\n%s", want, connectPage)
		}
	}
	if strings.Contains(connectPage, "of 300 characters") {
		t.Errorf("connect item shows 300 characters instead of LinkedIn's 200:\n%s", connectPage)
	}

	// 3. Accepted connection request: plain words, unsafe javascript: URL suppressed, no raw handle.
	rawAccept := f.get(t, fmt.Sprintf("/approvals?item=%d", acceptID))
	if strings.Contains(rawAccept, "javascript:alert") {
		t.Fatalf("unsafe signal URL rendered:\n%s", rawAccept)
	}
	acceptPage := text(rawAccept)
	for _, want := range []string{
		"Priya Nair",
		"LinkedIn · Message",
		"Accepted your connection request",
		"Allows a LinkedIn message",
		"Drafted message",
	} {
		if !strings.Contains(acceptPage, want) {
			t.Errorf("accepted-request item lacks %q:\n%s", want, acceptPage)
		}
	}

	// 4. Direct message answer: shows "Message (answer)", signal quote, and classification pill.
	answerPage := text(f.get(t, fmt.Sprintf("/approvals?item=%d", answerID)))
	for _, want := range []string{
		"Carlos Mendez",
		"LinkedIn · Message (answer)",
		"Question",
		"Sent you a message",
		"Rough ballpark, what does fixing the phone appointment page cost?",
		"Allows an answer message",
	} {
		if !strings.Contains(answerPage, want) {
			t.Errorf("answer item lacks %q:\n%s", want, answerPage)
		}
	}

	// Plain words check: no handle in code form or raw signal kind on any of the social pages.
	for _, p := range []string{commentPage, connectPage, acceptPage, answerPage} {
		for _, code := range []string{"in/maya-lin", "in/devon-brooks", "in/priya-nair", "in/carlos-mendez", "intent_post", "comment_reply", "connection_accepted"} {
			if strings.Contains(p, code) {
				t.Errorf("social approval page exposes code/handle %q:\n%s", code, p)
			}
		}
	}

	// Edit validates social rules (no link on comment, max 200 chars on connect) and saves without email footer.
	badEdit := readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", connectMsgID),
		url.Values{"body": {strings.Repeat("a", 205)}}))
	if !strings.Contains(text(badEdit), "limit for connect is 200") {
		t.Errorf("overlong connect edit did not report 200-char limit:\n%s", text(badEdit))
	}
	refusedApprove := readOK(t, f.postForm(t, itemPath(connectID, "approve"), nil))
	if !strings.Contains(text(refusedApprove), "Fix the problems") {
		t.Errorf("approve allowed an overlong connect note:\n%s", text(refusedApprove))
	}

	goodEdit := readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", commentMsgID),
		url.Values{"body": {"Rebuilding only the mobile booking step kept their existing scheduler untouched."}}))
	if !strings.Contains(text(goodEdit), "Saved. No problems found.") {
		t.Errorf("valid social edit did not save cleanly:\n%s", text(goodEdit))
	}
	editedMsg, err := f.messages.Get(t.Context(), commentMsgID)
	if err != nil {
		t.Fatalf("Get edited message: %v", err)
	}
	if strings.Contains(editedMsg.Body, "stop") || editedMsg.OriginalBody == "" {
		t.Errorf("edited social message = %+v; want no email footer and OriginalBody kept", editedMsg)
	}

	// Approve, Snooze, Reject all work on social items.
	readOK(t, f.postForm(t, itemPath(commentID, "approve"), nil))
	if it, ms := f.item(t, commentID); it.Status != "approved" || ms[0].Status != message.StatusApproved {
		t.Errorf("after Approve: item=%q msg=%q, want approved", it.Status, ms[0].Status)
	}
	readOK(t, f.postForm(t, itemPath(acceptID, "snooze"), url.Values{"for": {"1d"}}))
	if it, _ := f.item(t, acceptID); it.Status != "snoozed" {
		t.Errorf("after Snooze: item=%q, want snoozed", it.Status)
	}
	readOK(t, f.postForm(t, itemPath(answerID, "reject"), url.Values{"pick": {"wrong tone"}}))
	if it, ms := f.item(t, answerID); it.Status != "rejected" || ms[0].Status != message.StatusRejected {
		t.Errorf("after Reject: item=%q msg=%q, want rejected", it.Status, ms[0].Status)
	}
}

func TestSocialItemHasNoTrustWording(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Maya Lin", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/maya-lin",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/maya-lin", Published: true}},
	})
	item1, msg1 := f.addSocialItem(t, lead, signals.Signal{
		Kind: "intent_post", URL: "https://linkedin.example/posts/maya-1", ExternalID: "p-1",
		Text: "Looking for help fixing our clinic mobile booking screen.",
	}, "comment", "https://linkedin.example/posts/maya-1", "Rebuilding only the mobile screen in front of your scheduler works well.")
	item2, _ := f.addSocialItem(t, lead, signals.Signal{
		Kind: "connection_accepted", ExternalID: "acc-1",
	}, "message", "in/maya-lin", "Thanks for connecting, Maya.")

	pages := map[string]string{
		"GET /approvals":             f.get(t, "/approvals"),
		"GET /approvals?kind=social": f.get(t, "/approvals?kind=social"),
		"GET /approvals?item":        f.get(t, fmt.Sprintf("/approvals?item=%d", item1)),
		"POST edit": readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", msg1),
			url.Values{"body": {"Updated comment with no links."}})),
		"POST approve": readOK(t, f.postForm(t, itemPath(item1, "approve"), nil)),
		"POST reject":  readOK(t, f.postForm(t, itemPath(item2, "reject"), url.Values{"pick": {"not a fit"}})),
	}

	forbidden := []string{"trust", "review all", "review_all", "spot check", "spot_check", "without waiting", "auto_mode"}
	for name, raw := range pages {
		lower := strings.ToLower(text(raw))
		for _, word := range forbidden {
			if strings.Contains(lower, word) {
				t.Errorf("%s contains trust/auto wording %q:\n%s", name, word, text(raw))
			}
		}
	}
}

func TestApprovalEditUsesDraftingRules(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{
		Kind: "person", Name: "Maya Lin", City: "Austin", Country: "US", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/maya-lin",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/maya-lin", Published: true}},
	})
	cases := []struct {
		name, kind, action, to, edit, wantSubstr string
	}{
		{"comment over 600 chars", "intent_post", "comment", "https://linkedin.example/posts/1",
			strings.Repeat("a", 601), "body is 601 characters; the limit for comment is 600"},
		{"connect over 200 utf-16 units", "comment_reply", "connect", "in/maya-lin",
			strings.Repeat("a", 199) + "😀", "body is 201 characters; the limit for connect is 200"},
		{"message over 1000 chars", "connection_accepted", "message", "in/maya-lin",
			strings.Repeat("a", 1001), "body is 1001 characters; the limit for message is 1000"},
		{"html markup", "intent_post", "comment", "https://linkedin.example/posts/2",
			"We can <b>help</b> with your booking page.", "body contains markup; drafts must be plain text"},
		{"markdown bold", "connection_accepted", "message", "in/maya-lin",
			"Happy to share **two** quick notes.", "body contains markup; drafts must be plain text"},
		{"two paragraphs", "intent_post", "comment", "https://linkedin.example/posts/3",
			"First paragraph.\nSecond paragraph.", "body must be one paragraph with no line breaks or tabs"},
		{"non-booking link in message", "connection_accepted", "message", "in/maya-lin",
			"See https://other.example.org/work for details.", "body contains a disallowed link: https://other.example.org/work"},
		{"bare domain in message", "connection_accepted", "message", "in/maya-lin",
			"Have a look at other.example.org/work first.", "body contains a disallowed link: other.example.org/work"},
		{"booking link in comment", "intent_post", "comment", "https://linkedin.example/posts/4",
			"Pick a time at " + testProfile.BookingURL, "body contains a disallowed link: " + testProfile.BookingURL},
		{"unknown action refused", "connection_accepted", "post", "in/maya-lin",
			"Plain short text.", `unknown social action "post"`},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := drafting.ValidateSocial(c.edit, c.action, testProfile)
			if len(want) == 0 || !strings.Contains(strings.Join(want, "\n"), c.wantSubstr) {
				t.Fatalf("ValidateSocial(%q, %q) = %v, want %q", c.edit, c.action, want, c.wantSubstr)
			}
			itemID, msgID := f.addSocialItem(t, lead, signals.Signal{
				Kind: c.kind, URL: c.to, ExternalID: fmt.Sprintf("edit-rule-%d", i), Text: "Need help.",
			}, c.action, c.to, "Clean initial draft.")
			edited := text(readOK(t, f.postForm(t, fmt.Sprintf("/messages/%d/edit", msgID), url.Values{"body": {c.edit}})))
			for _, prob := range want {
				if !strings.Contains(edited, prob) {
					t.Errorf("edit response lacks drafting problem %q:\n%s", prob, edited)
				}
			}
			refused := text(readOK(t, f.postForm(t, itemPath(itemID, "approve"), nil)))
			if !strings.Contains(refused, "Fix the problems in the draft before approving.") {
				t.Errorf("approve did not refuse invalid edit:\n%s", refused)
			}
			if it, ms := f.item(t, itemID); it.Status != "pending" || ms[0].Status != message.StatusDraft {
				t.Errorf("status after refused approve: item=%q msg=%q, want pending/draft", it.Status, ms[0].Status)
			}
		})
	}
}
