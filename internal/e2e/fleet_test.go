package e2e

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

var gentleCare = dentist(102, "gentlecare.example.net")

func TestStopRequestReachesEveryBot(t *testing.T) {
	fh, bot1, bot2 := newFleet(t, []business{brightSmile}, []business{brightSmile})
	fh.findAndDraft(bot1)
	bot1.approveAll()
	sent := fh.runUntilSent(bot1, 1)
	bot1.mail.Deliver(replyTo(bot1.harness, sent[0], brightSmile, "Please remove me from your list."))
	fh.advance(tick) // bot 1 reads the stop and sends it to the fleet

	fh.findAndDraft(bot2) // bot 2 finds the same business at its next daily search
	if n := bot2.approveAll(); n != 1 {
		t.Fatalf("bot 2 had %d approval items, want its draft to the same business", n)
	}
	fh.advanceDays(3)

	if n := bot2.sentCount(); n != 0 {
		t.Errorf("bot 2's SMTP server received %d messages, want none", n)
	}
	if n := bot2.blocked("fleet_suppressed"); n != 1 {
		t.Errorf("bot 2 has %d sends blocked with fleet_suppressed, want 1", n)
	}
	if got := bot2.suppressions(); !slices.Contains(got, "email "+brightSmile.address()) {
		t.Errorf("bot 2's do-not-contact list = %v, want %s on it", got, brightSmile.address())
	}
}

// Bot 2's sequence waits while bot 1 holds a business: until the hold lapses
// when its lead never replied, and for good when it did.
func TestOneBotPerPersonForThirtyDays(t *testing.T) {
	fh := newFleetHarness(t)
	fh.addInstance(1, t.TempDir(), brightSmile, gentleCare)
	fh.addInstance(2, t.TempDir(), brightSmile, gentleCare)
	fh.prepare()
	bot1 := fh.createBot("Dentists east")
	fh.findAndDraft(bot1)
	bot1.approveAll()
	sent := fh.runUntilSent(bot1, 2)
	replied := sent[1]
	bot1.mail.Deliver(replyTo(bot1.harness, replied, recipient(t, replied), "Yes, this sounds useful."))
	fh.advance(tick)
	quiet, answered := recipient(t, sent[0]), recipient(t, replied)

	// Day 0: bot 2 is created and qualifies both businesses the same day.
	bot2 := fh.createBot("Dentists west")
	day := fh.clock.Now().YearDay()
	fh.findAndDraft(bot2)
	if n := bot2.approveAll(); n != 2 {
		t.Fatalf("bot 2 had %d approval items, want its drafts to both businesses", n)
	}
	fh.advanceDays(1)
	if n := bot2.blocked("fleet_held"); n != 2 || bot2.sentCount() != 0 {
		t.Fatalf("bot 2 sent %d and had %d sends blocked with fleet_held, want 0 and 2", bot2.sentCount(), n)
	}
	if first := bot2.firstBlockAt("fleet_held"); first.YearDay() != day {
		t.Errorf("bot 2 was first held on day %d, want the day bot 1 wrote, %d", first.YearDay(), day)
	}
	lapse := bot1.step(bot1.leadAt(quiet.host).ID, 1).SentAt.Add(30 * 24 * time.Hour)
	if m := bot2.step(bot2.leadAt(quiet.host).ID, 1); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(lapse) {
		t.Errorf("bot 2's first contact to %s is %q at %v, want scheduled at the lapse, %v", quiet.host, m.Status, m.ScheduledAt, lapse)
	}
	if status, reason := bot2.enrollment(quiet.host); status != "active" {
		t.Errorf("bot 2's enrolment of %s is %q (%q), want active", quiet.host, status, reason)
	}
	if status, reason := bot2.enrollment(answered.host); status != "stopped" || reason != "fleet_held" {
		t.Errorf("bot 2's enrolment of %s, which replied to bot 1, is %q (%q), want stopped (fleet_held)", answered.host, status, reason)
	}

	for bot1.sentCount() < 4 { // the unanswered lead's two follow-ups, which renew bot 1's hold
		if fh.clock.Now().After(start.Add(30 * 24 * time.Hour)) {
			t.Fatalf("bot 1 sent %d messages in a month, want both follow-ups too", bot1.sentCount())
		}
		fh.advance(2 * time.Hour)
	}
	lastToQuiet := fh.clock.Now()

	// Day 31 after bot 1's last email, with no reply: bot 2's own sequence writes.
	fh.advanceTo(lastToQuiet.Add(31*24*time.Hour), 24*time.Hour)
	m := bot2.step(bot2.leadAt(quiet.host).ID, 1)
	if m.Status != message.StatusSent || m.SentAt.Before(lastToQuiet.Add(30*24*time.Hour)) {
		t.Errorf("bot 2's first contact to %s is %q, sent at %v; want sent once bot 1's renewed hold lapsed, %v",
			quiet.host, m.Status, m.SentAt, lastToQuiet.Add(30*24*time.Hour))
	}
	if n := bot2.blocked("fleet_held"); n != 3 {
		t.Errorf("bot 2 had %d sends blocked with fleet_held, want 3: both on day 0, then %s at the first lapse", n, quiet.host)
	}

	// Day 90, with a reply: nothing from bot 2.
	fh.advanceTo(lastToQuiet.Add(90*24*time.Hour), 24*time.Hour)
	for _, raw := range bot2.mail.Sent() {
		if recipient(t, raw).host == answered.host {
			t.Errorf("bot 2 wrote to %s, which replied to bot 1", answered.host)
		}
	}
}

