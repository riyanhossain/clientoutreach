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

func TestFleetNeedsYouListsSuggestionsLast(t *testing.T) {
	stopped := live(4, "Stopped studio bot", func(s *fleetclient.Summary) {
		s.Strategy.Approved = true
		s.NeedsYou.Suggestions = 4
	})
	stopped.ContainerState = "exited"

	h := newHarness(t,
		live(1, "Web clients", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.NeedsYou.Replies = 2
			s.NeedsYou.Alerts = 1
			s.NeedsYou.Suggestions = 2
		}),
		live(2, "Invoicing app launch", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.NeedsYou.Approvals = 3
			s.NeedsYou.SpotChecks = 1
			s.NeedsYou.Alerts = 2
			s.NeedsYou.Suggestions = 1
		}),
		live(3, "Accounting firm leads", func(s *fleetclient.Summary) {
			s.Strategy.Approved = true
			s.NeedsYou.Suggestions = 0
		}),
		stopped,
	)

	needsPage := h.get(t, "/needs-you")

	for item, href := range map[string]string{
		"2 suggestions": "http://127.0.0.1:7801/suggestions",
		"1 suggestion":  "http://127.0.0.1:7802/suggestions",
	} {
		i := strings.Index(needsPage, item)
		if i < 0 {
			t.Fatalf("Needs you lacks %q:\n%s", item, needsPage)
		}
		link := needsPage[strings.LastIndex(needsPage[:i], "<a "):i]
		if !strings.Contains(link, `href="`+href+`"`) {
			t.Errorf("%q links as %s, want %s", item, link, href)
		}
	}
	for _, unwanted := range []string{"0 suggestions", "4 suggestions"} {
		if strings.Contains(needsPage, unwanted) {
			t.Errorf("Needs you lists %q:\n%s", unwanted, needsPage)
		}
	}

	firstSuggestion := strings.Index(needsPage, "2 suggestions")
	secondSuggestion := strings.Index(needsPage, "1 suggestion")
	for _, urgent := range []string{
		"Stopped studio bot is stopped",
		"2 replies to answer",
		"3 sequences to approve",
		"1 spot check",
		"1 alert unread",
		"2 alerts unread",
	} {
		u := strings.Index(needsPage, urgent)
		if u < 0 || u >= firstSuggestion {
			t.Errorf("%q (at %d) should appear before '2 suggestions' (at %d):\n%s", urgent, u, firstSuggestion, needsPage)
		}
	}
	if secondSuggestion <= firstSuggestion {
		t.Errorf("'1 suggestion' (at %d) should appear after '2 suggestions' (at %d):\n%s", secondSuggestion, firstSuggestion, needsPage)
	}

	fleetPage := h.get(t, "/")
	stoppedRow := rowOf(t, fleetPage, "Stopped studio bot</a>")
	if strings.Count(stoppedRow, "–") < 9 || strings.Contains(stoppedRow, ">4<") || strings.Contains(stoppedRow, "suggestions") {
		t.Errorf("stopped bot row should show dashes, never an old count:\n%s", stoppedRow)
	}

	t.Run("shown last on the Fleet screen card too", func(t *testing.T) {
		h := newHarness(t,
			live(1, "Web clients", func(s *fleetclient.Summary) {
				s.Strategy.Approved = true
				s.NeedsYou.Suggestions = 2
			}),
			live(2, "Invoicing app launch", func(s *fleetclient.Summary) {
				s.Strategy.Approved = true
				s.NeedsYou.Approvals = 1
				s.NeedsYou.Alerts = 1
			}),
		)
		page := h.get(t, "/")
		approvalsIdx := strings.Index(page, "1 sequence to approve")
		alertsIdx := strings.Index(page, "1 alert unread")
		suggestionsIdx := strings.Index(page, "2 suggestions")
		if !(approvalsIdx >= 0 && approvalsIdx < alertsIdx && alertsIdx < suggestionsIdx) {
			t.Fatalf("Fleet Needs you order wrong: approvals=%d alerts=%d suggestions=%d\n%s",
				approvalsIdx, alertsIdx, suggestionsIdx, page)
		}
		link := page[strings.LastIndex(page[:suggestionsIdx], "<a "):suggestionsIdx]
		if !strings.Contains(link, `href="http://127.0.0.1:7801/suggestions"`) {
			t.Errorf("Fleet card '2 suggestions' links as %s, want http://127.0.0.1:7801/suggestions", link)
		}
	})
}
