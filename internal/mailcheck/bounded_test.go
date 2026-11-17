package mailcheck_test

import (
	"context"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

func TestLookupsAreBounded(t *testing.T) {
	t.Run("every lookup has a short deadline", func(t *testing.T) {
		dns := goodDNS()
		c := mailcheck.New(dns)
		if _, err := c.Domain(context.Background(), testDomain, testSelector, testHost, testIP); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Blocklists(context.Background(), testIP); err != nil {
			t.Fatal(err)
		}
		for i, left := range dns.deadlines {
			if left < 0 || left > mailcheck.LookupTimeout {
				t.Errorf("lookup %d had %v left, want a deadline within %v", i, left, mailcheck.LookupTimeout)
			}
		}
	})

	// A resolver that never answers: the whole call still ends near its
	// bound, and every record or list reports the timeout.
	const lookup, call = 20 * time.Millisecond, 50 * time.Millisecond
	t.Run("Domain", func(t *testing.T) {
		c := mailcheck.NewWithTimeouts(&fakeDNS{hang: true}, lookup, call)
		start := time.Now()
		res, err := c.Domain(context.Background(), testDomain, testSelector, testHost, testIP)
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > call+time.Second {
			t.Errorf("Domain took %v, want it bounded by %v", took, call)
		}
		if len(res.Checks) != 5 || res.OK() {
			t.Fatalf("want five failed records, got %+v", res.Checks)
		}
		for _, ch := range res.Checks {
			if ch.OK || ch.Problem == "" {
				t.Errorf("%s: want a failure that names the timeout, got %+v", ch.Record, ch)
			}
		}
	})
	t.Run("Blocklists", func(t *testing.T) {
		c := mailcheck.NewWithTimeouts(&fakeDNS{hang: true}, lookup, call)
		start := time.Now()
		got, err := c.Blocklists(context.Background(), testIP)
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > call+time.Second {
			t.Errorf("Blocklists took %v, want it bounded by %v", took, call)
		}
		for _, l := range got {
			if l.Status != mailcheck.Unknown {
				t.Errorf("%s = %q, want unknown", l.List, l.Status)
			}
		}
	})
}
