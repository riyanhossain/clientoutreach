package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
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

type channelsPubFixture struct {
	campaignFixture
	posts   *posts.Service
	postiz  *postiztest.Server
	secrets *secrets.Store
}

func newChannelsPubFixture(t *testing.T) channelsPubFixture {
	t.Helper()
	f := newCampaignFixture(t)
	ps := posts.New(f.db, f.settings, f.log, f.clk)
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets: %v", err)
	}
	if err := sec.Set("postiz_key", postsTestKey); err != nil {
		t.Fatalf("setting postiz key: %v", err)
	}
	pz := postiztest.New(t)
	pubs := map[string]channel.Publisher{}
	for _, net := range settings.SocialNetworks() {
		pubs[net] = postiz.New(pz.URL, sec, net, http.DefaultClient, f.clk)
	}
	cfg := f.mail.Config
	cfg.Clock = f.clk
	srv := httptest.NewServer(web.New(web.Deps{
		DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs, Clock: f.clk,
		Campaigns: f.campaigns, Email: email.New(cfg), Guard: f.guard, Messages: f.messages,
		Approvals: f.approvals, Posts: ps, PostizAPI: pz.URL, Publishers: pubs, Secrets: sec,
	}).Handler())
	t.Cleanup(srv.Close)
	f.srv = srv
	return channelsPubFixture{campaignFixture: f, posts: ps, postiz: pz, secrets: sec}
}

func (f channelsPubFixture) unresolvedPost(t *testing.T, network, body string) (ledgerID, postID, targetID int64) {
	t.Helper()
	if err := f.posts.InsertDrafts(t.Context(), "2026-11-16", []posts.Post{
		{Body: body, ScheduledAt: f.clk.Now(), Networks: []string{network}},
	}); err != nil {
		t.Fatalf("InsertDrafts: %v", err)
	}
	week, err := f.posts.Week(t.Context(), "2026-11-16")
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	p := week[len(week)-1]
	if err := f.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	_, targets, err := f.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	targetID = targets[0].ID
	ledgerID, err = f.guard.Begin(t.Context(), safety.Send{
		Channel: network, Action: "post", PostTargetID: targetID, To: network,
	})
	if err != nil {
		t.Fatalf("Begin post send: %v", err)
	}
	return ledgerID, p.ID, targetID
}

func TestUnresolvedPostIsResolvedByTheOwner(t *testing.T) {
	f := newChannelsPubFixture(t)
	if err := f.settings.SetPublishNetworks(t.Context(), []string{"bluesky", "mastodon"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	f.postiz.AddAccount(postsTestKey, "bluesky", "@northlane.example")
	f.postiz.AddAccount(postsTestKey, "mastodon", "@northlane@social.northlane.example")
	if err := f.guard.ResumeChannel(t.Context(), "bluesky"); err != nil {
		t.Fatalf("ResumeChannel bluesky: %v", err)
	}
	if err := f.guard.ResumeChannel(t.Context(), "mastodon"); err != nil {
		t.Fatalf("ResumeChannel mastodon: %v", err)
	}

	wentOutLedger, post1ID, target1ID := f.unresolvedPost(t, "bluesky", "Booking forms should fit one phone screen.")
	f.clk.Advance(2 * time.Minute)
	didNotLedger, post2ID, target2ID := f.unresolvedPost(t, "mastodon", "Fast mobile pages keep visitors from bouncing.")
	f.clk.Advance(3 * time.Minute)

	page := text(f.get(t, "/channels"))
	for _, want := range []string{
		"Bluesky post",
		"Booking forms should fit one phone screen.",
		"Mastodon post",
		"Fast mobile pages keep visitors from bouncing.",
		"It went out",
		"It did not",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("GET /channels lacks %q:\n%s", want, page)
		}
	}

	if where := redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/sent", wentOutLedger), "/channels", nil)); where != "/channels" {
		t.Fatalf("sent redirect = %q, want /channels", where)
	}
	if where := redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/not-sent", didNotLedger), "/channels", nil)); where != "/channels" {
		t.Fatalf("not-sent redirect = %q, want /channels", where)
	}

	_, t1s, err := f.posts.Get(t.Context(), post1ID)
	if err != nil || len(t1s) != 1 || t1s[0].ID != target1ID || t1s[0].Status != "handed_over" {
		t.Errorf("post 1 target after It went out = %+v, err=%v; want handed_over", t1s, err)
	}
	_, t2s, err := f.posts.Get(t.Context(), post2ID)
	if err != nil || len(t2s) != 1 || t2s[0].ID != target2ID || t2s[0].Status != "waiting" {
		t.Errorf("post 2 target after It did not = %+v, err=%v; want waiting", t2s, err)
	}
	if left, err := f.guard.Unresolved(t.Context()); err != nil || len(left) != 0 {
		t.Errorf("unresolved after both answers = %+v, err=%v; want none", left, err)
	}
	// Because Guard.Fail marked the second row failed, Begin can reuse it.
	if _, err := f.guard.Begin(t.Context(), safety.Send{Channel: "mastodon", Action: "post", PostTargetID: target2ID, To: "mastodon"}); err != nil {
		t.Errorf("Begin after It did not failed: %v", err)
	}
}

