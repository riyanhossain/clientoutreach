package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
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
	if f.mailboxSetting(t) != (settings.Mailbox{}) || f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) {
		t.Error("a test saved something")
	}
}

func TestSaveMailboxStoresPasswordAndMailbox(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	c := f.mail.Config

	if got := redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(c.AppPassword))); got != "/settings/connections" {
		t.Errorf("redirect to %q, want /settings/connections", got)
	}

	if v, _ := f.secrets.Get(secrets.Name("mailbox:" + c.Address)); v != c.AppPassword {
		t.Error("the password was not stored under the mailbox's address")
	}
	want := settings.Mailbox{Way: "other", Address: c.Address, Login: c.Login, IMAPAddr: c.IMAPAddr, SMTPAddr: c.SMTPAddr}
	if got := f.mailboxSetting(t); got != want {
		t.Errorf("mailbox = %+v, want %+v", got, want)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
	row := text(element(t, f.get(t, "/settings/connections"), "tr", c.Address))
	if !strings.Contains(row, "Another mailbox") {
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
		t.Errorf("mailbox 2: status %d, want 404 while a bot has one mailbox", resp.StatusCode)
	}
}

func TestMailboxWithNewServersNeedsThePasswordAgain(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(f.mail.Config.AppPassword)))
	saved := f.mailboxSetting(t)
	evil, connections := hangUp(t)
	form := f.mailboxForm("")
	form.Set("imap_addr", evil)

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(page, "Enter the password") {
		t.Errorf("page does not ask for the password again:\n%s", page)
	}
	if connections() != 0 || f.mailboxSetting(t) != saved {
		t.Error("the kept password was tried on, or saved with, a new server")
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

func TestOwnMailServerOptionIsShownButNotSelectable(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	page := f.get(t, "/settings/connections")

	if !strings.Contains(page, "Your own mail server") {
		t.Fatal("the page does not show the own mail server option")
	}
	at := strings.Index(page, `value="own_server"`)
	if at < 0 {
		t.Fatal("the own mail server option has no input")
	}
	input := page[strings.LastIndex(page[:at], "<input"):]
	input = input[:strings.Index(input, ">")]
	if !strings.Contains(input, "disabled") {
		t.Errorf("the own mail server option is selectable: %s>", input)
	}

	form := f.mailboxForm(f.mail.Config.AppPassword)
	form.Set("way", "own_server")
	body := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(body, "later release") {
		t.Errorf("posting own_server was not refused in plain words:\n%s", body)
	}
	if f.mailboxSetting(t) != (settings.Mailbox{}) {
		t.Error("own_server was saved")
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
	t.Run("from the secrets file, Gmail", func(t *testing.T) {
		file := fileSecrets("outreach@example.com")
		file.IMAPAddr = "imap.gmail.com:993"
		f := newConnFixture(t, file)

		row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com"))

		if !strings.Contains(row, "Gmail") || !strings.Contains(row, "Off") {
			t.Errorf("row = %q, want Gmail, off until turned on under Channels", row)
		}
	})
	t.Run("without its password", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		m := settings.Mailbox{Way: "other", Address: "outreach@example.com", Login: "outreach@example.com",
			IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"}
		if err := f.settings.Set(t.Context(), "mailbox", m); err != nil {
			t.Fatalf("setting mailbox: %v", err)
		}

		page := f.get(t, "/settings/connections")

		if row := text(element(t, page, "tr", m.Address)); !strings.Contains(row, "Needs its password") {
			t.Errorf("row = %q, want it to need its password", row)
		}
		if !strings.Contains(text(page), "Nothing is connected yet") {
			t.Errorf("summary counts a mailbox without a password:\n%s", text(page))
		}
	})
	t.Run("stopped", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.guard.StopChannel(t.Context(), "email", "bounces"); err != nil {
			t.Fatalf("stopping email: %v", err)
		}

		if row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com")); !strings.Contains(row, "Stopped") {
			t.Errorf("row = %q, want stopped", row)
		}
	})
	t.Run("sending", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
			t.Fatalf("turning email on: %v", err)
		}

		page := text(f.get(t, "/settings/connections"))

		if row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com")); !strings.Contains(row, "Ramping up") &&
			!strings.Contains(row, "Sending") {
			t.Errorf("row = %q, want sending or ramping up", row)
		}
		if !strings.Contains(page, "The model and 1 mailbox are connected") || !strings.Contains(page, "new emails today") {
			t.Errorf("summary = %q, want both connected and today's cap", page)
		}
	})
}
