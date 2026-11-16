package web_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestInboxPinsInterestedAndFiltersByClass(t *testing.T) {
	f := newApprovalsFixture(t)
	harbour := f.addLead(t, leads.NewLead{Name: "Harbour Dental", Website: "https://harbour.example.com"})
	f.addReply(t, harbour, "<r1@example.com>", "interested", "Asks for a call on Friday", "Call me.")
	pendingID, _ := f.addReplyItem(t, harbour, "<r1@example.com>", "Friday works.")

	f.clk.Advance(time.Hour)
	mesa := f.addLead(t, leads.NewLead{Name: "Mesa Landscaping", Website: "https://mesa.example.com"})
	f.addReply(t, mesa, "<r2@example.com>", "question", "Asks what a rebuild costs", "How much?")
	answeredID, _ := f.addReplyItem(t, mesa, "<r2@example.com>", "It depends.")
	if err := f.approvals.Approve(t.Context(), answeredID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	f.clk.Advance(time.Hour)
	tide := f.addLead(t, leads.NewLead{Name: "Tidewater Auto", Website: "https://tide.example.com"})
	f.addReply(t, tide, "<r3@example.com>", "not_now", "Busy until the new year", "Not now.")

	page := f.get(t, "/inbox")
	h, ti, m := strings.Index(page, "Harbour Dental"), strings.Index(page, "Tidewater Auto"), strings.Index(page, "Mesa Landscaping")
	if h < 0 || ti < 0 || m < 0 || h > ti || ti > m {
		t.Errorf("order: Harbour %d, Tidewater %d, Mesa %d; want the pending interested reply pinned, then newest first", h, ti, m)
	}
	if !strings.Contains(page, `<span>Inbox</span><span class="count">1</span>`) {
		t.Error("the sidebar does not count the 1 reply waiting for an answer")
	}
	for _, want := range []string{"Asks for a call on Friday", "Busy until the new year", "Not now", "13:42"} {
		if !strings.Contains(page, want) {
			t.Errorf("inbox is missing %q", want)
		}
	}
	if got := links(t, page, leadPath(harbour.ID)); !strings.Contains(got, "Harbour Dental") {
		t.Errorf("lead link text = %q", got)
	}
	if !strings.Contains(page, fmt.Sprintf(`href="/approvals?item=%d"`, pendingID)) {
		t.Error("no link to the drafted answer that is waiting")
	}
	if strings.Contains(page, fmt.Sprintf("/approvals?item=%d", answeredID)) {
		t.Error("links to a reply that was already decided")
	}

	filtered := f.get(t, "/inbox?class=not_now")
	if !strings.Contains(filtered, "Tidewater Auto") || strings.Contains(filtered, "Harbour Dental") ||
		strings.Contains(filtered, "Mesa Landscaping") {
		t.Errorf("class filter not_now shows other classes:\n%s", filtered)
	}
}

func TestReplyBodyIsEscaped(t *testing.T) {
	f := newApprovalsFixture(t)
	lead := f.addLead(t, leads.NewLead{Name: "Harbour Dental", Website: "https://harbour.example.com"})
	attack := `<script>alert("x")</script><img src=x onerror=alert(1)>`
	f.addReply(t, lead, "<r1@example.com>", "interested", "Summary "+attack, "Hello "+attack)
	itemID, _ := f.addReplyItem(t, lead, "<r1@example.com>", "Thanks.")

	for _, path := range []string{"/inbox", fmt.Sprintf("/approvals?item=%d", itemID)} {
		page := f.get(t, path)
		if strings.Contains(page, "<script>alert") || strings.Contains(page, "<img src=x") {
			t.Errorf("%s contains the reply's markup unescaped", path)
		}
		if !strings.Contains(page, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;") {
			t.Errorf("%s does not show the reply's text escaped", path)
		}
	}
}
