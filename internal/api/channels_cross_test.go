package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

// TestEveryRouteStaysInsideItsAgent gives agent A something behind every
// route of the slice, then calls each route with agent B's ID and A's
// mailbox, send and domain: A's screens read the same afterwards, and no
// answer to B names A's data (R8-1).
func TestEveryRouteStaysInsideItsAgent(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "studio@example.com")
	f.addOwnServer(f.a)
	ledgerID, _ := f.unresolvedSend(f.a, 0)
	f.postsOnLinkedIn(f.a, knownToken)
	if res := f.post(f.a, "/connections/model", modelBody(f.provider, knownKey)); !res.OK {
		t.Fatalf("saving A's model: %+v", res)
	}

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/channels", f.a, f.b, "Example Dental 0")
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/connections", f.a, f.b, "studio@example.com")

	screens := func() string {
		return f.do(http.MethodGet, f.a, "/channels", nil).Body.String() +
			f.do(http.MethodGet, f.a, "/connections", nil).Body.String()
	}
	before := screens()
	domain := "/connections/domains/" + ownServerDomain
	posts := []struct {
		path string
		body any
	}{
		{"/channels/email/test", nil},
		{"/channels/email/resume", nil},
		{"/channels/linkedin/resume", nil},
		{fmt.Sprintf("/channels/unresolved/%d/sent", ledgerID), nil},
		{fmt.Sprintf("/channels/unresolved/%d/not-sent", ledgerID), nil},
		{"/connections/model", modelBody(newFakeProvider(t), "")},
		{"/connections/model/test", modelBody(f.provider, "")},
		{"/connections/mailboxes", map[string]any{"way": "other", "address": "studio@example.com",
			"login": "studio@example.com", "imap_addr": f.mail.Config.IMAPAddr, "smtp_addr": f.mail.Config.SMTPAddr}},
		{"/connections/mailboxes/1/test", nil},
		{"/connections/mailboxes/1/resume", nil},
		{"/connections/mailboxes/1/remove", nil},
		{"/connections/server", map[string]any{"host": "mail.example.org", "ipv4": "198.51.100.7"}},
		{domain + "/check", map[string]any{"dkim_selector": "other"}},
		{domain + "/test", map[string]any{"to": "me@example.org"}},
		{domain + "/arrived", nil},
		{"/connections/publishing/test", map[string]any{}},
		{"/connections/publishing", map[string]any{"posts_per_week": 2}},
	}
	for _, p := range posts {
		rec := f.do(http.MethodPost, f.b, p.path, p.body)
		if rec.Code >= 500 {
			t.Errorf("POST %s as B = %d %s", p.path, rec.Code, rec.Body)
		}
		for _, marker := range []string{"studio@example.com", "Example Dental", ownServerDomain, knownKey} {
			if strings.Contains(rec.Body.String(), marker) {
				t.Errorf("POST %s as B answers A's %q: %s", p.path, marker, rec.Body)
			}
		}
	}
	if after := screens(); after != before {
		t.Errorf("A's screens changed after B's requests:\nbefore %s\nafter  %s", before, after)
	}
}
