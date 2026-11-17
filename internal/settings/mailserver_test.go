package settings_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestMailServerValidate(t *testing.T) {
	cases := []struct {
		name string
		srv  settings.MailServer
		want string // part of the plain-words message; "" for valid
	}{
		{"valid", settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.10"}, ""},
		{"unset", settings.MailServer{}, "name"},
		{"one-word host", settings.MailServer{Host: "mail", IPv4: "203.0.113.10"}, "name"},
		{"host with a port", settings.MailServer{Host: "mail.example.com:25", IPv4: "203.0.113.10"}, "name"},
		{"host with a space", settings.MailServer{Host: "mail example.com", IPv4: "203.0.113.10"}, "name"},
		{"label ending in a hyphen", settings.MailServer{Host: "mail-.example.com", IPv4: "203.0.113.10"}, "name"},
		{"no address", settings.MailServer{Host: "mail.example.com"}, "IPv4"},
		{"IPv6 address", settings.MailServer{Host: "mail.example.com", IPv4: "2001:db8::10"}, "IPv4"},
		{"not an address", settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.300"}, "IPv4"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.srv.Validate()
			if c.want == "" {
				if err != nil {
					t.Errorf("Validate(%+v) = %v, want nil", c.srv, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Validate(%+v) = %v, want an error mentioning %q", c.srv, err, c.want)
			}
		})
	}
}

func TestMailServerIsUnsetUntilTheOwnerSetsIt(t *testing.T) {
	s := newStore(t)
	var srv settings.MailServer
	if err := s.Get(t.Context(), "mail_server", &srv); err != nil {
		t.Fatalf("Get mail_server: %v", err)
	}
	if srv != (settings.MailServer{}) {
		t.Errorf("default mail_server = %+v, want empty", srv)
	}

	want := settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.10"}
	if err := s.Set(t.Context(), "mail_server", want); err != nil {
		t.Fatalf("Set mail_server: %v", err)
	}
	if err := s.Get(t.Context(), "mail_server", &srv); err != nil {
		t.Fatalf("Get mail_server: %v", err)
	}
	if srv != want {
		t.Errorf("mail_server = %+v, want %+v", srv, want)
	}
}
