package pool_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// people returns n distinct addresses: person1@example.com onwards.
func people(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("person%d@example.com", i+1)
	}
	return out
}

// send stores a confirmed message from mailbox id to each address, at the
// clock's time, and returns the messages' ids. Each address is its own lead,
// so sending to an address again reaches the same person.
func (f fixture) send(t *testing.T, mailboxID int64, to []string) []int64 {
	t.Helper()
	ctx := t.Context()
	now := store.Ms(f.clock.Now())
	var out []int64
	for _, addr := range to {
		if _, err := f.db.ExecContext(ctx, `INSERT OR IGNORE INTO leads (kind, name, website, domain, country, city,
			segment, stage, score_reason, source, source_ref, created_at, updated_at)
			VALUES ('business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'contacted', '', 'osm', ?, 0, 0)`, addr); err != nil {
			t.Fatalf("storing the lead at %s: %v", addr, err)
		}
		res, err := f.db.ExecContext(ctx, `INSERT INTO messages (lead_id, channel, direction, to_addr, from_addr,
			subject, body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
			classification, created_at, mailbox_id)
			VALUES ((SELECT id FROM leads WHERE source = 'osm' AND source_ref = ?), 'email', 'out', ?,
			'outreach@example.com', 'Hello', 'Hi', 'sent', ?, '', '', '', 0, '', '', ?, ?)`,
			addr, addr, now, now, mailboxID)
		if err != nil {
			t.Fatalf("storing a sent message: %v", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("reading the message id: %v", err)
		}
		if _, err := f.db.ExecContext(ctx, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at,
			confirmed_at, external_id, fail_reason, mailbox_id)
			VALUES (?, 'email', 'first_contact', ?, ?, ?, '', '', ?)`, id, addr, now, now, mailboxID); err != nil {
			t.Fatalf("storing a ledger row: %v", err)
		}
		out = append(out, id)
	}
	return out
}

// record records an event of kind against mailbox id for each message, in
// order, and returns what each call paused the mailbox for.
func (f fixture) record(t *testing.T, mailboxID int64, kind string, messageIDs []int64) []string {
	t.Helper()
	var out []string
	for _, msg := range messageIDs {
		pausedFor, err := f.pool.Record(t.Context(), pool.Event{MailboxID: mailboxID, Kind: kind, MessageID: msg})
		if err != nil {
			t.Fatalf("Record(%s of message %d): %v", kind, msg, err)
		}
		out = append(out, pausedFor)
	}
	return out
}

// wantStatus fails the test unless mailbox id is in status with reason.
func (f fixture) wantStatus(t *testing.T, id int64, status, reason string) {
	t.Helper()
	if m := f.get(t, id); m.Status != status || m.PauseReason != reason {
		t.Errorf("mailbox %d is %q %q, want %q %q", id, m.Status, m.PauseReason, status, reason)
	}
}

func TestFiveBouncesOverFivePercentPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(99))

	got := f.record(t, id, "bounce", sent[:5])

	if want := []string{"", "", "", "", "bounces"}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want %q", got, want)
	}
	f.wantStatus(t, id, "paused", "bounces")
	if m := f.get(t, id); !m.PausedAt.Equal(start) {
		t.Errorf("paused at %v, want %v", m.PausedAt, start)
	}
	if got := f.actions(t); got[len(got)-1] != "mailbox.paused bounces" {
		t.Errorf("last action = %q, want mailbox.paused bounces", got[len(got)-1])
	}
	alerts, err := f.notify.List(t.Context(), true)
	if err != nil || len(alerts) != 1 || !strings.Contains(alerts[0].Title, "outreach@example.com") ||
		!strings.Contains(alerts[0].Body, "bounced") {
		t.Errorf("alerts = %+v, %v; want one naming the mailbox and saying its messages bounced", alerts, err)
	}
}

func TestBouncesAtExactlyFivePercentDoNotPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(100))

	got := f.record(t, id, "bounce", sent[:5])

	if want := []string{"", "", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want no pause", got)
	}
	f.wantStatus(t, id, "ok", "")
}

func TestFourBouncesNeverPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(4))

	got := f.record(t, id, "bounce", sent)

	if want := []string{"", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want no pause though every send bounced", got)
	}
	f.wantStatus(t, id, "ok", "")
}

func TestStopsOverThreePercentPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(166)) // 5 of 166 is 3.01%

	got := f.record(t, id, "stop", sent[:5])

	if want := []string{"", "", "", "", "stop_requests"}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want %q", got, want)
	}
	f.wantStatus(t, id, "paused", "stop_requests")
}

func TestStopsAtExactlyThreePercentDoNotPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(200))

	got := f.record(t, id, "stop", sent[:6])

	if want := []string{"", "", "", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want no pause", got)
	}
	f.wantStatus(t, id, "ok", "")
}

func TestFourStopsNeverPause(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(4))

	got := f.record(t, id, "stop", sent)

	if want := []string{"", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q, want no pause though everyone asked to stop", got)
	}
	f.wantStatus(t, id, "ok", "")
}

func TestStopsAreCountedAgainstPeopleNotSends(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(100))
	f.send(t, id, people(100)) // a follow-up to each: 200 sends, still 100 people

	got := f.record(t, id, "stop", sent[:5]) // 5% of the people, 2.5% of the sends

	if got[4] != "stop_requests" {
		t.Errorf("fifth stop paused for %q, want stop_requests", got[4])
	}
}

func TestStopsFromOnePersonCountOnce(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, slices.Repeat(people(1), 5)) // five messages to one person

	got := f.record(t, id, "stop", sent)

	if want := []string{"", "", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q; one person's stops must count once", got)
	}
	f.wantStatus(t, id, "ok", "")
	var n int
	if err := f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM mailbox_events WHERE kind = 'stop'`).
		Scan(&n); err != nil || n != 1 {
		t.Errorf("%d stop events recorded, %v; want 1", n, err)
	}
}

func TestAnyRefusalPauses(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(500))

	got := f.record(t, id, "refusal", sent[:1])

	if got[0] != "refused" {
		t.Errorf("one refusal paused for %q, want refused", got[0])
	}
	f.wantStatus(t, id, "paused", "refused")
}

