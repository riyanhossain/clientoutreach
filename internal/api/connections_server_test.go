package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ownServerDomain is the domain of the own-server mailbox addOwnServer adds.
const ownServerDomain = "mail-a.example.com"

// addOwnServer gives agent id a mail server and one mailbox on it, at the
// fake servers, whose domain's records were checked and passed.
func (f *channelsFixture) addOwnServer(id string) {
	f.t.Helper()
	f.set(id, "mail_server", settings.MailServer{Host: "mail.example.net", IPv4: "203.0.113.25"})
	m := f.mail.AddMailbox("owner@"+ownServerDomain, "owner@"+ownServerDomain, knownPassword)
	body := with(mailboxBody(m, knownPassword), "way", "own_server")
	if res := f.post(id, "/connections/mailboxes", body); !res.OK {
		f.t.Fatalf("adding an own-server mailbox: %+v", res)
	}
	_, err := f.svc(id).DB.ExecContext(f.t.Context(), `INSERT INTO mail_domains
		(domain, dkim_selector, checked_at, dns_ok, result_json) VALUES (?, 'mail', ?, 1, '{"Checks":[]}')`,
		ownServerDomain, store.Ms(t0))
	if err != nil {
		f.t.Fatalf("storing the domain's checks: %v", err)
	}
}

func TestSaveMailServerRefusesWhatItCannotUse(t *testing.T) {
	f := newChannelsFixture(t)
	if res := f.post(f.a, "/connections/server", map[string]any{"host": "mail", "ipv4": "203.0.113.25"}); res.OK ||
		!strings.HasPrefix(res.Lines[0], "Enter the mail server's name") {
		t.Errorf("a one-label name = %+v, want refused", res)
	}
	if res := f.post(f.a, "/connections/server", map[string]any{"host": " Mail.Example.NET ", "ipv4": "203.0.113.25"}); !res.OK {
		t.Errorf("a valid server = %+v", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if v.Server != (mailServer{Host: "mail.example.net", IPv4: "203.0.113.25", Ceiling: 20}) {
		t.Errorf("server = %+v", v.Server)
	}
}

func TestOwnServerMailboxNeedsTheServerFirst(t *testing.T) {
	f := newChannelsFixture(t)
	m := f.mail.AddMailbox("owner@"+ownServerDomain, "owner@"+ownServerDomain, knownPassword)
	res := f.post(f.a, "/connections/mailboxes", with(mailboxBody(m, knownPassword), "way", "own_server"))
	if res.OK || !strings.HasPrefix(res.Lines[0], "Set up your mail server first") {
		t.Errorf("an own-server mailbox with no server = %+v, want refused", res)
	}
}

func TestDomainChecksQueueTheLookUp(t *testing.T) {
	f := newChannelsFixture(t)
	f.addOwnServer(f.a)
	if res := f.post(f.a, "/connections/domains/"+ownServerDomain+"/check", map[string]any{"dkim_selector": " "}); res.OK {
		t.Errorf("a check with no selector = %+v, want refused", res)
	}
	if res := f.post(f.a, "/connections/domains/"+ownServerDomain+"/check", map[string]any{"dkim_selector": "mail"}); !res.OK {
		t.Errorf("a check = %+v", res)
	}
	var queued int
	if err := f.svc(f.a).DB.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM jobs WHERE kind = 'mailbox.preflight'`).Scan(&queued); err != nil || queued != 1 {
		t.Errorf("queued preflights = %d, %v; want 1", queued, err)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if len(v.Domains) != 1 || !v.Domains[0].Checked || v.Domains[0].State != "Not ready" {
		t.Errorf("domains = %+v", v.Domains)
	}
	for _, path := range []string{"/connections/domains/other.example.com/check", "/connections/domains/example.com/arrived"} {
		if rec := f.do(http.MethodPost, f.a, path, map[string]any{"dkim_selector": "mail"}); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestDomainTestGoesOnlyToAnAddressTheOwnerTyped(t *testing.T) {
	f := newChannelsFixture(t)
	f.addOwnServer(f.a)
	path := "/connections/domains/" + ownServerDomain
	if res := f.post(f.a, path+"/arrived", nil); res.OK || res.Lines[0] != "Send a test message before confirming it arrived." {
		t.Errorf("It arrived before a test = %+v, want refused", res)
	}
	for _, to := range []string{"", "Owner <me@example.org>", "not an address"} {
		if res := f.post(f.a, path+"/test", map[string]any{"to": to}); res.OK || !strings.HasPrefix(res.Lines[0], "Type an address of your own") {
			t.Errorf("a test to %q = %+v, want refused", to, res)
		}
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("%d messages went out, want none", n)
	}
	if err := f.svc(f.a).Pool.RecordTestSent(t.Context(), ownServerDomain); err != nil {
		t.Fatalf("noting a test sent: %v", err)
	}
	if res := f.post(f.a, path+"/arrived", nil); !res.OK {
		t.Errorf("It arrived = %+v", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if d := v.Domains[0]; !d.Arrived || d.State != "Ready" || d.Tone != "positive" {
		t.Errorf("domain after the test arrived = %+v, want ready", d)
	}
}

func TestMailServerPanelShowsTodaysCount(t *testing.T) {
	f := newChannelsFixture(t)
	f.addOwnServer(f.a)
	var own int64
	if err := f.svc(f.a).DB.QueryRowContext(t.Context(), `SELECT id FROM mailboxes WHERE way = 'own_server'`).Scan(&own); err != nil {
		t.Fatalf("finding the own-server mailbox: %v", err)
	}
	for i, s := range []struct {
		intent time.Time
		failed any
	}{
		{t0.Add(-time.Hour), nil},
		{t0.Add(-2 * time.Hour), nil},
		{t0.Add(-time.Hour), store.Ms(t0.Add(-time.Hour))}, // failed: it did not go out
		{t0.Add(-24 * time.Hour), nil},                     // yesterday
	} {
		ledgerID, _ := f.unresolvedSend(f.a, i)
		_, err := f.svc(f.a).DB.ExecContext(t.Context(), `UPDATE send_ledger SET mailbox_id = ?, intent_at = ?,
			failed_at = ? WHERE id = ?`, own, store.Ms(s.intent), s.failed, ledgerID)
		if err != nil {
			t.Fatalf("moving send %d to the own-server mailbox: %v", ledgerID, err)
		}
	}

	var v connectionsView
	f.get(f.a, "/connections", &v)

	if v.Server.SentToday != 2 || v.Server.Ceiling != 20 {
		t.Errorf("server = %+v, want 2 of today's 20 sent", v.Server)
	}
}
