package web_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

func TestAddThreeMailboxes(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	gmail := f.mail.AddMailbox("hello@example.com", "hello@example.com", "gmail-app-password")
	other := f.mail.AddMailbox("sam@example.org", "sam@example.org", "other-password")
	own := f.mail.AddMailbox("team@example.net", "team@example.net", "own-password")

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", addForm("own_server", own))))
	if !strings.Contains(page, "Set up your mail server first") || len(f.mailboxes(t)) != 0 {
		t.Fatalf("an own_server mailbox was not refused before the mail server is set:\n%s", page)
	}
	server := url.Values{"host": {"mail.example.net"}, "ipv4": {"203.0.113.25"}}
	redirectTo(t, f.postForm(t, "/settings/connections/server", server))

	for _, add := range []url.Values{addForm("gmail", gmail), addForm("other", other), addForm("own_server", own)} {
		if got := redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", add)); got != "/settings/connections" {
			t.Fatalf("adding %s: redirect to %q", add.Get("address"), got)
		}
	}

	got := f.mailboxes(t)
	want := []struct {
		way, address string
		capPerDay    int
	}{{"gmail", gmail.Address, 20}, {"other", other.Address, 20}, {"own_server", own.Address, 30}}
	if len(got) != len(want) {
		t.Fatalf("pool = %+v, want 3 mailboxes", got)
	}
	for i, w := range want {
		if got[i].Way != w.way || got[i].Address != w.address || got[i].CapPerDay != w.capPerDay {
			t.Errorf("mailbox %d = %+v, want %s at %s capped at %d", i+1, got[i], w.way, w.address, w.capPerDay)
		}
		if !f.secrets.Has(secrets.Name("mailbox:" + w.address)) {
			t.Errorf("no password is kept for %s", w.address)
		}
	}
	page = f.get(t, "/settings/connections")
	for address, wantRow := range map[string]string{gmail.Address: "Gmail or Google Workspace",
		other.Address: "Any other mailbox", own.Address: "Not ready"} {
		if row := element(t, page, "tr", address); !strings.Contains(row, wantRow) {
			t.Errorf("row %q lacks %q", row, wantRow)
		}
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("adding mailboxes sent %d messages, want none", n)
	}
}

func TestResumeIsTheOnlyWayOut(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	m := f.mail.AddMailbox("hello@example.com", "hello@example.com", "right-password")
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", addForm("other", m)))
	if err := f.pool.Pause(t.Context(), 1, "login_rejected"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	row := element(t, f.get(t, "/settings/connections"), "tr", m.Address)
	if !strings.Contains(row, "Paused") || !strings.Contains(row, "Resume") {
		t.Fatalf("row = %q, want it paused with a Resume button", row)
	}
	// The runbook's way back from a refused login: a new password and a
	// sign-in test. Neither, nor a look at the page, lifts the pause.
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", addForm("other", m)))
	okBody(t, f.postForm(t, "/settings/connections/mailboxes/1/test", nil))
	f.get(t, "/settings/connections")
	if got, _ := f.pool.Get(t.Context(), 1); got.Status != "paused" {
		t.Fatalf("status = %q after a new password and a test, want still paused", got.Status)
	}

	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes/1/resume", nil))

	if got, _ := f.pool.Get(t.Context(), 1); got.Status != "ok" {
		t.Errorf("status = %q after Resume, want ok", got.Status)
	}
	if row := element(t, f.get(t, "/settings/connections"), "tr", m.Address); strings.Contains(row, "Resume") {
		t.Errorf("row = %q, want no Resume button once it sends again", row)
	}
	resumed := 0
	for _, a := range f.actions(t) {
		if a.Type == actionlog.MailboxResumed {
			resumed++
		}
	}
	if resumed != 1 {
		t.Errorf("%d mailbox.resumed actions, want 1", resumed)
	}
}

func TestPageNeverContainsASecret(t *testing.T) {
	file := fileSecrets("outreach@example.com")
	file.IMAPAddr, file.SMTPAddr = closedAddr(t), closedAddr(t)
	f := newConnFixture(t, file)
	f.setSecret(t, "model_key", knownKey)
	f.setMailServer(t)
	own := f.mail.AddMailbox("team@example.net", "team@example.net", knownPassword)
	wrong := addForm("other", f.mail.AddMailbox("sam@example.org", "sam@example.org", "other-password"))
	wrong.Set("password", knownPassword) // refused: it is another mailbox's

	var pages []string
	keep := func(body string) { pages = append(pages, body, f.get(t, "/settings/connections")) }
	keep(readAll(t, f.postForm(t, "/settings/connections/mailboxes", addForm("own_server", own))))
	keep(readAll(t, f.postForm(t, "/settings/connections/mailboxes", wrong)))
	keep(readAll(t, f.postForm(t, "/settings/connections/mailboxes/1/test", nil))) // the file's password
	keep(readAll(t, f.postForm(t, "/settings/connections/mailboxes/2/test", nil)))
	keep(readAll(t, f.postForm(t, "/settings/connections/domains/example.net/check", url.Values{"dkim_selector": {"mail"}})))

	for i, page := range pages {
		if found := leaks(page); len(found) > 0 {
			t.Errorf("page %d shows %v", i, found)
		}
	}
	if !strings.Contains(pages[1], own.Address) || !strings.Contains(pages[1], "example.net") {
		t.Error("the page does not show the mailbox and its domain, so the check proves little")
	}
}
