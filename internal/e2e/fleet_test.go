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
	"github.com/riyanhossain/clientoutreach/internal/safety"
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

// Bot 2 is blocked by fleet_held, which ends its enrolment for good
// (architecture-fleet §9; re-enrolment is follow-up #150), so "may email it"
// is shown by bot 2's own guard asking the fleet about a send to the lead.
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

	// Bot 2 is created and qualifies both businesses the same day.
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

	quiet, answered := recipient(t, sent[0]), recipient(t, replied)
	for bot1.sentCount() < 4 { // the unanswered lead's two follow-ups
		if fh.clock.Now().After(start.Add(30 * 24 * time.Hour)) {
			t.Fatalf("bot 1 sent %d messages in a month, want both follow-ups too", bot1.sentCount())
		}
		fh.advance(2 * time.Hour)
	}
	lastToQuiet := fh.clock.Now()
	fh.advanceTo(lastToQuiet.Add(31*24*time.Hour), 24*time.Hour)
	if d := bot2.authorize(quiet); !d.Allowed {
		t.Errorf("31 days after bot 1's last email, bot 2's send to %s = %+v, want allowed", quiet.host, d)
	}
	fh.advanceTo(lastToQuiet.Add(90*24*time.Hour), 24*time.Hour)
	if d := bot2.authorize(answered); d.Reason != "fleet_held" {
		t.Errorf("90 days on, bot 2's send to %s, which replied to bot 1, = %+v, want fleet_held", answered.host, d)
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

// authorize asks b's guard whether a first contact to biz may go out now.
func (b *bot) authorize(biz business) safety.Decision {
	b.t.Helper()
	l := b.leadAt(biz.host)
	d, err := b.app.Guard().Authorize(b.ctx, safety.Send{Channel: "email", Action: "first_contact",
		LeadID: l.ID, MessageID: b.step(l.ID, 1).ID, To: biz.address()})
	b.check(err, "authorizing a send")
	return d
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
