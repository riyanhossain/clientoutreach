package api

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

// senderDNS is each test agent's resolver, so no API test reads real DNS. It
// answers TXT lookups from txt, fails every lookup of the name failing, and
// finds nothing else.
type senderDNS struct {
	txt     map[string][]string
	failing string
}

func (d *senderDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	if err := d.answer(name, len(d.txt[name])); err != nil {
		return nil, err
	}
	return d.txt[name], nil
}

func (d *senderDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	return nil, d.answer(name, 0)
}

func (d *senderDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	return nil, d.answer(addr, 0)
}

func (d *senderDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	return nil, d.answer(host, 0)
}

func (d *senderDNS) answer(name string, records int) error {
	switch {
	case name == d.failing:
		return &net.DNSError{Err: "server misbehaving", Name: name}
	case records == 0:
		return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return nil
}

// mailboxRow returns agent id's row for address, failing the test without one.
func (f *channelsFixture) mailboxRow(id, address string) mailboxRow {
	f.t.Helper()
	var v connectionsView
	f.get(id, "/connections", &v)
	for _, row := range v.Mailboxes {
		if row.Address == address {
			return row
		}
	}
	f.t.Fatalf("no mailbox %s in %+v", address, v.Mailboxes)
	return mailboxRow{}
}

func TestTheDNSWarningDoesNotBlockTheMailbox(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "sales@studio.example") // studio.example publishes neither record

	row := f.mailboxRow(f.a, "sales@studio.example")
	if !strings.Contains(row.Warning, "No SPF record for studio.example") || !strings.Contains(row.Warning, "No DMARC record") {
		t.Errorf("warning = %q, want one naming the missing SPF and DMARC records", row.Warning)
	}
	if ready, why, err := f.svc(f.a).Pool.Ready(t.Context(), row.ID); err != nil || !ready || row.State != "Ramping" {
		t.Errorf("Ready = %v, %q, %v and state %q; want ready and ramping: it is a warning", ready, why, err, row.State)
	}

	// The owner adds the records, then presses Test sign-in.
	f.dns.txt = map[string][]string{"studio.example": {"v=spf1 include:_spf.example.net ~all"},
		"_dmarc.studio.example": {"v=DMARC1; p=none"}}
	if res := f.post(f.a, fmt.Sprintf("/connections/mailboxes/%d/test", row.ID), nil); !res.OK {
		t.Fatalf("Test sign-in: %+v", res)
	}
	if row := f.mailboxRow(f.a, "sales@studio.example"); row.Warning != "" {
		t.Errorf("warning after the records were added = %q, want none", row.Warning)
	}
}

func TestAddingAMailboxSaysWhenItsRecordsCouldNotBeRead(t *testing.T) {
	f := newChannelsFixture(t)
	f.dns.failing = "studio.example"
	m := f.mail.AddMailbox("sales@studio.example", "sales@studio.example", knownPassword)

	res := f.post(f.a, "/connections/mailboxes", mailboxBody(m, knownPassword))

	if !res.OK || !strings.Contains(strings.Join(res.Lines, " "), "Could not read the SPF and DMARC records of studio.example") {
		t.Errorf("answer = %+v, want the mailbox added and the failed check said", res)
	}
	if row := f.mailboxRow(f.a, "sales@studio.example"); row.Warning != "" {
		t.Errorf("warning = %q, want none from a lookup that failed", row.Warning)
	}
}

func TestTheDNSWarningIsOnlyItsAgents(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "sales@studio.example")

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/connections", f.a, f.b, "No SPF record for studio.example")
}
