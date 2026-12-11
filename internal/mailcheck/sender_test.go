package mailcheck_test

import (
	"net"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

func TestSenderReportsMissingSPFAndDMARC(t *testing.T) {
	const spf, dmarc = "v=spf1 include:_spf.example.net ~all", "v=DMARC1; p=none"
	cases := []struct {
		name             string
		txt              map[string][]string
		wantSPF, wantDMA bool
	}{
		{"both", map[string][]string{testDomain: {spf}, "_dmarc." + testDomain: {dmarc}}, true, true},
		{"no SPF", map[string][]string{testDomain: {"google-site-verification=abc"}, "_dmarc." + testDomain: {dmarc}}, false, true},
		{"no DMARC", map[string][]string{testDomain: {spf}, "_dmarc." + testDomain: {"not a policy"}}, true, false},
		// RFC 9989 §4.7: the v tag's value is case sensitive, so receivers ignore this record.
		{"a DMARC record in lower case", map[string][]string{testDomain: {spf}, "_dmarc." + testDomain: {"v=dmarc1; p=none"}}, true, false},
		{"neither", nil, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spf, dmarc, err := mailcheck.New(&fakeDNS{txt: c.txt}).Sender(t.Context(), testDomain)
			if err != nil {
				t.Fatalf("Sender: %v", err)
			}
			if spf != c.wantSPF || dmarc != c.wantDMA {
				t.Errorf("Sender = SPF %v, DMARC %v; want %v, %v", spf, dmarc, c.wantSPF, c.wantDMA)
			}
		})
	}
}

// A lookup that fails is not a missing record: the caller can say it could
// not tell.
func TestSenderReportsALookupThatFailed(t *testing.T) {
	for _, name := range []string{testDomain, "_dmarc." + testDomain} {
		t.Run(name, func(t *testing.T) {
			dns := &fakeDNS{errs: map[string]error{name: &net.DNSError{Err: "server misbehaving", Name: name}}}

			if _, _, err := mailcheck.New(dns).Sender(t.Context(), testDomain); err == nil {
				t.Error("Sender = nil error, want the failed lookup")
			}
		})
	}
}

func TestSenderGivesUpOnAResolverThatNeverAnswers(t *testing.T) {
	dns := &fakeDNS{hang: true}

	if _, _, err := mailcheck.NewWithTimeouts(dns, 10*time.Millisecond, time.Second).Sender(t.Context(), testDomain); err == nil {
		t.Error("Sender = nil error, want the lookup's timeout")
	}
}
