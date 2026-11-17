package settings

import (
	"errors"
	"net/netip"
	"strings"
)

// MailServer is the owner's own mail server, which every own_server mailbox
// sends through (architecture-fleet §13.1). The preflight checks each
// domain's DNS against it, and the daily check looks its IPv4 address up on
// public blocklists. The zero MailServer means none is set.
type MailServer struct {
	Host string // the server's name, such as mail.example.com
	IPv4 string // its public IPv4 address, such as 203.0.113.10
}

// Validate returns, in the owner's words, why s cannot be used, or nil.
func (s MailServer) Validate() error {
	if !hostName(s.Host) {
		return errors.New("Enter the mail server's name, such as mail.example.com.")
	}
	if a, err := netip.ParseAddr(s.IPv4); err != nil || !a.Is4() {
		return errors.New("Enter the mail server's IPv4 address, such as 203.0.113.10.")
	}
	return nil
}

// hostName reports whether s is a DNS name of at least two labels, each made
// of letters, digits and inner hyphens.
func hostName(s string) bool {
	labels := strings.Split(s, ".")
	if len(s) > 253 || len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}