func TestBotsDoNotSendWhenFleetIsDown(t *testing.T) {
	var east, west []business
	for i := range 3 {
		east = append(east, dentist(int64(211+i), fmt.Sprintf("east%d.example.net", i+1)))
		west = append(west, dentist(int64(221+i), fmt.Sprintf("west%d.example.net", i+1)))
	}
	fh, bot1, bot2 := newFleet(t, east, west)
	fh.findAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()

	fh.api.setDown(true)
	fh.advanceTo(fh.clock.Now().Add(2*time.Hour), tick) // well into working hours
	for _, b := range []*bot{bot1, bot2} {
		if n := b.sentCount(); n != 0 {
			t.Errorf("bot %d sent %d messages while the fleet was down", b.slot, n)
		}
		if n := b.blocked("fleet_unreachable"); n == 0 {
			t.Errorf("bot %d recorded no send blocked with fleet_unreachable", b.slot)
		}
	}

	fh.api.setDown(false)
	for bot1.sentCount() < 3 || bot2.sentCount() < 3 {
		if fh.clock.Now().After(start.Add(5 * 24 * time.Hour)) {
			t.Fatalf("only %d and %d of 3 sends each went out after the fleet returned", bot1.sentCount(), bot2.sentCount())
		}
		before := []int{bot1.sentCount(), bot2.sentCount()}
		fh.advance(tick)
		for i, b := range []*bot{bot1, bot2} {
			if n := b.sentCount() - before[i]; n > 1 {
				t.Fatalf("one tick at %v sent %d messages from bot %d, want at most one", fh.clock.Now(), n, b.slot)
			}
		}
	}
	for _, b := range []*bot{bot1, bot2} {
		for _, raw := range b.mail.Sent() {
			if date, err := parseMail(t, raw).Header.Date(); err != nil || !inWorkingHours(date) {
				t.Errorf("bot %d sent at %v (%v), outside working hours", b.slot, date, err)
			}
		}
	}
}

func TestFleetScreenMatchesInstanceSummaries(t *testing.T) {
	fh, bot1, bot2 := newFleet(t, []business{brightSmile}, []business{gentleCare})
	fh.findAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()
	sent := fh.runUntilSent(bot1, 1)
	fh.runUntilSent(bot2, 1)
	bot1.mail.Deliver(replyTo(bot1.harness, sent[0], brightSmile, "Yes, this sounds useful. Could we talk next week?"))
	fh.advance(tick)
	fh.engine.reading("bot-1", 125, 200<<20)
	fh.engine.reading("bot-2", 340, 150<<20)
	fh.fleet.Refresh(fh.ctx)

	page := fh.body(fh.get("/"))
	sums := []fleetclient.Summary{fh.summaryOf(1), fh.summaryOf(2)}
	want := map[int][]string{1: {"12.5%", "200 MB"}, 2: {"34.0%", "150 MB"}}
	var total fleetclient.Summary
	var needs int
	for i, s := range sums {
		row := botRow(t, page, i+1)
		n := s.NeedsYou.Approvals + s.NeedsYou.Replies + s.NeedsYou.UnresolvedSends + s.NeedsYou.Alerts
		got := []string{row[1], row[3], row[4], row[5], row[6], row[7], row[8]}
		exp := []string{fmt.Sprintf("%d of %d", s.Today.EmailsSent, s.Today.EmailCapacity), fmt.Sprint(s.Today.Replies),
			fmt.Sprint(n), tokenCell(s), dollars(s.CostTodayMicros) + " of " + dollars(s.BudgetMicros),
			want[i+1][0], want[i+1][1]}
		if !slices.Equal(got, exp) {
			t.Errorf("bot %d's row (sent, replies, needs you, tokens, cost, CPU, memory) = %q, want %q", i+1, got, exp)
		}
		if s.Today.EmailsSent == 0 || s.TokensToday.In == 0 || s.CostTodayMicros == 0 {
			t.Errorf("bot %d's summary %+v shows no work; the comparison proves little", i+1, s)
		}
		total.Today.EmailsSent += s.Today.EmailsSent
		total.Today.EmailCapacity += s.Today.EmailCapacity
		total.Today.Replies += s.Today.Replies
		total.CostTodayMicros += s.CostTodayMicros
		total.BudgetMicros += s.BudgetMicros
		total.TokensToday.In += s.TokensToday.In
		total.TokensToday.Out += s.TokensToday.Out
		needs += n
	}
	tokens := total.TokensToday.In + total.TokensToday.Out
	wantStrip := map[string]string{"Waiting on you": fmt.Sprint(needs),
		"Emails sent today": fmt.Sprintf("%d of %d", total.Today.EmailsSent, total.Today.EmailCapacity),
		"Replies today":     fmt.Sprint(total.Today.Replies),
		"Model spend today": dollars(total.CostTodayMicros) + " of " + dollars(total.BudgetMicros),
		"Tokens today":      fmt.Sprint(tokens)}
	if got := strip(page); !maps.Equal(got, wantStrip) {
		t.Errorf("fleet totals = %v, want %v", got, wantStrip)
	}
}

