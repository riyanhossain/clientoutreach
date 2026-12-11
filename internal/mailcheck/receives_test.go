package mailcheck_test

import (
	"net"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

const recipientDomain = "bakery.example"

func receives(t *testing.T, c *mailcheck.Checker) bool {
	t.Helper()
	ok, err := c.Receives(t.Context(), recipientDomain)
	if err != nil {
		t.Fatalf("Receives: %v", err)
	}
	return ok
}

func TestReceivesWithAnMXRecord(t *testing.T) {
	dns := &fakeDNS{mx: map[string][]*net.MX{recipientDomain: {{Host: "mx.bakery.example.", Pref: 10}}}}

	if !receives(t, mailcheck.New(dns)) {
		t.Error("Receives = false, want true for a domain with an MX record")
	}
}

func TestReceivesFallsBackToAnAddressRecord(t *testing.T) {
	dns := &fakeDNS{host: map[string][]string{recipientDomain: {"192.0.2.20"}}}

	if !receives(t, mailcheck.New(dns)) {
		t.Error("Receives = false, want true for a domain with no MX record but an address")
	}
}

func TestNullMXReceivesNothing(t *testing.T) {
	// The address record is there to show that a null MX is a refusal, not a
	// missing record that falls back to the address.
	dns := &fakeDNS{mx: map[string][]*net.MX{recipientDomain: {{Host: ".", Pref: 0}}},
		host: map[string][]string{recipientDomain: {"192.0.2.20"}}}

	if receives(t, mailcheck.New(dns)) {
		t.Error("Receives = true, want false for a null MX")
	}
}

func TestMissingDomainReceivesNothing(t *testing.T) {
	if receives(t, mailcheck.New(&fakeDNS{})) {
		t.Error("Receives = true, want false for a domain that does not exist")
	}
}

func TestLookupTimeoutIsNotAnAnswer(t *testing.T) {
	cases := map[string]*fakeDNS{
		"a lookup that times out": {hang: true},
		"a server failure": {errs: map[string]error{
			recipientDomain: &net.DNSError{Err: "server misbehaving", Name: recipientDomain, IsTemporary: true}}},
	}
	for name, dns := range cases {
		t.Run(name, func(t *testing.T) {
			c := mailcheck.NewWithTimeouts(dns, 10*time.Millisecond, time.Second)
			if ok, err := c.Receives(t.Context(), recipientDomain); err == nil {
				t.Errorf("Receives = %v with no error, want an error", ok)
			}
		})
	}
}
