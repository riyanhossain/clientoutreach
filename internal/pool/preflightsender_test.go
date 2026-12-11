package pool_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/pool"
)

// senderDNS publishes an SPF record and a DMARC record for domain, as a
// provider such as Google asks a custom domain to.
func senderDNS(domain string) *fakeDNS {
	return &fakeDNS{txt: map[string][]string{
		domain:             {"v=spf1 include:_spf.example.net ~all"},
		"_dmarc." + domain: {"v=DMARC1; p=none"},
	}}
}

func (f fixture) checkSender(t *testing.T, dns *fakeDNS, id int64) {
	t.Helper()
	if err := f.pool.CheckSender(t.Context(), mailcheck.New(dns), f.get(t, id)); err != nil {
		t.Fatalf("CheckSender(%d): %v", id, err)
	}
}

// domain returns the stored row for name, failing t when there is none.
func (f fixture) domain(t *testing.T, name string) pool.Domain {
	t.Helper()
	for _, d := range f.domains(t) {
		if d.Domain == name {
			return d
		}
	}
	t.Fatalf("no mail_domains row for %s", name)
	return pool.Domain{}
}

func TestCheckSenderKeepsWhichRecordIsMissing(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("sales@example.org"))
	dns := senderDNS("example.org")
	delete(dns.txt, "_dmarc.example.org")

	f.checkSender(t, dns, id)

	d := f.domain(t, "example.org")
	if d.DNSOK || d.DKIMSelector != "" || len(d.Result.Checks) != 2 {
		t.Fatalf("row = %+v, want dns_ok 0, no selector, and the two checks", d)
	}
	spf, dmarc := d.Result.Checks[0], d.Result.Checks[1]
	if spf.Record != mailcheck.SPF || !spf.OK || dmarc.Record != mailcheck.DMARC || dmarc.OK ||
		!strings.Contains(dmarc.Problem, "DMARC") || !strings.Contains(dmarc.Problem, "example.org") {
		t.Errorf("checks = %+v, want SPF found and DMARC missing, named with the domain", d.Result.Checks)
	}

	f.checkSender(t, senderDNS("example.org"), id) // the owner added the record, then checked again
	if d := f.domain(t, "example.org"); !d.Result.OK() {
		t.Errorf("checks after the fix = %+v, want both found", d.Result.Checks)
	}
}

func TestCheckSenderSkipsFreeMailAndOwnServer(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	dns := senderDNS("example.org")

	f.checkSender(t, dns, f.add(t, gmail("someone@gmail.com")))
	f.checkSender(t, dns, f.add(t, ownServer("sales@example.org"))) // its preflight checks the domain

	if dns.lookups != 0 || len(f.domains(t)) != 0 {
		t.Errorf("lookups = %d, rows = %+v; want none", dns.lookups, f.domains(t))
	}
}

func TestCheckSenderNeverOverwritesAnOwnServerPreflight(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	f.add(t, ownServer("send@send.example.com"))
	f.preflight(t, goodDNS("send.example.com", "mail"), "send.example.com", "mail")
	before := f.domain(t, "send.example.com")
	other := f.add(t, pool.Mailbox{Way: "other", Address: "news@send.example.com", Login: "news@send.example.com",
		IMAPAddr: "imap.example.net:993", SMTPAddr: "smtp.example.net:587"})

	f.checkSender(t, &fakeDNS{}, other) // no records at all

	after := f.domain(t, "send.example.com")
	if !after.DNSOK || after.DKIMSelector != "mail" || len(after.Result.Checks) != len(before.Result.Checks) {
		t.Errorf("preflight row after CheckSender = %+v, want it unchanged from %+v", after, before)
	}
}

func TestCheckSenderNeverMakesAnOwnServerMailboxReady(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	other := f.add(t, pool.Mailbox{Way: "other", Address: "news@example.org", Login: "news@example.org",
		IMAPAddr: "imap.example.net:993", SMTPAddr: "smtp.example.net:587"})
	own := f.add(t, ownServer("sales@example.org"))
	f.checkSender(t, senderDNS("example.org"), other)

	// Even with a test sent and confirmed, the domain never passed its preflight.
	if err := f.pool.RecordTestSent(t.Context(), "example.org"); err == nil {
		if err := f.pool.ConfirmTest(t.Context(), "example.org"); err != nil {
			t.Fatalf("ConfirmTest: %v", err)
		}
	}

	if ready, _, err := f.pool.Ready(t.Context(), own); err != nil || ready {
		t.Errorf("Ready = %v, %v; want not ready until the own_server preflight passes", ready, err)
	}
}

func TestCheckSenderReportsALookupThatFailed(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("sales@example.org"))

	if err := f.pool.CheckSender(t.Context(), mailcheck.New(&fakeDNS{timeout: true}), f.get(t, id)); err == nil {
		t.Error("CheckSender = nil error, want the lookup's failure")
	}
	if ds := f.domains(t); len(ds) != 0 {
		t.Errorf("rows = %+v, want none kept from a failed lookup", ds)
	}
}
