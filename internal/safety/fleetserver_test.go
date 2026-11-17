package safety_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// mailServerIP is the mail_server IPv4 address newPoolEnv sets.
const mailServerIP = "192.0.2.10"

// newFleetPoolEnv returns a pool env whose guard asks f before every send,
// with a Ready own_server mailbox and a gmail mailbox.
func newFleetPoolEnv(t *testing.T, f *fakeFleet) (e env, own, gmail int64) {
	t.Helper()
	e = newPoolEnv(t, safety.WithFleet(f))
	return e, e.ownServer(t, 1, 30)[0], e.addMailbox(t, "gmail", "owner@example.org", 20)
}

// serverClaim is the part of a claim that counts a send on the server.
type serverClaim struct {
	ServerIPv4, Day string
	MessageID       int64
}

func serverPartOf(c fleetclient.Claim) serverClaim {
	return serverClaim{c.ServerIPv4, c.Day, c.MessageID}
}

func TestFleetCheckNamesTheOwnServerMailboxsServer(t *testing.T) {
	f := newFakeFleet()
	e, own, gmail := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")

	checkReason(t, e.authorize(t, e.mailSend(t, l, own, "follow_up")), "")
	checkReason(t, e.authorize(t, e.mailSend(t, l, gmail, "first_contact")), "")

	lead := fleetclient.CheckRequest{To: to, Domain: "example.com", Name: "Example Dental", Country: "US"}
	fromServer := lead
	fromServer.ServerIPv4, fromServer.Action, fromServer.Day = mailServerIP, "follow_up", "2026-11-16"
	if want := []fleetclient.CheckRequest{fromServer, lead}; !reflect.DeepEqual(f.checks, want) {
		t.Errorf("checks = %+v\nwant %+v: only the own_server mailbox names the server", f.checks, want)
	}
}

func TestFleetCheckDayIsTheBotsLocalDay(t *testing.T) {
	f := newFakeFleet()
	// 20:00 UTC on the 16th is 05:00 on the 17th in Tokyo.
	e := newPoolEnvAt(t, at(16, 20, 0), safety.WithFleet(f))
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "Asia/Tokyo", StartHour: 0, EndHour: 24,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}})
	own := e.ownServer(t, 1, 30)[0]
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.authorize(t, e.mailSend(t, l, own, "first_contact"))

	if len(f.checks) != 1 || f.checks[0].Day != "2026-11-17" {
		t.Errorf("checks = %+v, want one on the bot's local day 2026-11-17", f.checks)
	}
}

func TestFleetServerPausedHoldsEveryActionWithoutRetry(t *testing.T) {
	f := newFakeFleet()
	e, own, _ := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	f.answer = fleetclient.CheckResult{Reason: "server_paused"}

	for i, action := range []string{"first_contact", "follow_up", "reply"} {
		d := e.authorize(t, e.mailSend(t, l, own, action))
		checkReason(t, d, "fleet_server_paused")
		if !d.RetryAt.IsZero() {
			t.Errorf("%s: RetryAt = %v, want none: only the owner lifts the pause", action, d.RetryAt)
		}
		if i == 0 {
			checkBlocked(t, e, l.ID, "fleet_server_paused")
		}
	}

	// A pause reported after Authorize still stops the send at Begin.
	s := e.mailSend(t, l, own, "first_contact")
	f.answer = fleetclient.CheckResult{Allowed: true}
	checkReason(t, e.authorize(t, s), "")
	f.answer = fleetclient.CheckResult{Reason: "server_paused"}
	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin after the server paused = %v, want ErrNotNow", err)
	}
}

func TestFleetServerCapWaitsForTheNextLocalDay(t *testing.T) {
	f := newFakeFleet()
	e, own, _ := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	f.answer = fleetclient.CheckResult{Reason: "server_cap"}

	d := e.authorize(t, e.mailSend(t, l, own, "first_contact"))

	checkReason(t, d, "fleet_server_cap")
	if next := at(17, 9, 0); !d.RetryAt.Equal(next) {
		t.Errorf("RetryAt = %v, want the next local day's window at %v", d.RetryAt, next)
	}
}

func TestOwnServerFirstContactClaimsItsSendByMessage(t *testing.T) {
	f := newFakeFleet()
	e, own, gmail := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")

	first := e.mailSend(t, l, own, "first_contact")
	checkReason(t, e.authorize(t, first), "")
	e.confirm(t, e.begin(t, first), "sent-1@example.com")
	e.advanceTo(t, t0.Add(2*time.Minute))
	for _, s := range []safety.Send{e.mailSend(t, l, own, "follow_up"), e.mailSend(t, l, gmail, "first_contact")} {
		checkReason(t, e.authorize(t, s), "")
		e.confirm(t, e.begin(t, s), "sent-2@example.com")
	}
	// The sync claims every send again; the fleet counts by the message.
	e.syncFleet(t)

	counted := serverClaim{mailServerIP, "2026-11-16", first.MessageID}
	want := []serverClaim{counted, {}, {}, counted, {}, {}}
	var got []serverClaim
	for _, c := range f.claims {
		got = append(got, serverPartOf(c))
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("claims' server parts = %+v\nwant %+v: only the own_server first contact counts, by its message", got, want)
	}
}

