package mailcheck_test

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

// query is the name a list is asked about for testIP.
func query(zone string) string { return "10.2.0.192." + zone }

func statuses(t *testing.T, dns *fakeDNS) map[string]mailcheck.Listing {
	t.Helper()
	got, err := mailcheck.New(dns).Blocklists(context.Background(), testIP)
	if err != nil {
		t.Fatalf("Blocklists: %v", err)
	}
	out := map[string]mailcheck.Listing{}
	for _, l := range got {
		out[l.List] = l
	}
	if len(out) != len(got) || len(got) == 0 {
		t.Fatalf("want one result per list, got %v", got)
	}
	return out
}

func TestListedAndClean(t *testing.T) {
	dns := &fakeDNS{host: map[string][]string{query("bl.spamcop.net"): {"127.0.0.2"}}}
	got := statuses(t, dns)
	for list, l := range got {
		want := mailcheck.Clean
		if list == "bl.spamcop.net" {
			want = mailcheck.Listed
		}
		if l.Status != want {
			t.Errorf("%s = %q (%s), want %q", list, l.Status, l.Detail, want)
		}
	}
	for _, zone := range []string{"bl.spamcop.net", "psbl.surriel.com", "dnsbl-1.uceprotect.net"} {
		if _, ok := got[zone]; !ok {
			t.Errorf("no result for %s", zone)
		}
	}
}

func TestRefusedOrTimedOutAnswerIsUnknown(t *testing.T) {
	tests := []struct {
		name   string
		answer []string
		err    error
	}{
		{name: "refused query", answer: []string{"127.255.255.254"}},
		{name: "rate limited", answer: []string{"127.255.255.255"}},
		{name: "unexpected code", answer: []string{"127.0.0.9"}},
		{name: "timeout", err: &net.DNSError{Err: "i/o timeout", IsTimeout: true}},
		{name: "deadline", err: context.DeadlineExceeded},
		{name: "server failure", err: &net.DNSError{Err: "server misbehaving"}},
		{name: "other error", err: errors.New("broken")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dns := &fakeDNS{host: map[string][]string{}, errs: map[string]error{}}
			for _, zone := range []string{"bl.spamcop.net", "psbl.surriel.com", "dnsbl-1.uceprotect.net"} {
				if tt.err != nil {
					dns.errs[query(zone)] = tt.err
				} else {
					dns.host[query(zone)] = tt.answer
				}
			}
			for list, l := range statuses(t, dns) {
				if l.Status != mailcheck.Unknown || l.Detail == "" {
					t.Errorf("%s = %q (%q), want unknown with a reason", list, l.Status, l.Detail)
				}
			}
		})
	}
}

func TestBlocklistsRefuseANonIPv4Address(t *testing.T) {
	for _, ip := range []string{"", "mail.example.com", "2001:db8::1"} {
		if _, err := mailcheck.New(&fakeDNS{}).Blocklists(context.Background(), ip); err == nil {
			t.Errorf("%q: want an error", ip)
		}
	}
}
