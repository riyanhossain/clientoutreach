package web_test

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

func TestChannelsShowsEffectiveCapDuringRamp(t *testing.T) {
	f := newCampaignFixture(t)
	if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("resuming email: %v", err)
	}
	// Day 7 of the default ramp from 5 to 20 a day over 21 days allows 10.
	if err := f.settings.Set(t.Context(), "ramp_started_at", t0.AddDate(0, 0, -7)); err != nil {
		t.Fatalf("setting ramp start: %v", err)
	}
	for i := range 3 {
		f.confirmedSend(t, i, t0.Add(-time.Duration(i+1)*time.Hour))
	}
	f.confirmedSend(t, 3, t0.AddDate(0, 0, -1)) // yesterday's does not count

	page := text(f.get(t, "/channels"))

	for _, want := range []string{"Email is working. 3 of 10 first contacts sent today.",
		"Today's cap 10 Ramping up: 10 of 20 per day"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
}

func TestChannelsRampingTextOnlyDuringRamp(t *testing.T) {
	cases := []struct {
		name     string
		started  time.Time
		firstCap int // the configured first-contact cap; 0 keeps the default 20
		want     string
		ramping  bool
	}{
		{"during the ramp", t0.AddDate(0, 0, -7), 0, "Today's cap 10 Ramping up: 10 of 20 per day", true},
		{"after the ramp", t0.AddDate(0, 0, -21), 0, "Today's cap 20 ", false},
		// The ramp's end of 20 is below the configured 30, but the ramp is over.
		{"after the ramp, under a higher configured cap", t0.AddDate(0, 0, -21), 30, "Today's cap 20 ", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newCampaignFixture(t)
			if err := f.settings.Set(t.Context(), "ramp_started_at", c.started); err != nil {
				t.Fatalf("setting ramp start: %v", err)
			}
			if c.firstCap > 0 {
				err := f.settings.Set(t.Context(), "caps", []settings.Cap{{Channel: "email", Action: "first_contact", PerDay: c.firstCap}})
				if err != nil {
					t.Fatalf("setting caps: %v", err)
				}
			}

			page := text(f.get(t, "/channels"))

			if !strings.Contains(page, c.want) || strings.Contains(page, "Ramping up") != c.ramping {
				t.Errorf("page lacks %q or has the wrong ramp-up note (want it: %v):\n%s", c.want, c.ramping, page)
			}
		})
	}
}

func TestChannelsPageCountsBouncesAndStopRequestsByDay(t *testing.T) {
	f := newCampaignFixture(t)
	lead := f.addLead(t, 0)
	f.inbound(t, lead, "bounce", t0.AddDate(0, 0, -1))
	f.inbound(t, lead, "bounce", t0)
	f.inbound(t, lead, "stop", t0)
	f.inbound(t, lead, "bounce", t0.AddDate(0, 0, -14)) // outside the 14 days

	page := f.get(t, "/channels")

	// Thirteen days without, then yesterday and today, then the total.
	if row := element(t, page, "tr", ">Bounces<"); !strings.HasSuffix(row, " 0 1 1 2") {
		t.Errorf("bounces row %q, want 1 yesterday, 1 today and 2 in all", row)
	}
	if row := element(t, page, "tr", ">Stop requests<"); !strings.HasSuffix(row, " 0 0 1 1") {
		t.Errorf("stop requests row %q, want 1 today and 1 in all", row)
	}
}

func TestTestConnectionCallsHealthAndSendsNothing(t *testing.T) {
	f := newCampaignFixture(t)

	works := text(okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil)))
	f.mail.RejectLogin()
	fails := text(okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil)))

	if !strings.Contains(works, "The connection works.") {
		t.Errorf("a working mailbox reads:\n%s", works)
	}
	if !strings.Contains(fails, "The connection failed:") {
		t.Errorf("a refused login reads:\n%s", fails)
	}
	if sent := f.mail.Sent(); len(sent) != 0 {
		t.Errorf("the fake SMTP server received %d messages, want none", len(sent))
	}
}

