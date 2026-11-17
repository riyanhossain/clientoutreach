package pool_test

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/pool"
)

// fakeDNS answers from maps, so no test touches the network. A name with no
// entry answers "not found"; with timeout set, every lookup times out.
type fakeDNS struct {
	mx      map[string][]*net.MX
	txt     map[string][]string
	ptr     map[string][]string // keyed by IP address
	host    map[string][]string
	timeout bool
	lookups int
}

func (f *fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	return answer(f, f.mx[name], name)
}

func (f *fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	return answer(f, f.txt[name], name)
}

func (f *fakeDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	return answer(f, f.ptr[addr], addr)
}

func (f *fakeDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	return answer(f, f.host[host], host)
}

func answer[T any](f *fakeDNS, records []T, name string) ([]T, error) {
	f.lookups++
	switch {
	case f.timeout:
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	case len(records) == 0:
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return records, nil
}

// goodDNS has every record domain needs to send through the fixture's mail
// server, mail.example.com at 203.0.113.10, with the DKIM key at selector.
func goodDNS(domain, selector string) *fakeDNS {
	return &fakeDNS{
		mx: map[string][]*net.MX{domain: {{Host: "mail.example.com.", Pref: 10}}},
		txt: map[string][]string{
			domain:                             {"v=spf1 ip4:203.0.113.10 -all"},
			selector + "._domainkey." + domain: {"v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA"},
			"_dmarc." + domain:                 {"v=DMARC1; p=none"},
		},
		ptr:  map[string][]string{"203.0.113.10": {"mail.example.com."}},
		host: map[string][]string{"mail.example.com": {"203.0.113.10"}},
	}
}

// preflight runs the mailbox.preflight handler for domain and selector
// against dns.
func (f fixture) preflight(t *testing.T, dns *fakeDNS, domain, selector string) {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"domain": domain, "dkim_selector": selector})
	if err != nil {
		t.Fatalf("encoding the payload: %v", err)
	}
	if err := f.pool.HandlePreflight(mailcheck.New(dns))(t.Context(), payload); err != nil {
		t.Fatalf("HandlePreflight(%s): %v", domain, err)
	}
}

// domains returns the stored preflights.
func (f fixture) domains(t *testing.T) []pool.Domain {
	t.Helper()
	ds, err := f.pool.Domains(t.Context())
	if err != nil {
		t.Fatalf("Domains: %v", err)
	}
	return ds
}

func TestPreflightStoresTheDomainResult(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)

	f.preflight(t, goodDNS("send.example.com", "v1-rsa-20260101"), "send.example.com", "v1-rsa-20260101")

	ds := f.domains(t)
	if len(ds) != 1 {
		t.Fatalf("Domains = %+v, want one", ds)
	}
	d := ds[0]
	if d.Domain != "send.example.com" || d.DKIMSelector != "v1-rsa-20260101" || !d.CheckedAt.Equal(start) || !d.DNSOK ||
		!d.TestSentAt.IsZero() || !d.TestPassedAt.IsZero() {
		t.Errorf("Domain = %+v, want send.example.com checked now with its selector, DNS ok and no test yet", d)
	}
	if len(d.Result.Checks) != 5 || !d.Result.OK() {
		t.Errorf("Result = %+v, want the five records, all found", d.Result)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"preflight.checked"}) {
		t.Errorf("actions = %v, want [preflight.checked]", got)
	}
}

func TestPreflightWithAMissingRecordIsNotOK(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	id := f.add(t, ownServer("send@send.example.com"))
	dns := goodDNS("send.example.com", "mail")
	delete(dns.txt, "_dmarc.send.example.com")

	f.preflight(t, dns, "send.example.com", "mail")

	d := f.domains(t)[0]
	if d.DNSOK || !slices.ContainsFunc(d.Result.Checks, func(c mailcheck.Check) bool { return c.Record == "DMARC" && !c.OK }) {
		t.Errorf("Domain = %+v, want DNS not ok because DMARC is missing", d)
	}
	if ready, why, err := f.pool.Ready(t.Context(), id); err != nil || ready || !strings.Contains(why, "DNS") {
		t.Errorf("Ready = %v, %q, %v; want not ready because of DNS", ready, why, err)
	}
}

