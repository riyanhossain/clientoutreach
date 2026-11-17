package pool_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
)

// serverCheck runs the mailserver.check handler against dns.
func (f fixture) serverCheck(t *testing.T, dns *fakeDNS) {
	t.Helper()
	if err := f.pool.HandleServerCheck(mailcheck.New(dns))(t.Context(), nil); err != nil {
		t.Fatalf("HandleServerCheck: %v", err)
	}
}

// checkDetail returns the detail of the last mailserver.checked action.
func (f fixture) checkDetail(t *testing.T) string {
	t.Helper()
	var detail string
	if err := f.db.QueryRowContext(t.Context(), `SELECT detail_json FROM actions WHERE type = 'mailserver.checked'
		ORDER BY id DESC LIMIT 1`).Scan(&detail); err != nil {
		t.Fatalf("reading the mailserver.checked action: %v", err)
	}
	return detail
}

func TestUnknownBlocklistPausesNothing(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	own := f.add(t, ownServer("send@send.example.com"))
	elsewhere := f.add(t, gmail("outreach@example.com"))

	f.serverCheck(t, &fakeDNS{timeout: true})

	f.wantStatus(t, own, "ok", "")
	f.wantStatus(t, elsewhere, "ok", "")
	if detail := f.checkDetail(t); !strings.Contains(detail, mailcheck.Unknown) {
		t.Errorf("mailserver.checked detail = %s, want the unknown answers shown", detail)
	}
	if alerts, err := f.notify.List(t.Context(), true); err != nil || len(alerts) != 0 {
		t.Errorf("alerts = %+v, %v; want none", alerts, err)
	}
}

func TestListedBlocklistPausesEveryOwnServerMailbox(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	one := f.add(t, ownServer("send@one.example.com"))
	two := f.add(t, ownServer("send@two.example.com"))
	elsewhere := f.add(t, gmail("outreach@example.com"))

	f.serverCheck(t, &fakeDNS{host: map[string][]string{"10.113.0.203.psbl.surriel.com": {"127.0.0.2"}}})

	f.wantStatus(t, one, "paused", "blocklisted")
	f.wantStatus(t, two, "paused", "blocklisted")
	f.wantStatus(t, elsewhere, "ok", "")
	got := f.actions(t)
	if want := []string{"mailserver.checked", "mailbox.paused blocklisted", "mailbox.paused blocklisted"}; !slices.Equal(got[3:], want) {
		t.Errorf("actions after adding = %v, want %v", got[3:], want)
	}
}

func TestServerCheckWaitsForAnOwnServerMailbox(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	f.add(t, gmail("outreach@example.com"))
	dns := &fakeDNS{}

	f.serverCheck(t, dns)

	if dns.lookups != 0 {
		t.Errorf("%d lookups made, want none while no mailbox uses the server", dns.lookups)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"mailbox.added"}) {
		t.Errorf("actions = %v, want no check recorded", got)
	}
}