func (fh *fleetHarness) findAndDraft(bots ...*bot) {
	fh.t.Helper()
	ran := false
	for _, b := range bots {
		resp := fh.botPost(b.slot, "/campaigns", springfieldCampaign("5"))
		if resp.StatusCode != http.StatusSeeOther {
			fh.t.Fatalf("bot %d: saving the campaign answered %s:\n%s", b.slot, resp.Status, fh.body(resp))
		}
		var jobs int
		b.check(b.db().QueryRowContext(fh.ctx, `SELECT COUNT(*) FROM jobs`).Scan(&jobs), "counting jobs")
		ran = ran || jobs > 0
	}
	if ran {
		fh.clock.Advance(24 * time.Hour)
	}
	fh.runOnce()
	fh.advance(time.Hour)
}

// runUntilSent ticks every bot every five minutes until b's SMTP server
// holds n messages, failing after two weeks of ticks.
func (fh *fleetHarness) runUntilSent(b *bot, n int) []emailtest.RawMessage {
	fh.t.Helper()
	for range 14 * 24 * 12 {
		if b.sentCount() >= n {
			return b.mail.Sent()
		}
		fh.advance(tick)
	}
	fh.t.Fatalf("bot %d's SMTP server received %d messages in two weeks of ticks, want %d", b.slot, b.sentCount(), n)
	return nil
}

// advanceDays runs every bot's queue every two hours for days days.
func (fh *fleetHarness) advanceDays(days int) {
	fh.t.Helper()
	for range days * 12 {
		fh.advance(2 * time.Hour)
	}
}

// advanceTo runs every bot's queue every step up to at, then every hour
// until working hours.
func (fh *fleetHarness) advanceTo(at time.Time, step time.Duration) {
	fh.t.Helper()
	for fh.clock.Now().Before(at) {
		fh.advance(step)
	}
	for !inWorkingHours(fh.clock.Now()) {
		fh.advance(time.Hour)
	}
}

// recipient is the business the bot's message raw went to.
func recipient(t *testing.T, raw emailtest.RawMessage) business {
	t.Helper()
	for _, b := range []business{brightSmile, gentleCare} {
		if slices.Equal(raw.To, []string{b.address()}) {
			return b
		}
	}
	t.Fatalf("a message went to %v, which no business publishes", raw.To)
	return business{}
}

// enrollment is the status and stop reason of b's enrolment of the business
// at host.
func (b *bot) enrollment(host string) (status, stopReason string) {
	b.t.Helper()
	err := b.db().QueryRowContext(b.ctx, `SELECT status, stop_reason FROM enrollments WHERE lead_id = ?`,
		b.leadAt(host).ID).Scan(&status, &stopReason)
	b.check(err, "reading an enrolment")
	return status, stopReason
}

// firstBlockAt is when b first blocked a send for reason.
func (b *bot) firstBlockAt(reason string) time.Time {
	b.t.Helper()
	var at int64
	err := b.db().QueryRowContext(b.ctx, `SELECT MIN(at) FROM actions WHERE type = 'send.blocked' AND reason = ?`,
		reason).Scan(&at)
	b.check(err, "reading the first block")
	return time.UnixMilli(at).UTC()
}
