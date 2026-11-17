package mailcheck_test

import (
	"net"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

func TestSPFAuthorisesTheServer(t *testing.T) {
	tests := []struct {
		name  string
		spf   string
		extra map[string][]string // more TXT records
		hosts map[string][]string // more A records
		mx    map[string][]*net.MX
		says  string // the SPF problem; empty means it passes
	}{
		{name: "ip4 address", spf: "v=spf1 ip4:192.0.2.10 -all"},
		{name: "ip4 network", spf: "v=spf1 ip4:192.0.2.0/24 ~all"},
		{name: "address outside the network", spf: "v=spf1 ip4:192.0.2.128/25 -all", says: "does not authorise 192.0.2.10"},
		{name: "upper case and plus qualifier", spf: "V=SPF1 +IP4:192.0.2.10 -ALL"},
		{name: "a of the domain", spf: "v=spf1 a -all", hosts: map[string][]string{"example.com": {"192.0.2.10"}}},
		{name: "a of another host", spf: "v=spf1 a:mail.example.com -all"},
		{name: "a with a network", spf: "v=spf1 a:relay.example.org/24 -all", hosts: map[string][]string{"relay.example.org": {"192.0.2.99"}}},
		{name: "mx of the domain", spf: "v=spf1 mx -all"},
		{name: "include", spf: "v=spf1 include:_spf.example.net -all",
			extra: map[string][]string{"_spf.example.net": {"v=spf1 ip4:192.0.2.10 -all"}}},
		{name: "include that does not pass", spf: "v=spf1 include:_spf.example.net -all",
			extra: map[string][]string{"_spf.example.net": {"v=spf1 -all"}}, says: "does not authorise"},
		{name: "redirect", spf: "v=spf1 redirect=_spf.example.net",
			extra: map[string][]string{"_spf.example.net": {"v=spf1 ip4:192.0.2.10 -all"}}},
		{name: "fail qualifier on the server", spf: "v=spf1 -ip4:192.0.2.10 +all", says: "does not authorise"},
		{name: "softfail all only", spf: "v=spf1 ~all", says: "does not authorise"},
		{name: "include loop", spf: "v=spf1 include:example.com -all", says: "more than 10 DNS lookups"},
		{name: "missing include", spf: "v=spf1 include:_spf.example.net -all", says: "does not authorise"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dns := goodDNS()
			dns.txt[testDomain] = []string{tt.spf}
			for k, v := range tt.extra {
				dns.txt[k] = v
			}
			for k, v := range tt.hosts {
				dns.host[k] = v
			}
			got := failures(checkDomain(t, dns))[mailcheck.SPF]
			if tt.says == "" && got != "" {
				t.Errorf("want SPF to pass, got %q", got)
			}
			if tt.says != "" && !strings.Contains(got, tt.says) {
				t.Errorf("SPF problem = %q, want it to say %q", got, tt.says)
			}
		})
	}
}