// refuseNamingServer stores a message from mailbox id to address to, records
// a refusal of it that names the owner's mail server, and returns what the
// refusal paused for.
func (f fixture) refuseNamingServer(t *testing.T, mailboxID int64, to string) string {
	t.Helper()
	msg := f.send(t, mailboxID, []string{to})[0]
	pausedFor, err := f.pool.Record(t.Context(),
		pool.Event{MailboxID: mailboxID, Kind: "refusal", MessageID: msg, NamesServer: true})
	if err != nil {
		t.Fatalf("Record(refusal of message %d naming the server): %v", msg, err)
	}
	return pausedFor
}

func TestOneDomainRefusalNamingServerPausesOnlyItsMailbox(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	refused := f.add(t, ownServer("send@one.example.com"))
	other := f.add(t, ownServer("send@two.example.com"))
	elsewhere := f.add(t, gmail("outreach@example.com"))

	if got := f.refuseNamingServer(t, refused, "info@dentist.example.net"); got != "refused" {
		t.Errorf("Record paused for %q, want refused", got)
	}

	f.wantStatus(t, refused, "paused", "refused")
	f.wantStatus(t, other, "ok", "")
	f.wantStatus(t, elsewhere, "ok", "")
	// The guard reports a server pause to the fleet only from this action.
	if got := f.actions(t); slices.Contains(got, "mailbox.paused server_refused") {
		t.Errorf("actions = %q; one domain's refusal must not pause the server", got)
	}
}

