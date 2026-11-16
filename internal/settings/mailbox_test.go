package settings_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func gmailBox() settings.Mailbox {
	return settings.Mailbox{Way: "gmail", Address: "outreach@example.com", Login: "owner@example.com",
		IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"}
}

func TestMailboxValidateAcceptsGmailAndAnotherMailbox(t *testing.T) {
	other := gmailBox()
	other.Way, other.IMAPAddr, other.SMTPAddr = "other", "imap.example.com:993", "smtp.example.com:587"
	for _, m := range []settings.Mailbox{gmailBox(), other} {
		if err := m.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", m, err)
		}
	}
}

func TestMailboxValidateRefusesWhatCannotConnect(t *testing.T) {
	cases := []struct {
		name   string
		change func(*settings.Mailbox)
		want   string // part of the plain-words message
	}{
		{"own mail server", func(m *settings.Mailbox) { m.Way = "own_server" }, "later release"},
		{"unknown way", func(m *settings.Mailbox) { m.Way = "pigeon" }, "Choose"},
		{"no address", func(m *settings.Mailbox) { m.Address = "" }, "address"},
		{"not an address", func(m *settings.Mailbox) { m.Address = "outreach.example.com" }, "address"},
		{"address with a name", func(m *settings.Mailbox) { m.Address = "Owner <outreach@example.com>" }, "address"},
		{"no login", func(m *settings.Mailbox) { m.Login = " " }, "login"},
		{"IMAP without a port", func(m *settings.Mailbox) { m.IMAPAddr = "imap.example.com" }, "IMAP"},
		{"SMTP without a host", func(m *settings.Mailbox) { m.SMTPAddr = ":587" }, "SMTP"},
		{"SMTP with a word for a port", func(m *settings.Mailbox) { m.SMTPAddr = "smtp.example.com:smtp" }, "SMTP"},
		{"line break in the login", func(m *settings.Mailbox) { m.Login = "owner@example.com\r\nBcc: x@example.com" }, "line break"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := gmailBox()
			c.change(&m)
			err := m.Validate()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Validate = %v, want an error mentioning %q", err, c.want)
			}
		})
	}
}

func TestMailboxAndBaseURLDefaults(t *testing.T) {
	s := newStore(t)
	var m settings.Mailbox
	if err := s.Get(t.Context(), "mailbox", &m); err != nil {
		t.Fatalf("Get mailbox: %v", err)
	}
	if m != (settings.Mailbox{}) {
		t.Errorf("default mailbox = %+v, want empty: version 1's secrets file decides", m)
	}
	var base string
	if err := s.Get(t.Context(), "llm_base_url", &base); err != nil {
		t.Fatalf("Get llm_base_url: %v", err)
	}
	if base != "https://openrouter.ai/api/v1" {
		t.Errorf("default llm_base_url = %q, want OpenRouter's", base)
	}
}

func TestMailboxRoundTrips(t *testing.T) {
	s := newStore(t)
	if err := s.Set(t.Context(), "mailbox", gmailBox()); err != nil {
		t.Fatalf("Set mailbox: %v", err)
	}
	var m settings.Mailbox
	if err := s.Get(t.Context(), "mailbox", &m); err != nil {
		t.Fatalf("Get mailbox: %v", err)
	}
	if m != gmailBox() {
		t.Errorf("mailbox = %+v, want %+v", m, gmailBox())
	}
}
