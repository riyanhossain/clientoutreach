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
