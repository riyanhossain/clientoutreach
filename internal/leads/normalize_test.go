package leads_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestNormalizeDomain(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://WWW.Example.com:443/a?b#c", "example.com"},
		{"http://example.com/", "example.com"},
		{"EXAMPLE.com.", "example.com"},
		{"www.example.com", "example.com"},
		{"example.com/contact", "example.com"},
		{"example.com:8080", "example.com"},
		{"//example.com/x", "example.com"},
		{"  https://shop.example.co.uk/path  ", "shop.example.co.uk"},
		{"http://www.www.example.com", "www.example.com"},
		{"", ""},
		{"   ", ""},
		{"not a url", ""},
		{"http://", ""},
		{"https://www.", ""},
		{"localhost", ""},
		{"http://exa mple.com", ""},
		{"http://example..com", ""},
		{"example.com:port", ""},
		{"%%%", ""},
	}
	for _, tt := range tests {
		if got := leads.NormalizeDomain(tt.in); got != tt.want {
			t.Errorf("NormalizeDomain(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	tests := []struct{ in, want string }{
		{"jane@example.com", "jane@example.com"},
		{"  Jane.Doe+News@Example.COM ", "jane.doe+news@example.com"},
		{"INFO@Shop.Example.co.uk", "info@shop.example.co.uk"},
		{"", ""},
		{"jane", ""},
		{"jane@", ""},
		{"@example.com", ""},
		{"jane@localhost", ""},
		{"jane@@example.com", ""},
		{"a@b@example.com", ""},
		{"jane doe@example.com", ""},
		{"jane@.com", ""},
		{"jane@example.com.", ""},
		{"https://example.com", ""},
	}
	for _, tt := range tests {
		if got := leads.NormalizeEmail(tt.in); got != tt.want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestIsFreeMail(t *testing.T) {
	tests := []struct {
		domain string
		want   bool
	}{
		{"gmail.com", true},
		{"GMail.com", true},
		{"googlemail.com", true},
		{"outlook.com", true},
		{"hotmail.com", true},
		{"icloud.com", true},
		{"proton.me", true},
		{"yahoo.co.uk", true},
		{"outlook.de", true},
		{"hotmail.fr", true},
		{"gmx.de", true},
		{"example.com", false},
		{"mail.example.com", false},
		{"gmail.com.example.com", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := leads.IsFreeMail(tt.domain); got != tt.want {
			t.Errorf("IsFreeMail(%q) = %v, want %v", tt.domain, got, tt.want)
		}
	}
}