func TestResolveUnresolvedAsSentAndAsNotSent(t *testing.T) {
	f := newCampaignFixture(t)
	sentID, sentMsg := f.unresolvedSend(t, 0)
	f.clk.Advance(2 * time.Minute) // the guard's minimum gap between sends
	notSentID, notSentMsg := f.unresolvedSend(t, 1)
	f.clk.Advance(3 * time.Minute) // both are now unresolved

	page := text(f.get(t, "/channels"))
	for _, want := range []string{"Check your Sent folder", "Example Dental 0", "Example Dental 1"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}

	redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/sent", sentID), "/channels", nil))
	redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/not-sent", notSentID), "/channels", nil))

	if m := f.message(t, sentMsg); m.Status != message.StatusSent {
		t.Errorf("message said to be sent has status %q, want sent", m.Status)
	}
	slot, err := f.guard.NextSlot(t.Context(), "email", "first_contact")
	if err != nil {
		t.Fatalf("next slot: %v", err)
	}
	if m := f.message(t, notSentMsg); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(slot) {
		t.Errorf("message said not to be sent is %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, slot)
	}
	if left, err := f.guard.Unresolved(t.Context()); err != nil || len(left) != 0 {
		t.Errorf("unresolved after both answers: %+v, %v; want none", left, err)
	}
}

func TestResumeChannel(t *testing.T) {
	f := newCampaignFixture(t)
	if err := f.guard.StopChannel(t.Context(), "email", "Too many bounces today"); err != nil {
		t.Fatalf("stopping email: %v", err)
	}
	if page := text(f.get(t, "/channels")); !strings.Contains(page, "Too many bounces today") {
		t.Errorf("a stopped channel's page lacks the reason:\n%s", page)
	}

	if where := redirectTo(t, f.postForm(t, "/channels/email/resume", "/channels", url.Values{})); where != "/channels" {
		t.Errorf("redirected to %q, want /channels", where)
	}

	state, err := f.guard.ChannelState(t.Context(), "email")
	if err != nil || state.Status != "ok" {
		t.Errorf("email state after resume: %+v, %v; want ok", state, err)
	}
}

func TestTurnOnEmailShownWhenDisabledAndHealthy(t *testing.T) {
	f := newCampaignFixture(t)

	before := f.get(t, "/channels")
	tested := okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil))

	if strings.Contains(before, "Turn on email") {
		t.Errorf("an untested disabled channel offers Turn on email:\n%s", text(before))
	}
	if !strings.Contains(text(before), "Add a mailbox on the Connections screen, then use Test connection.") {
		t.Errorf("an untested disabled channel lacks the Connections line:\n%s", text(before))
	}
	if !strings.Contains(tested, `<form method="post" action="/channels/email/resume"><button class="btn primary">Turn on email</button></form>`) {
		t.Errorf("a healthy disabled channel has no Turn on email posting to /channels/email/resume:\n%s", tested)
	}
}

func TestTurnOnEmailMakesChannelOK(t *testing.T) {
	f := newCampaignFixture(t)
	send := safety.Send{Channel: "email", Action: "first_contact", LeadID: f.addLead(t, 0), To: "owner@dental.example.com"}
	send.MessageID = f.outbound(t, send.LeadID)
	if d := f.authorize(t, send); d.Reason != "channel_stopped" {
		t.Fatalf("before turning email on, Authorize says %+v; want channel_stopped", d)
	}

	if where := redirectTo(t, f.postForm(t, "/channels/email/resume", "/channels", url.Values{})); where != "/channels" {
		t.Errorf("redirected to %q, want /channels", where)
	}

	if state, err := f.guard.ChannelState(t.Context(), "email"); err != nil || state.Status != "ok" {
		t.Errorf("email state after turning it on: %+v, %v; want ok", state, err)
	}
	if d := f.authorize(t, send); d.Reason == "channel_stopped" {
		t.Errorf("after turning email on, Authorize still refuses with channel_stopped")
	}
}

func TestTurnOnEmailRefusedWithoutHealthyChannel(t *testing.T) {
	f := newCampaignFixture(t).withEmail(t, email.Config{}) // secrets.env is empty

	page := text(okBody(t, f.postForm(t, "/channels/email/resume", "/channels", url.Values{})))

	if !strings.Contains(page, "Email was not turned on: email address, login or app password is not set.") {
		t.Errorf("a refused turn-on reads:\n%s", page)
	}
	if strings.Contains(page, "Turn on email") {
		t.Errorf("an unconfigured channel offers Turn on email:\n%s", page)
	}
	if state, err := f.guard.ChannelState(t.Context(), "email"); err != nil || state.Status != "disabled" {
		t.Errorf("email state after a refused turn-on: %+v, %v; want disabled", state, err)
	}
}

func TestChannelsLinksToConnections(t *testing.T) {
	f := newCampaignFixture(t).withEmail(t, email.Config{})
	link := `<a href="/settings/connections">Connections</a>`

	for name, page := range map[string]string{
		"page":            f.get(t, "/channels"),
		"test connection": okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil)),
	} {
		if !strings.Contains(page, link) {
			t.Errorf("the %s of an email that is not set up has no link to the Connections screen:\n%s", name, text(page))
		}
	}
	if page := text(okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil))); !strings.Contains(page, "Mailboxes are added and tested on the Connections screen.") {
		t.Errorf("the test-connection message for an unset-up email reads:\n%s", page)
	}
}

