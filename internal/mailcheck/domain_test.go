package mailcheck_test

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

// The production resolver satisfies Resolver as it is.
var _ mailcheck.Resolver = net.DefaultResolver

func checkDomain(t *testing.T, dns *fakeDNS) mailcheck.Result {
	t.Helper()
	res, err := mailcheck.New(dns).Domain(context.Background(), testDomain, testSelector, testHost, testIP)
	if err != nil {
		t.Fatalf("Domain: %v", err)
	}
	return res
}

// failures maps each failed record to its problem.
func failures(res mailcheck.Result) map[string]string {
	out := map[string]string{}
	for _, c := range res.Checks {
		if !c.OK {
			out[c.Record] = c.Problem
		}
	}
	return out
}

func TestDomainPassesWithAllRecords(t *testing.T) {
	res := checkDomain(t, goodDNS())
	if !res.OK() {
		t.Fatalf("want every record to pass, got failures %v", failures(res))
	}
	var got []string
	for _, c := range res.Checks {
		got = append(got, c.Record)
	}
	want := []string{mailcheck.MX, mailcheck.SPF, mailcheck.DKIM, mailcheck.DMARC, mailcheck.PTR}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("records = %v, want each reported separately as %v", got, want)
	}
}

func TestEachMissingRecordIsNamed(t *testing.T) {
	dkimName := testSelector + "._domainkey." + testDomain
	tests := []struct {
		name   string
		break_ func(d *fakeDNS)
		record string
		says   string
	}{
		{"no MX", func(d *fakeDNS) { delete(d.mx, testDomain) }, mailcheck.MX, "No MX record for example.com"},
		{"null MX", func(d *fakeDNS) { d.mx[testDomain] = []*net.MX{{Host: "."}} }, mailcheck.MX, "No MX record for example.com"},
		{"no SPF", func(d *fakeDNS) { d.txt[testDomain] = []string{"google-site-verification=abc"} },
			mailcheck.SPF, "No SPF record for example.com"},
		{"SPF leaves the server out", func(d *fakeDNS) { d.txt[testDomain] = []string{"v=spf1 ip4:198.51.100.1 -all"} },
			mailcheck.SPF, "does not authorise 192.0.2.10"},
		{"two SPF records", func(d *fakeDNS) {
			d.txt[testDomain] = []string{"v=spf1 ip4:" + testIP + " -all", "v=spf1 -all"}
		}, mailcheck.SPF, "more than one SPF record"},
		{"no DKIM", func(d *fakeDNS) { delete(d.txt, dkimName) }, mailcheck.DKIM, "No DKIM record at mail._domainkey.example.com"},
		{"DKIM without a key", func(d *fakeDNS) { d.txt[dkimName] = []string{"v=DKIM1; k=rsa; p="} },
			mailcheck.DKIM, "has no public key"},
		{"no DMARC", func(d *fakeDNS) { delete(d.txt, "_dmarc."+testDomain) }, mailcheck.DMARC, "No DMARC record at _dmarc.example.com"},
		{"DMARC without a policy", func(d *fakeDNS) { d.txt["_dmarc."+testDomain] = []string{"v=DMARC1; rua=mailto:dmarc@example.com"} },
			mailcheck.DMARC, "has no policy"},
		{"no PTR", func(d *fakeDNS) { delete(d.ptr, testIP) }, mailcheck.PTR, "No reverse name (PTR) for 192.0.2.10"},
		{"PTR names another host", func(d *fakeDNS) { d.ptr[testIP] = []string{"203-0-113-7.hosting.example.net."} },
			mailcheck.PTR, "is 203-0-113-7.hosting.example.net, not mail.example.com"},
		{"lookup fails", func(d *fakeDNS) {
			d.errs = map[string]error{testDomain: &net.DNSError{Err: "server misbehaving", Name: testDomain}}
		},
			mailcheck.MX, "Could not look up the MX record for example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dns := goodDNS()
			tt.break_(dns)
			res := checkDomain(t, dns)
			if res.OK() {
				t.Fatal("want the result to fail")
			}
			got := failures(res)
			if !strings.Contains(got[tt.record], tt.says) {
				t.Errorf("%s problem = %q, want it to say %q (all failures: %v)", tt.record, got[tt.record], tt.says, got)
			}
			for record := range got {
				if record != tt.record && tt.name != "lookup fails" {
					t.Errorf("only %s should fail, but %s did too: %q", tt.record, record, got[record])
				}
			}
		})
	}
}

func TestPTRMustResolveBack(t *testing.T) {
	dns := goodDNS()
	dns.host[testHost] = []string{"198.51.100.1"}
	got := failures(checkDomain(t, dns))
	want := "The reverse name mail.example.com does not resolve back to 192.0.2.10"
	if !strings.Contains(got[mailcheck.PTR], want) {
		t.Errorf("PTR problem = %q, want it to say %q", got[mailcheck.PTR], want)
	}
}

func TestDomainRefusesBadInput(t *testing.T) {
	c := mailcheck.New(goodDNS())
	for _, ip := range []string{"", "mail.example.com", "2001:db8::1"} {
		if _, err := c.Domain(context.Background(), testDomain, testSelector, testHost, ip); err == nil {
			t.Errorf("server address %q: want an error", ip)
		}
	}
	if _, err := c.Domain(context.Background(), "", testSelector, testHost, testIP); err == nil {
		t.Error("empty domain: want an error")
	}
	if _, err := c.Domain(context.Background(), testDomain, "", testHost, testIP); err == nil {
		t.Error("empty selector: want an error")
	}
}