func TestPreflightWithoutASelectorFailsWithoutRetrying(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	q := jobs.New(f.db, f.clock, actionlog.New(f.db, f.clock))
	q.Register("mailbox.preflight", f.pool.HandlePreflight(mailcheck.New(goodDNS("send.example.com", "mail"))))
	id, err := q.Enqueue(t.Context(), "mailbox.preflight", map[string]string{"domain": "send.example.com"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	if _, err := q.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	var status string
	if err := f.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatalf("reading the job: %v", err)
	}
	if status != "dead" || len(f.domains(t)) != 0 {
		t.Errorf("job is %q and %d domains stored; want dead at once and nothing stored", status, len(f.domains(t)))
	}
}

func TestConfirmedTestMakesTheMailboxReady(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.setMailServer(t)
	id := f.add(t, ownServer("send@send.example.com"))
	f.preflight(t, goodDNS("send.example.com", "mail"), "send.example.com", "mail")
	if ready, _, err := f.pool.Ready(ctx, id); err != nil || ready {
		t.Fatalf("Ready before the test = %v, %v; want not ready", ready, err)
	}

	f.clock.Advance(time.Minute)
	if err := f.pool.RecordTestSent(ctx, "send.example.com"); err != nil {
		t.Fatalf("RecordTestSent: %v", err)
	}
	f.clock.Advance(time.Minute)
	if err := f.pool.ConfirmTest(ctx, "send.example.com"); err != nil {
		t.Fatalf("ConfirmTest: %v", err)
	}

	if ready, why, err := f.pool.Ready(ctx, id); err != nil || !ready {
		t.Errorf("Ready = %v, %q, %v; want ready", ready, why, err)
	}
	d := f.domains(t)[0]
	if !d.TestSentAt.Equal(start.Add(time.Minute)) || !d.TestPassedAt.Equal(start.Add(2*time.Minute)) {
		t.Errorf("test sent at %v and passed at %v, want a minute and two minutes after the start", d.TestSentAt, d.TestPassedAt)
	}
	// The guard's Begin records preflight.test_sent with the send itself (architecture-fleet §13.3).
	want := []string{"mailbox.added", "preflight.checked", "preflight.test_confirmed"}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v", got, want)
	}
}

func TestATestNeedsTheDomainCheckedAndConfirmingNeedsATestSent(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.setMailServer(t)

	if err := f.pool.RecordTestSent(ctx, "send.example.com"); err == nil {
		t.Error("RecordTestSent before any check succeeded, want an error")
	}
	f.preflight(t, goodDNS("send.example.com", "mail"), "send.example.com", "mail")
	if err := f.pool.ConfirmTest(ctx, "send.example.com"); err == nil {
		t.Error("ConfirmTest before any test was sent succeeded, want an error")
	}

	if d := f.domains(t)[0]; !d.TestPassedAt.IsZero() {
		t.Errorf("test passed at %v, want unset", d.TestPassedAt)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"preflight.checked"}) {
		t.Errorf("actions = %v, want only the check", got)
	}
}

func TestCheckingAgainKeepsTheTestResult(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.setMailServer(t)
	f.preflight(t, goodDNS("send.example.com", "mail"), "send.example.com", "mail")
	if err := f.pool.RecordTestSent(ctx, "send.example.com"); err != nil {
		t.Fatalf("RecordTestSent: %v", err)
	}
	if err := f.pool.ConfirmTest(ctx, "send.example.com"); err != nil {
		t.Fatalf("ConfirmTest: %v", err)
	}
	f.clock.Advance(time.Hour)

	f.preflight(t, goodDNS("send.example.com", "v2"), "send.example.com", "v2")

	d := f.domains(t)[0]
	if d.DKIMSelector != "v2" || !d.CheckedAt.Equal(start.Add(time.Hour)) || !d.TestPassedAt.Equal(start) {
		t.Errorf("Domain = %+v, want the new selector and check time and the test result kept", d)
	}
}