func TestChannelsNeverMentionsAFile(t *testing.T) {
	f := newCampaignFixture(t).withEmail(t, email.Config{})
	if err := f.guard.StopChannel(t.Context(), "email", "Too many bounces today"); err != nil {
		t.Fatalf("stopping email: %v", err)
	}
	healthy := newCampaignFixture(t)

	pages := map[string]string{
		"stopped page":    f.get(t, "/channels"),
		"test connection": okBody(t, f.postForm(t, "/channels/email/test", "/channels", nil)),
		"refused turn-on": okBody(t, f.postForm(t, "/channels/email/resume", "/channels", url.Values{})),
		"untested page":   healthy.get(t, "/channels"),
		"healthy test":    okBody(t, healthy.postForm(t, "/channels/email/test", "/channels", nil)),
	}
	for name, page := range pages {
		if strings.Contains(page, "secrets.env") {
			t.Errorf("the %s mentions secrets.env:\n%s", name, text(page))
		}
	}
	if page := text(pages["untested page"]); !strings.Contains(page, "Passwords are kept in the bot's own store and are never shown.") {
		t.Errorf("the password line reads:\n%s", page)
	}
}

// withEmail returns f served by a dashboard whose email channel uses cfg.
func (f campaignFixture) withEmail(t *testing.T, cfg email.Config) campaignFixture {
	t.Helper()
	cfg.Clock = f.clk
	f.srv = httptest.NewServer(web.New(web.Deps{DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs, Clock: f.clk,
		Campaigns: f.campaigns, Email: email.New(cfg), Guard: f.guard, Messages: f.messages,
		Approvals: approval.New(f.db, f.settings, f.log, f.clk)}).Handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f campaignFixture) authorize(t *testing.T, s safety.Send) safety.Decision {
	t.Helper()
	d, err := f.guard.Authorize(t.Context(), s)
	if err != nil {
		t.Fatalf("authorizing: %v", err)
	}
	return d
}

// confirmedSend stores a first contact to the i-th lead whose send began
// and was confirmed at at.
func (f campaignFixture) confirmedSend(t *testing.T, i int, at time.Time) {
	t.Helper()
	id := f.outbound(t, f.addLead(t, i))
	_, err := f.db.ExecContext(t.Context(), `INSERT INTO send_ledger
		(message_id, channel, action, to_addr, intent_at, confirmed_at, external_id, fail_reason)
		VALUES (?, 'email', 'first_contact', 'owner@dental.example.com', ?, ?, '', '')`, id, store.Ms(at), store.Ms(at))
	if err != nil {
		t.Fatalf("storing a confirmed send: %v", err)
	}
}

// unresolvedSend begins a first contact to the i-th lead through the guard
// and never confirms or fails it.
func (f campaignFixture) unresolvedSend(t *testing.T, i int) (ledgerID, messageID int64) {
	t.Helper()
	lead := f.addLead(t, i)
	messageID = f.outbound(t, lead)
	ledgerID, err := f.guard.Begin(t.Context(), safety.Send{Channel: "email", Action: "first_contact", LeadID: lead,
		MessageID: messageID, To: "owner@dental.example.com"})
	if err != nil {
		t.Fatalf("beginning a send: %v", err)
	}
	return ledgerID, messageID
}

func (f campaignFixture) outbound(t *testing.T, leadID int64) int64 {
	t.Helper()
	id, err := f.messages.Insert(t.Context(), message.Message{LeadID: leadID, Channel: "email", Direction: "out",
		StepNo: 1, To: "owner@dental.example.com", From: "outreach@example.com", Subject: "Your booking page",
		Body: "Hello", Status: message.StatusSending})
	if err != nil {
		t.Fatalf("storing an outbound message: %v", err)
	}
	return id
}

// inbound stores a reply from leadID classified as class and received at at.
func (f campaignFixture) inbound(t *testing.T, leadID int64, class string, at time.Time) {
	t.Helper()
	id, err := f.messages.Insert(t.Context(), message.Message{LeadID: leadID, Channel: "email", Direction: "in",
		To: "outreach@example.com", From: "owner@dental.example.com", Subject: "Re: Your booking page",
		Body: "Reply", Status: message.StatusReceived, Classification: class})
	if err != nil {
		t.Fatalf("storing an inbound message: %v", err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE messages SET created_at = ? WHERE id = ?`, store.Ms(at), id); err != nil {
		t.Fatalf("dating an inbound message: %v", err)
	}
}

func (f campaignFixture) message(t *testing.T, id int64) message.Message {
	t.Helper()
	m, err := f.messages.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("getting message %d: %v", id, err)
	}
	return m
}

func TestGrowAudienceCannotTurnEmailOn(t *testing.T) {
	f := newCampaignFixture(t) // the mailbox answers, so only the goal refuses
	if err := f.settings.SetBot(t.Context(), "Example bot", "grow_audience"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}

	page := text(okBody(t, f.postForm(t, "/channels/email/resume", "/channels", url.Values{})))

	if !strings.Contains(page, "Email stays off: this bot's goal is to grow an audience, which uses posts and replies, not cold email.") {
		t.Errorf("a refused turn-on reads:\n%s", page)
	}
	if state, err := f.guard.ChannelState(t.Context(), "email"); err != nil || state.Status != "disabled" {
		t.Errorf("email state after a refused turn-on: %+v, %v; want disabled", state, err)
	}
}
