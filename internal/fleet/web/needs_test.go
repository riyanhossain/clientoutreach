package web_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestNeedsYouListsSpotChecksAndPausedMailboxes(t *testing.T) {
	h := newHarness(t, live(1, "Web clients", func(s *fleetclient.Summary) {
		s.NeedsYou.SpotChecks = 3
		s.Senders.Paused = 2
	}), live(2, "Invoicing app launch", func(s *fleetclient.Summary) { s.Senders.Paused = 1 }))

	page := h.get(t, "/needs-you")

	for item, href := range map[string]string{
		"3 spot checks":      "http://127.0.0.1:7801/approvals",
		"2 mailboxes paused": "http://127.0.0.1:7801/settings/connections",
		"1 mailbox paused":   "http://127.0.0.1:7802/settings/connections",
	} {
		i := strings.Index(page, item)
		if i < 0 {
			t.Fatalf("Needs you lacks %q:\n%s", item, page)
		}
		// Each item is one link: <a href="…"><span><b>item</b>…
		link := page[strings.LastIndex(page[:i], "<a "):i]
		if !strings.Contains(link, `href="`+href+`"`) {
			t.Errorf("%q links as %s, want %s", item, link, href)
		}
	}
}

func TestNeedsYouListsStrategyToApprove(t *testing.T) {
	h := newHarness(t,
		live(1, "Clients for the pet clinic", func(s *fleetclient.Summary) {
			s.Strategy.Waiting = 2
		}),
		live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.Strategy.Waiting = 0
		}),
	)

	fleetPage := h.get(t, "/")
	needsPage := h.get(t, "/needs-you")

	for name, page := range map[string]string{"Fleet": fleetPage, "Needs you": needsPage} {
		if n := strings.Count(page, "Strategy to approve"); n != 1 {
			t.Fatalf("%s has %d Strategy to approve items, want 1:\n%s", name, n, page)
		}
		i := strings.Index(page, "Strategy to approve")
		link := page[strings.LastIndex(page[:i], "<a "):i]
		if !strings.Contains(link, `href="http://127.0.0.1:7801/strategy"`) {
			t.Errorf("%s Strategy to approve links as %s, want http://127.0.0.1:7801/strategy", name, link)
		}
	}

	petRow := rowOf(t, fleetPage, "Clients for the pet clinic</a>")
	if !strings.Contains(petRow, `<td class="num"><b style="font-weight:500">1</b></td>`) {
		t.Errorf("row with 2 waiting proposals should count 1 in Needs you:\n%s", petRow)
	}
	acctRow := rowOf(t, fleetPage, "Accounting firm leads</a>")
	if !strings.Contains(acctRow, `<td class="num"><span class="muted">0</span></td>`) {
		t.Errorf("row with 0 waiting proposals should count 0 in Needs you:\n%s", acctRow)
	}
}

func TestNeedsYouListsPostsToApprove(t *testing.T) {
	h := newHarness(t,
		live(1, "Web clients, Austin", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.NeedsYou.Replies = 2
			s.NeedsYou.Posts = 5
			s.NeedsYou.Alerts = 1
		}),
		live(2, "Invoicing app launch", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.NeedsYou.Posts = 1
		}),
		live(3, "Accounting firm leads", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
		}),
	)

	fleetPage := h.get(t, "/")
	needsPage := h.get(t, "/needs-you")

	for name, page := range map[string]string{"Fleet": fleetPage, "Needs you": needsPage} {
		for item, href := range map[string]string{
			"5 posts to approve": "http://127.0.0.1:7801/posts",
			"1 post to approve":  "http://127.0.0.1:7802/posts",
		} {
			i := strings.Index(page, item)
			if i < 0 {
				t.Fatalf("%s lacks %q:\n%s", name, item, page)
			}
			link := page[strings.LastIndex(page[:i], "<a "):i]
			if !strings.Contains(link, `href="`+href+`"`) {
				t.Errorf("%s %q links as %s, want %s", name, item, link, href)
			}
		}
		if strings.Contains(page, "0 posts to approve") {
			t.Errorf("%s lists 0 posts to approve:\n%s", name, page)
		}
	}

	repliesIdx := strings.Index(needsPage, "2 replies to answer")
	postsIdx := strings.Index(needsPage, "5 posts to approve")
	alertsIdx := strings.Index(needsPage, "1 alert unread")
	if !(repliesIdx >= 0 && repliesIdx < postsIdx && postsIdx < alertsIdx) {
		t.Errorf("Needs you order wrong: replies=%d posts=%d alerts=%d\n%s", repliesIdx, postsIdx, alertsIdx, needsPage)
	}

	appRow := rowOf(t, fleetPage, "Invoicing app launch</a>")
	if !strings.Contains(appRow, `<td class="num"><b style="font-weight:500">1</b></td>`) {
		t.Errorf("row with 1 post to approve should show Needs you = 1:\n%s", appRow)
	}
	botPage := h.get(t, "/bots/2")
	if !strings.Contains(botPage, "1 post to approve") {
		t.Errorf("bot 2's page lacks '1 post to approve':\n%s", botPage)
	}
}