func TestUnresolvedEmailUnchanged(t *testing.T) {
	f := newChannelsPubFixture(t)
	if err := f.settings.SetPublishNetworks(t.Context(), []string{"mastodon"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	f.postiz.AddAccount(postsTestKey, "mastodon", "@northlane@social.northlane.example")
	if err := f.guard.ResumeChannel(t.Context(), "mastodon"); err != nil {
		t.Fatalf("ResumeChannel mastodon: %v", err)
	}

	emailSentID, emailSentMsg := f.unresolvedSend(t, 0)
	f.clk.Advance(2 * time.Minute)
	emailNotSentID, emailNotSentMsg := f.unresolvedSend(t, 1)
	f.clk.Advance(2 * time.Minute)
	postLedgerID, _, _ := f.unresolvedPost(t, "mastodon", "Coexisting unresolved post hand-off.")
	f.clk.Advance(3 * time.Minute)

	page := text(f.get(t, "/channels"))
	for _, want := range []string{"Example Dental 0", "Example Dental 1", "It was sent", "It was not sent", "Mastodon post", "It went out"} {
		if !strings.Contains(page, want) {
			t.Errorf("GET /channels lacks %q:\n%s", want, page)
		}
	}

	redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/sent", emailSentID), "/channels", nil))
	redirectTo(t, f.postForm(t, fmt.Sprintf("/channels/unresolved/%d/not-sent", emailNotSentID), "/channels", nil))

	if m := f.message(t, emailSentMsg); m.Status != message.StatusSent {
		t.Errorf("sent email status = %q, want sent", m.Status)
	}
	slot, err := f.guard.NextSlot(t.Context(), "email", "first_contact")
	if err != nil {
		t.Fatalf("NextSlot: %v", err)
	}
	if m := f.message(t, emailNotSentMsg); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(slot) {
		t.Errorf("not-sent email = %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, slot)
	}
	left, err := f.guard.Unresolved(t.Context())
	if err != nil || len(left) != 1 || left[0].ID != postLedgerID {
		t.Errorf("remaining unresolved = %+v, err=%v; want only post ledger %d", left, err, postLedgerID)
	}
}

func TestChannelsShowsEachNetworkAndItsStopReason(t *testing.T) {
	f := newChannelsPubFixture(t)
	if err := f.settings.SetPublishNetworks(t.Context(), []string{"bluesky", "mastodon", "linkedin"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	f.postiz.AddAccount(postsTestKey, "bluesky", "@northlane.example")
	mastodonAcc := f.postiz.AddAccount(postsTestKey, "mastodon", "@northlane@social.northlane.example")
	f.postiz.Disable(mastodonAcc)
	f.postiz.AddAccount(postsTestKey, "linkedin", "Sam Example")

	if err := f.guard.ResumeChannel(t.Context(), "bluesky"); err != nil {
		t.Fatalf("ResumeChannel bluesky: %v", err)
	}
	// One confirmed Bluesky post today against the default daily cap of 2.
	ledgerID, _, _ := f.unresolvedPost(t, "bluesky", "Posted earlier today.")
	if err := f.guard.Confirm(t.Context(), ledgerID, "postiz-1"); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := f.guard.StopChannel(t.Context(), "mastodon", "reconnect_needed"); err != nil {
		t.Fatalf("StopChannel mastodon: %v", err)
	}
	if err := f.guard.StopChannel(t.Context(), "linkedin", "publish_failed"); err != nil {
		t.Fatalf("StopChannel linkedin: %v", err)
	}

	raw := f.get(t, "/channels")
	page := text(raw)

	for _, want := range []string{
		"Social publishing",
		"Bluesky", "Working", "1 of 2", "daily cap 2",
		"Mastodon", "Stopped", "Account needs signing in again", "0 of 2",
		"LinkedIn", "A post failed on LinkedIn", "0 of 1", "daily cap 1",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("GET /channels lacks %q:\n%s", want, page)
		}
	}
	for _, rawCode := range []string{"reconnect_needed", "publish_failed", "publish_refused"} {
		if strings.Contains(page, rawCode) {
			t.Errorf("GET /channels exposes raw stop code %q:\n%s", rawCode, page)
		}
	}
	if !strings.Contains(raw, `action="/channels/mastodon/resume"`) || !strings.Contains(raw, `action="/channels/linkedin/resume"`) {
		t.Errorf("GET /channels lacks Resume forms for stopped networks:\n%s", raw)
	}

	// Resuming Mastodon while its account is disabled in Postiz is refused.
	refused := text(okBody(t, f.postForm(t, "/channels/mastodon/resume", "/channels", nil)))
	if !strings.Contains(refused, "Mastodon was not resumed") {
		t.Errorf("refused resume reads:\n%s", refused)
	}
	if st, err := f.guard.ChannelState(t.Context(), "mastodon"); err != nil || st.Status != "stopped" {
		t.Errorf("mastodon state after refused resume = %+v, err=%v; want stopped", st, err)
	}

	// Resuming LinkedIn while healthy in Postiz succeeds.
	if where := redirectTo(t, f.postForm(t, "/channels/linkedin/resume", "/channels", nil)); where != "/channels" {
		t.Fatalf("linkedin resume redirect = %q, want /channels", where)
	}
	if st, err := f.guard.ChannelState(t.Context(), "linkedin"); err != nil || st.Status != "ok" {
		t.Errorf("linkedin state after resume = %+v, err=%v; want ok", st, err)
	}
}