func TestTwoDomainsRefusingNamingServerPauseAll(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.setMailServer(t)
	first := f.add(t, ownServer("send@one.example.com"))
	second := f.add(t, ownServer("send@two.example.com"))
	other := f.add(t, ownServer("other@two.example.com"))
	alreadyPaused := f.add(t, ownServer("paused@two.example.com"))
	elsewhere := f.add(t, gmail("outreach@example.com"))
	if err := f.pool.Pause(ctx, alreadyPaused, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	f.refuseNamingServer(t, first, "info@dentist.example.net")
	got := f.refuseNamingServer(t, second, "info@clinic.example.org")

	if got != "server_refused" {
		t.Errorf("the second domain's refusal paused for %q, want server_refused", got)
	}
	f.wantStatus(t, first, "paused", "refused") // a paused mailbox keeps its first reason
	f.wantStatus(t, second, "paused", "server_refused")
	f.wantStatus(t, other, "paused", "server_refused")
	f.wantStatus(t, alreadyPaused, "paused", "bounces")
	f.wantStatus(t, elsewhere, "ok", "")
	alerts, err := f.notify.List(ctx, true)
	if err != nil || len(alerts) != 4 {
		t.Errorf("alerts = %+v, %v; want the earlier pause and one for each mailbox the refusals paused", alerts, err)
	}
}

func TestServerWindowIsTheLastSevenDays(t *testing.T) {
	for _, c := range []struct {
		name  string
		later time.Duration
		want  string
	}{
		{"exactly seven days later the first refusal still counts", 7 * 24 * time.Hour, "server_refused"},
		{"just over seven days later it does not", 7*24*time.Hour + time.Millisecond, "refused"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.setMailServer(t)
			first := f.add(t, ownServer("send@one.example.com"))
			second := f.add(t, ownServer("send@two.example.com"))
			f.refuseNamingServer(t, first, "info@dentist.example.net")
			f.clock.Advance(c.later)

			if got := f.refuseNamingServer(t, second, "info@clinic.example.org"); got != c.want {
				t.Errorf("the second domain's refusal paused for %q, want %q", got, c.want)
			}
		})
	}
}

func TestRefusalsFromOneDomainCountOnce(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	first := f.add(t, ownServer("send@one.example.com"))
	second := f.add(t, ownServer("send@two.example.com"))
	other := f.add(t, ownServer("other@two.example.com"))

	f.refuseNamingServer(t, first, "info@dentist.example.net")
	got := f.refuseNamingServer(t, second, "Owner@Dentist.Example.NET") // another person at the same domain

	if got != "refused" {
		t.Errorf("a second refusal from one domain paused for %q, want refused", got)
	}
	f.wantStatus(t, second, "paused", "refused")
	f.wantStatus(t, other, "ok", "")
}

func TestResumeStartsTheServerWindowAgain(t *testing.T) {
	f := newFixture(t)
	f.setMailServer(t)
	first := f.add(t, ownServer("send@one.example.com"))
	second := f.add(t, ownServer("send@two.example.com"))
	other := f.add(t, ownServer("other@two.example.com"))
	f.refuseNamingServer(t, first, "info@dentist.example.net")
	f.clock.Advance(time.Hour)
	if err := f.pool.Resume(t.Context(), first); err != nil {
		t.Fatalf("Resume: %v", err)
	}

	got := f.refuseNamingServer(t, second, "info@clinic.example.org") // the second domain in 7 days, the first since the resume

	if got != "refused" {
		t.Errorf("a refusal after the resume paused for %q; refusals before the resume must not count", got)
	}
	f.wantStatus(t, first, "ok", "")
	f.wantStatus(t, second, "paused", "refused")
	f.wantStatus(t, other, "ok", "")
}

func TestWindowStartsAtResume(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(99))
	f.record(t, id, "bounce", sent[:5])
	f.clock.Advance(time.Hour)
	if err := f.pool.Resume(ctx, id); err != nil {
		t.Fatalf("Resume: %v", err)
	}

	got := f.record(t, id, "bounce", sent[5:6]) // the sixth in 7 days, the first since the resume

	if got[0] != "" {
		t.Errorf("a bounce after the resume paused for %q; bounces before the resume must not count", got[0])
	}
	f.wantStatus(t, id, "ok", "")
}

func TestWindowIsTheLastSevenDays(t *testing.T) {
	for _, c := range []struct {
		name  string
		later time.Duration
		want  string
	}{
		{"exactly seven days later the first bounces still count", 7 * 24 * time.Hour, "bounces"},
		{"just over seven days later they do not", 7*24*time.Hour + time.Millisecond, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			id := f.add(t, gmail("outreach@example.com"))
			sent := f.send(t, id, people(5))
			f.record(t, id, "bounce", sent[:4])
			f.clock.Advance(c.later)

			if got := f.record(t, id, "bounce", sent[4:]); got[0] != c.want {
				t.Errorf("fifth bounce paused for %q, want %q", got[0], c.want)
			}
		})
	}
}

func TestRecordingAnEventTwiceCountsItOnce(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))
	sent := f.send(t, id, people(10))

	got := f.record(t, id, "bounce", []int64{sent[0], sent[1], sent[2], sent[3], sent[3]})

	if want := []string{"", "", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("Record paused for %q; the repeated bounce must count once", got)
	}
	f.wantStatus(t, id, "ok", "")
}
