package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestMailboxTestSendsNoMessage(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(f.mail.Config.AppPassword)
	form.Set("test", "1")

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(page, "Nothing was sent") {
		t.Errorf("page does not report a passing test:\n%s", page)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("the fake SMTP server received %d messages, want none", n)
	}
	if len(f.mailboxes(t)) != 0 || f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) {
		t.Error("a test saved something")
	}
}

func TestSaveMailboxStoresPasswordAndAddsItToThePool(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	c := f.mail.Config

	if got := redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(c.AppPassword))); got != "/settings/connections" {
		t.Errorf("redirect to %q, want /settings/connections", got)
	}

	if v, _ := f.secrets.Get(secrets.Name("mailbox:" + c.Address)); v != c.AppPassword {
		t.Error("the password was not stored under the mailbox's address")
	}
	got := f.mailboxes(t)
	if len(got) != 1 || got[0].Way != "other" || got[0].Address != c.Address || got[0].Login != c.Login ||
		got[0].IMAPAddr != c.IMAPAddr || got[0].SMTPAddr != c.SMTPAddr {
		t.Errorf("pool = %+v, want the one mailbox typed", got)
	}
	var old settings.Mailbox
	if err := f.settings.Get(t.Context(), "mailbox", &old); err != nil || old != (settings.Mailbox{}) {
		t.Errorf("the old mailbox setting = %+v, %v; want it left empty: the pool holds mailboxes now", old, err)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
	row := text(element(t, f.get(t, "/settings/connections"), "tr", c.Address))
	if !strings.Contains(row, "Any other mailbox") {
		t.Errorf("mailbox row = %q, want its way", row)
	}
}

func TestSavedMailboxTestUsesTheKeptPassword(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(f.mail.Config.AppPassword)))

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes/1/test", nil)))

	if !strings.Contains(page, "Nothing was sent") {
		t.Errorf("page does not report a passing test:\n%s", page)
	}
	if resp := f.postForm(t, "/settings/connections/mailboxes/2/test", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("mailbox 2: status %d, want 404: the pool has no mailbox 2", resp.StatusCode)
	}
}

func TestMailboxInThePoolNeverMovesToNewServers(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(f.mail.Config.AppPassword)))
	saved := f.mailboxes(t)
	evil, connections := hangUp(t)

	for _, password := range []string{"", knownPassword} {
		form := f.mailboxForm(password)
		form.Set("imap_addr", evil)

		page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

		if !strings.Contains(page, "Only its password can be replaced") {
			t.Errorf("password %q: page does not refuse the new servers:\n%s", password, page)
		}
	}
	if connections() != 0 || len(f.mailboxes(t)) != 1 || f.mailboxes(t)[0] != saved[0] {
		t.Error("a password was tried on, or the mailbox saved with, a new server")
	}
}

func TestMailboxFormNeedsAPasswordWhenNoneIsKept(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(""))))

	if !strings.Contains(page, "Enter the password") {
		t.Errorf("page does not ask for the password:\n%s", page)
	}
}

func TestGmailRefusalExplainsAppPasswords(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(knownPassword)
	form.Set("way", "gmail")
	form.Del("login") // Gmail signs in with the address itself

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(page, "app password") || !strings.Contains(page, "2-Step Verification") {
		t.Errorf("page does not explain app passwords:\n%s", page)
	}
}

func TestUnreachableMailboxSaysSoWithoutThePassword(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(knownPassword)
	form.Set("smtp_addr", closedAddr(t))
	form.Set("password", f.mail.Config.AppPassword) // IMAP signs in; SMTP cannot be reached

	page := okBody(t, f.postForm(t, "/settings/connections/mailboxes", form))

	if !strings.Contains(text(page), "Could not connect") || !strings.Contains(text(page), "SMTP") {
		t.Errorf("page does not say the SMTP server could not be reached:\n%s", text(page))
	}
	if strings.Contains(page, f.mail.Config.AppPassword) {
		t.Error("the page carries the password")
	}
}

func TestMailboxRowShowsItsState(t *testing.T) {
	t.Run("from the secrets file, Gmail, with email off", func(t *testing.T) {
		file := fileSecrets("outreach@example.com")
		file.IMAPAddr = "imap.gmail.com:993"
		f := newConnFixture(t, file)

		page := f.get(t, "/settings/connections")

		if row := text(element(t, page, "tr", "outreach@example.com")); !strings.Contains(row, "Gmail") {
			t.Errorf("row = %q, want Gmail", row)
		}
		if !strings.Contains(text(page), "Email is off") {
			t.Errorf("the page does not say email is off until turned on under Channels:\n%s", text(page))
		}
	})
	t.Run("without its password", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		_, err := f.pool.Add(t.Context(), pool.Mailbox{Way: "other", Address: "outreach@example.com",
			Login: "outreach@example.com", IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"})
		if err != nil {
			t.Fatalf("adding the mailbox: %v", err)
		}

		page := f.get(t, "/settings/connections")

		if row := text(element(t, page, "tr", "outreach@example.com")); !strings.Contains(row, "Needs its password") {
			t.Errorf("row = %q, want it to need its password", row)
		}
		if !strings.Contains(text(page), "Nothing is connected yet") {
			t.Errorf("summary counts a mailbox without a password:\n%s", text(page))
		}
	})
	t.Run("paused", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.pool.Pause(t.Context(), 1, "bounces"); err != nil {
			t.Fatalf("pausing: %v", err)
		}

		row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com"))

		if !strings.Contains(row, "Paused") || !strings.Contains(row, "bounced") {
			t.Errorf("row = %q, want paused, saying why", row)
		}
	})
	t.Run("ramping", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
			t.Fatalf("turning email on: %v", err)
		}

		page := f.get(t, "/settings/connections")

		if row := text(element(t, page, "tr", "outreach@example.com")); !strings.Contains(row, "Ramping") ||
			!strings.Contains(row, "0 of 5") || !strings.Contains(row, "Ramp starts at first send") {
			t.Errorf("row = %q, want ramping, 0 of 5 sent, its ramp not started", row)
		}
		if !strings.Contains(text(page), "The model and 1 mailbox are connected") || !strings.Contains(page, "new emails today") {
			t.Errorf("summary = %q, want both connected and today's cap", text(page))
		}
	})
}
