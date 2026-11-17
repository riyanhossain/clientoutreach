package pool_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// setDomain stores a domain's preflight result, as CO-057's preflight will.
func (f fixture) setDomain(t *testing.T, domain string, dnsOK, testPassed bool) {
	t.Helper()
	var passedAt any
	if testPassed {
		passedAt = store.Ms(start)
	}
	if _, err := f.db.ExecContext(t.Context(), `INSERT INTO mail_domains
		(domain, dkim_selector, checked_at, dns_ok, result_json, test_sent_at, test_passed_at)
		VALUES (?, 'mail', ?, ?, '{}', ?, ?)`, domain, store.Ms(start), dnsOK, passedAt, passedAt); err != nil {
		t.Fatalf("storing preflight for %s: %v", domain, err)
	}
}

func TestSendableExcludesPausedAndUnready(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.setMailServer(t)
	f.setDomain(t, "dnsonly.example.com", true, false)
	f.setDomain(t, "ready.example.com", true, true)

	sendsGmail := f.add(t, gmail("outreach@example.com"))
	paused := f.add(t, gmail("paused@example.com"))
	removed := f.add(t, gmail("removed@example.com"))
	f.add(t, ownServer("send@unchecked.example.com"))
	f.add(t, ownServer("send@dnsonly.example.com"))
	sendsOwn := f.add(t, ownServer("send@ready.example.com"))
	pausedOwn := f.add(t, ownServer("other@ready.example.com"))
	for _, id := range []int64{paused, pausedOwn} {
		if err := f.pool.Pause(ctx, id, "bounces"); err != nil {
			t.Fatalf("Pause: %v", err)
		}
	}
	if err := f.pool.Remove(ctx, removed); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	got, err := f.pool.Sendable(ctx)
	if err != nil {
		t.Fatalf("Sendable: %v", err)
	}
	if want := []int64{sendsGmail, sendsOwn}; !slices.Equal(ids(got), want) {
		t.Errorf("Sendable ids = %v, want %v", ids(got), want)
	}
}

func TestReadyNeedsTheDomainPreflightForOwnServer(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	f.setDomain(t, "dnsfailed.example.com", false, false)
	f.setDomain(t, "dnsonly.example.com", true, false)
	f.setDomain(t, "ready.example.com", true, true)

	for _, c := range []struct {
		address, way string
		ready        bool
		why          string // part of the reason in plain words
	}{
		{"outreach@unchecked.example.com", "gmail", true, ""},
		{"send@unchecked.example.com", "own_server", false, "not been checked"},
		{"send@dnsfailed.example.com", "own_server", false, "DNS"},
		{"send@dnsonly.example.com", "own_server", false, "test message"},
		{"send@ready.example.com", "own_server", true, ""},
	} {
		t.Run(c.address, func(t *testing.T) {
			m := ownServer(c.address)
			if c.way == "gmail" {
				m = gmail(c.address)
			}
			ready, why, err := f.pool.Ready(t.Context(), f.add(t, m))
			if err != nil {
				t.Fatalf("Ready: %v", err)
			}
			if ready != c.ready || (c.why == "") != (why == "") || !strings.Contains(why, c.why) {
				t.Errorf("Ready = %v, %q; want %v and a reason mentioning %q", ready, why, c.ready, c.why)
			}
		})
	}
}