func TestSyncClaimsAMissedServerSend(t *testing.T) {
	f := newFakeFleet()
	e, own, _ := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.mailSend(t, l, own, "first_contact")
	checkReason(t, e.authorize(t, s), "")
	id := e.begin(t, s)
	f.down()
	e.confirm(t, id, "sent-1@example.com")

	f.fail = nil
	e.syncFleet(t)

	want := serverClaim{mailServerIP, "2026-11-16", s.MessageID}
	if len(f.claims) != 1 || serverPartOf(f.claims[0]) != want {
		t.Errorf("claims = %+v, want one counting message %d on the server", f.claims, s.MessageID)
	}
}

func TestSyncReportsAServerPauseAndTheOwnersResume(t *testing.T) {
	f := newFakeFleet()
	e, _, gmail := newFleetPoolEnv(t, f)
	second := e.addMailbox(t, "own_server", "sales2@send.example.net", 30)
	ctx := t.Context()

	// A mailbox's own bounces are not the server's business.
	if err := e.pool.Pause(ctx, gmail, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := e.pool.PauseServer(ctx, "server_refused"); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	e.syncFleet(t)

	refused := fleetclient.ServerPause{ServerIPv4: mailServerIP, Reason: "server_refused"}
	if want := []fleetclient.ServerPause{refused, refused}; !reflect.DeepEqual(f.pauses, want) {
		t.Errorf("pauses = %+v, want %+v: one per own_server mailbox paused", f.pauses, want)
	}

	if err := e.pool.Resume(ctx, gmail); err != nil {
		t.Fatalf("Resume(gmail): %v", err)
	}
	e.syncFleet(t)
	if len(f.resumes) != 0 {
		t.Errorf("resumes = %+v after a bounces pause was resumed, want none", f.resumes)
	}

	// The owner resumes one of the server's mailboxes, which lifts the
	// fleet's pause; later syncs report nothing again.
	if err := e.pool.Resume(ctx, second); err != nil {
		t.Fatalf("Resume(own_server): %v", err)
	}
	e.syncFleet(t)
	e.syncFleet(t)
	if want := []fleetclient.ServerPause{{ServerIPv4: mailServerIP}}; !reflect.DeepEqual(f.resumes, want) {
		t.Errorf("resumes = %+v, want %+v, once", f.resumes, want)
	}
	if len(f.pauses) != 2 {
		t.Errorf("pauses = %+v after later syncs, want the first two only", f.pauses)
	}
}

func TestWithoutAMailServerTheFleetHearsOfNone(t *testing.T) {
	f := newFakeFleet()
	e, own, _ := newFleetPoolEnv(t, f)
	e.set(t, "mail_server", settings.MailServer{})
	l := e.lead(t, "Example Dental", "example.com", "US")

	s := e.mailSend(t, l, own, "first_contact")
	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "sent-1@example.com")
	if err := e.pool.PauseServer(t.Context(), "blocklisted"); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	if err := e.pool.Resume(t.Context(), own); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	e.syncFleet(t)

	// Authorize and Begin each ask.
	if len(f.checks) != 2 || f.checks[0].ServerIPv4 != "" || f.checks[1].ServerIPv4 != "" {
		t.Errorf("checks = %+v, want two naming no server", f.checks)
	}
	for _, c := range f.claims {
		if serverPartOf(c) != (serverClaim{}) {
			t.Errorf("claim %+v counts on a server, want none", c)
		}
	}
	if len(f.pauses)+len(f.resumes) != 0 {
		t.Errorf("pauses %+v and resumes %+v reported, want none", f.pauses, f.resumes)
	}
	if got := e.cursor(t, "fleet_claim_cursor"); got == 0 {
		t.Error("fleet_claim_cursor did not move past the mailbox actions")
	}
}

func TestSyncRetriesAServerPauseTheFleetMissed(t *testing.T) {
	f := newFakeFleet()
	e, _, _ := newFleetPoolEnv(t, f)
	if err := e.pool.PauseServer(t.Context(), "blocklisted"); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	f.down()

	if err := e.guard.SyncFleet(t.Context()); !errors.Is(err, errDown) {
		t.Fatalf("SyncFleet with the fleet down = %v, want %v", err, errDown)
	}
	if got := e.cursor(t, "fleet_claim_cursor"); got != 0 {
		t.Errorf("fleet_claim_cursor = %d after a missed report, want 0", got)
	}

	f.fail = nil
	e.syncFleet(t)
	if want := []fleetclient.ServerPause{{ServerIPv4: mailServerIP, Reason: "blocklisted"}}; !reflect.DeepEqual(f.pauses, want) {
		t.Errorf("pauses = %+v, want %+v", f.pauses, want)
	}
}
