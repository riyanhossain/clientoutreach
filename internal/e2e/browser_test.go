package e2e

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

func TestTwoBotsShareOneEnvironmentWithoutOverlap(t *testing.T) {
	bh, bot1, bot2 := newSharedBrowserFleet(t)
	at := bh.clock.Now().Add(-time.Hour)
	bh.seedCampaignPosts(bot1, "Speed posts", "site speed",
		liPost{"urn:li:activity:7400000000000000101", "in/ana-example", "Ana Example", "Looking for help with our clinic site speed.", at})
	bh.seedCampaignPosts(bot2, "Layout posts", "phone layout",
		liPost{"urn:li:activity:7400000000000000102", "in/ben-example", "Ben Example", "Our booking page breaks on phones.", at})
	bh.searchAndDraft(bot1, bot2)
	if n1, n2 := bot1.approveAll(), bot2.approveAll(); n1 != 1 || n2 != 1 {
		t.Fatalf("pending social approvals = (%d, %d), want (1, 1)", n1, n2)
	}

	// Pause bot 1 mid-operation so bot 2 deterministically collides with its lease.
	entered, release := make(chan struct{}), make(chan struct{})
	bh.dialer.setOnOpen(func(int) { bh.dialer.setOnOpen(nil); close(entered); <-release })
	bh.clock.Advance(tick)
	done1 := make(chan struct{})
	go func() { defer close(done1); bot1.runOnce() }()
	<-entered
	bot2.runOnce()
	if bot2.sentSocialCount("linkedin") != 0 {
		t.Fatalf("bot 2 sent while bot 1 held the environment")
	}
	close(release)
	<-done1

	bh.runUntilSocialSent(bot2, 1)
	bh.advance(time.Hour)
	if n1, n2 := bot1.sentSocialCount("linkedin"), bot2.sentSocialCount("linkedin"); n1 != 1 || n2 != 1 {
		t.Errorf("sent counts = (%d, %d), want (1, 1)", n1, n2)
	}
	if actsOK, leaseHeld := bh.bAPI.stats(); actsOK != 2 || leaseHeld == 0 {
		t.Errorf("browser API stats = (actsOK=%d, leaseHeld=%d), want 2 acts and >=1 lease_held", actsOK, leaseHeld)
	}
}

func TestSharedCapsCountBothBots(t *testing.T) {
	bh, bot1, bot2 := newSharedBrowserFleet(t)
	at := bh.clock.Now().Add(-time.Hour)
	bh.seedCampaignPosts(bot1, "East LinkedIn", "east clinics",
		liPost{"urn:li:activity:7400000000000000201", "in/ana-example", "Ana Example", "Need a clinic website.", at},
		liPost{"urn:li:activity:7400000000000000202", "in/cy-example", "Cy Example", "Need a dental site refresh.", at})
	bh.seedCampaignPosts(bot2, "West LinkedIn", "west clinics",
		liPost{"urn:li:activity:7400000000000000203", "in/ben-example", "Ben Example", "Need mobile booking pages.", at},
		liPost{"urn:li:activity:7400000000000000204", "in/dee-example", "Dee Example", "Need faster clinic pages.", at})
	bh.searchAndDraft(bot1, bot2)
	if n1, n2 := bot1.approveAll(), bot2.approveAll(); n1 != 2 || n2 != 2 {
		t.Fatalf("pending approvals = (%d, %d), want (2, 2)", n1, n2)
	}

	// Day 0 ramp cap for LinkedIn comments is 2 across both bots combined.
	day0 := bh.clock.Now().YearDay()
	for bh.clock.Now().YearDay() == day0 && bh.clock.Now().Hour() < 17 {
		bh.advance(30 * time.Minute)
	}
	if total := bot1.sentSocialCount("linkedin") + bot2.sentSocialCount("linkedin"); total != 2 {
		t.Fatalf("day 0 total comments = %d, want shared cap 2", total)
	}
	if blocked := bot1.blocked("fleet_account_cap") + bot2.blocked("fleet_account_cap"); blocked < 2 {
		t.Errorf("fleet_account_cap blocks on day 0 = %d, want at least 2", blocked)
	}

	bh.advanceTo(bh.clock.Now().Add(18*time.Hour), time.Hour)
	bh.runUntilSocialSent(bot1, 2)
	bh.runUntilSocialSent(bot2, 2)
}

func TestChallengeStopsBothBots(t *testing.T) {
	bh, bot1, bot2 := newSharedBrowserFleet(t)
	bh.allowInboxErrors = true
	at := bh.clock.Now().Add(-time.Hour)
	post1 := liPost{"urn:li:activity:7400000000000000301", "in/ana-example", "Ana Example", "Need help with our site.", at}
	bh.seedCampaignPosts(bot1, "East", "challenge east", post1)
	bh.seedCampaignPosts(bot2, "West", "challenge west",
		liPost{"urn:li:activity:7400000000000000302", "in/ben-example", "Ben Example", "Looking for web redesign help.", at})
	bh.searchAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()

	bh.dialer.setPage(linkedInPostURL(post1.urn), linkedInCheckpointHTML)
	bh.clock.Advance(tick)
	bot1.runOnce()
	if state, reason := bh.accountState(1, "linkedin"); state != "stopped" || reason != "verification" {
		t.Fatalf("account after challenge = (%q, %q), want (stopped, verification)", state, reason)
	}
	opensAfterStop := bh.dialer.openCount()

	bot2.runOnce()
	if bot2.blocked("fleet_account_stopped") < 1 || bot2.sentSocialCount("linkedin") != 0 || bh.dialer.openCount() != opensAfterStop {
		t.Fatalf("after stop: bot2 blocked=%d sent=%d extraOpens=%d",
			bot2.blocked("fleet_account_stopped"), bot2.sentSocialCount("linkedin"), bh.dialer.openCount()-opensAfterStop)
	}

	bh.dialer.setPage(linkedInPostURL(post1.urn), linkedInPostHTML(post1))
	bh.mustRedirect(bh.post("/environments/1/accounts/linkedin/check", nil), "owner sign-in check")
	if state, _ := bh.accountState(1, "linkedin"); state != "read_only" {
		t.Fatalf("account after sign-in check = %q, want read_only", state)
	}
	bh.clock.Advance(tick)
	bot2.runOnce()
	if bot2.sentSocialCount("linkedin") != 0 || bot2.blocked("fleet_account_not_live") < 1 {
		t.Fatalf("while read_only: sent=%d blocked=%d, want 0 and >=1",
			bot2.sentSocialCount("linkedin"), bot2.blocked("fleet_account_not_live"))
	}

	bh.mustRedirect(bh.post("/environments/1/accounts/linkedin/live", nil), "owner Go live")
	bh.turnOnLinkedIn(bot1)
	bh.runUntilSocialSent(bot2, 1)
	bh.runUntilSocialSent(bot1, 1)
}

func TestEachBotSeesOnlyItsOwnPeople(t *testing.T) {
	bh, bot1, bot2 := newSharedBrowserFleet(t)
	at := bh.clock.Now().Add(-time.Hour)
	bh.seedCampaignPosts(bot1, "Bot 1 LinkedIn", "bot1 people",
		liPost{"urn:li:activity:7400000000000000401", "in/ana-example", "Ana Example", "Site redesign needed.", at})
	bh.seedCampaignPosts(bot2, "Bot 2 LinkedIn", "bot2 people",
		liPost{"urn:li:activity:7400000000000000402", "in/ben-example", "Ben Example", "Mobile layout help needed.", at})
	bh.searchAndDraft(bot1, bot2)
	bot1.approveAll()
	bot2.approveAll()
	bh.runUntilSocialSent(bot1, 1)
	bh.runUntilSocialSent(bot2, 1)
	msgAt := bh.clock.Now().Add(5 * time.Minute)
	bh.setInboxThreads(
		liThread{"/messaging/thread/2-ana/", "in/ana-example", "Ana Example", msgAt,
			[]liMsg{{"urn:li:msg_message:(ana,1)", "Ana would like a quick call.", msgAt, false}}},
		liThread{"/messaging/thread/2-ben/", "in/ben-example", "Ben Example", msgAt,
			[]liMsg{{"urn:li:msg_message:(ben,1)", "Ben asks about mobile layouts.", msgAt, false}}},
		liThread{"/messaging/thread/2-owner/", "in/owner-friend", "Sam Friend", msgAt,
			[]liMsg{{"urn:li:msg_message:(owner,1)", "Dinner at seven on Friday?", msgAt, false}}},
	)
	bh.advance(30 * time.Minute)
	assertOwnInbox(t, bot1, "in/ana-example", []string{"in/ben-example", "in/owner-friend"}, "Ben asks about mobile layouts.", "Dinner at seven on Friday?")
	assertOwnInbox(t, bot2, "in/ben-example", []string{"in/ana-example", "in/owner-friend"}, "Ana would like a quick call.", "Dinner at seven on Friday?")
}

func assertOwnInbox(t *testing.T, b *bot, wantHandle string, forbiddenHandles []string, forbiddenTexts ...string) {
	t.Helper()
	var got []string
	for _, m := range b.socialMessages("linkedin") {
		if m.Direction == message.DirectionIn {
			got = append(got, m.From)
		}
		for _, text := range forbiddenTexts {
			if strings.Contains(m.Body, text) {
				t.Errorf("bot %d received forbidden message text %q", b.slot, text)
			}
		}
	}
	if !slices.Equal(got, []string{wantHandle}) {
		t.Errorf("bot %d inbound handles = %v, want [%s]", b.slot, got, wantHandle)
	}
	allLeads, err := b.leads().List(b.ctx, leads.Filter{Limit: 20})
	b.check(err, "listing leads")
	for _, l := range allLeads {
		ids, err := b.leads().Identities(b.ctx, l.ID)
		b.check(err, "listing identities")
		for _, id := range ids {
			if slices.Contains(forbiddenHandles, id.Normalized) {
				t.Errorf("bot %d has forbidden lead handle %q", b.slot, id.Normalized)
			}
		}
	}
}

func TestOwnerViewHoldsTheEnvironment(t *testing.T) {
	bh, bot1, _ := newSharedBrowserFleet(t)
	bh.allowInboxErrors = true
	bh.seedCampaignPosts(bot1, "View test", "view test",
		liPost{"urn:li:activity:7400000000000000501", "in/ana-example", "Ana Example", "Need a faster website.", bh.clock.Now().Add(-time.Hour)})
	bh.searchAndDraft(bot1)
	bot1.approveAll()

	resp := bh.openViewSocket()
	if got := echoLine(t, resp.Body.(io.ReadWriter), "ping"); got != "ping" {
		t.Fatalf("view echo = %q, want ping", got)
	}
	if len(resp.Header.Values("Set-Cookie")) != 0 {
		t.Errorf("view response carried Set-Cookie %q", resp.Header.Values("Set-Cookie"))
	}
	for _, h := range bh.view.seenHeaders() {
		if h.Get(viewKeyHeader) != browserKey(1) || len(h.Values("Cookie")) != 0 || len(h.Values("Referer")) != 0 {
			t.Errorf("browser-1 view saw key=%q cookie=%q referer=%q", h.Get(viewKeyHeader), h.Values("Cookie"), h.Values("Referer"))
		}
	}

	var ref *fleetclient.Refusal
	if _, err := bh.asBot(2).Lease(bh.ctx); !errors.As(err, &ref) || ref.Reason != "lease_held" || ref.HolderSlot != 0 {
		t.Fatalf("bot 2 Lease while view open = %v, want lease_held by holder 0", err)
	}
	opensWhileOpen := bh.dialer.openCount()
	bh.clock.Advance(tick)
	bot1.runOnce()
	if bot1.sentSocialCount("linkedin") != 0 || bh.dialer.openCount() != opensWhileOpen {
		t.Fatalf("bot 1 acted while view open: sent=%d opens=%d", bot1.sentSocialCount("linkedin"), bh.dialer.openCount()-opensWhileOpen)
	}
	if !slices.Contains(bh.fleetEvents(), "view.opened") {
		t.Errorf("fleet events = %v, want view.opened", bh.fleetEvents())
	}

	resp.Body.Close()
	select {
	case <-bh.viewDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for view to close")
	}
	if !slices.Contains(bh.fleetEvents(), "view.closed") {
		t.Errorf("fleet events = %v, want view.closed", bh.fleetEvents())
	}
	bh.runUntilSocialSent(bot1, 1)
}

func TestStopOnLinkedInReachesEveryBot(t *testing.T) {
	bh, bot1, bot2 := newSharedBrowserFleet(t)
	at := bh.clock.Now().Add(-time.Hour)
	post1 := liPost{"urn:li:activity:7400000000000000601", "in/ana-example", "Ana Example", "Looking for web help.", at}
	bh.seedCampaignPosts(bot1, "Stop east", "stop east", post1)
	bh.seedCampaignPosts(bot2, "Stop west", "stop west",
		liPost{"urn:li:activity:7400000000000000602", "in/ana-example", "Ana Example", "Also looking for mobile work.", at})
	bh.searchAndDraft(bot1, bot2)
	bot1.approveAll()
	bh.runUntilSocialSent(bot1, 1)

	bh.dialer.setPage(linkedInNotificationsURL, linkedInNotificationsHTML(liReplyCard{
		"urn:li:comment:(activity:7400000000000000601,901)", "in/ana-example", "Ana Example",
		post1.urn, "Please do not contact me again.", bh.clock.Now().Add(5 * time.Minute),
	}))
	bh.advance(30 * time.Minute)

	if n := bot2.approveAll(); n != 1 {
		t.Fatalf("bot 2 pending approvals = %d, want 1", n)
	}
	bh.advance(tick)
	bh.advance(tick)
	if bot2.sentSocialCount("linkedin") != 0 || bot2.blocked("fleet_suppressed") != 1 {
		t.Errorf("bot 2 sent=%d fleet_suppressed=%d, want 0 and 1",
			bot2.sentSocialCount("linkedin"), bot2.blocked("fleet_suppressed"))
	}
	if got := bot2.suppressions(); !slices.Contains(got, "handle in/ana-example") {
		t.Errorf("bot 2 suppressions = %v, want handle in/ana-example", got)
	}
}

func TestBotOutsideTheEnvironmentCannotLease(t *testing.T) {
	bh := newBrowserHarness(t)
	bh.addBrowserInstance(1)
	bh.addBrowserInstance(2)
	bh.prepare()
	bot1, bot2 := bh.createBot("With browser"), bh.createBot("Without browser")
	bh.setupEnvironment("Env one", "live", 1)
	bh.turnOnLinkedIn(bot1)
	bh.clock.Advance(2 * time.Hour)

	c2 := bh.asBot(2)
	if _, err := c2.Lease(bh.ctx); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("bot 2 Lease = %v, want ErrNoEnvironment", err)
	}
	if _, err := c2.Act(bh.ctx, fleetclient.Act{Slot: 2, LeaseID: "none", Network: "linkedin",
		Action: "connect", Handle: "in/ana-example", Target: "in/ana-example", Text: "Hello.", MessageID: 1}); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("bot 2 Act = %v, want ErrNoEnvironment", err)
	}
	if _, err := c2.Read(bh.ctx, fleetclient.Read{Slot: 2, LeaseID: "none", Network: "linkedin", Kind: "inbox"}); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("bot 2 Read = %v, want ErrNoEnvironment", err)
	}
	if accs, err := c2.Accounts(bh.ctx); err != nil || len(accs) != 0 {
		t.Errorf("bot 2 Accounts = %+v, %v; want empty", accs, err)
	}

	bh.botPost(2, "/channels/linkedin/resume", nil)
	if st, err := bot2.app.Guard().ChannelState(bh.ctx, "linkedin"); err != nil || st.Status == "ok" {
		t.Errorf("bot 2 linkedin state = %+v, %v; want not ok", st, err)
	}
	opensBefore := bh.dialer.openCount()
	bh.createLinkedInCampaign(bot2, "No env campaign", "web design")
	bh.searchAndDraft(bot2)
	if bh.dialer.openCount() != opensBefore {
		t.Errorf("bot 2 without an environment opened %d tabs, want 0", bh.dialer.openCount()-opensBefore)
	}
}

func TestStandaloneUnchanged(t *testing.T) {
	for _, v := range []string{"OUTREACH_FLEET_URL", "OUTREACH_FLEET_TOKEN", "OUTREACH_BOT_SLOT", "OUTREACH_OWNER_KEY"} {
		t.Setenv(v, "")
	}
	h := newHarness(t, brightSmile)
	req := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "http://"+h.cfg.Addr+"/channels", nil)
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "/channels/linkedin/") {
		t.Error("standalone Channels page offers a LinkedIn browser channel")
	}
	var browserJobs int
	h.check(h.db().QueryRowContext(h.ctx,
		`SELECT COUNT(*) FROM schedules WHERE kind IN ('inbox.browser', 'source.posts.search')`).Scan(&browserJobs), "counting schedules")
	if browserJobs != 0 {
		t.Errorf("standalone scheduled %d browser jobs, want 0", browserJobs)
	}
	h.findAndDraft("5")
	if n := h.approveAll(); n != 1 {
		t.Fatalf("standalone email approvals = %d, want 1", n)
	}
	if sent := h.runUntilSent(1); !slices.Equal(sent[0].To, []string{brightSmile.address()}) {
		t.Errorf("standalone sent to %v, want %s", sent[0].To, brightSmile.address())
	}
}

func TestFleetKeepsNoTextOrAddresses(t *testing.T) {
	logs := captureLogs(t)
	bh, bot1, _ := newSharedBrowserFleet(t)
	const (
		postCanary, commentCanary = "CANARY-POST-TEXT-771", "CANARY-COMMENT-TEXT-772"
		replyCanary, privCanary   = "CANARY-REPLY-TEXT-773", "CANARY-OWNER-PRIVATE-774"
		postURN                   = "urn:li:activity:7400000000000000771"
	)
	bh.model.setSocialBody(commentCanary)
	bh.seedCampaignPosts(bot1, "Canary", "canary phrase",
		liPost{postURN, "in/ana-example", "Ana Example", postCanary, bh.clock.Now().Add(-time.Hour)})
	bh.searchAndDraft(bot1)
	bot1.approveAll()
	bh.runUntilSocialSent(bot1, 1)

	msgAt := bh.clock.Now().Add(5 * time.Minute)
	bh.setInboxThreads(
		liThread{"/messaging/thread/2-canary-ana/", "in/ana-example", "Ana Example", msgAt, []liMsg{{"urn:li:msg_message:(ana,771)", replyCanary, msgAt, false}}},
		liThread{"/messaging/thread/2-canary-own/", "in/owner-friend", "Sam Friend", msgAt, []liMsg{{"urn:li:msg_message:(own,772)", privCanary, msgAt, false}}},
	)
	bh.advance(30 * time.Minute)
	resp := bh.openViewSocket()
	echoLine(t, resp.Body.(io.ReadWriter), "hello")
	resp.Body.Close()
	<-bh.viewDone

	bh.assertClean(logs.String(), []string{
		postCanary, commentCanary, replyCanary, privCanary,
		linkedInPostURL(postURN), "https://www.linkedin.com/messaging/thread/",
		"https://www.linkedin.com/in/", browserKey(1), fleetKey,
	})
}

func TestCommentOnWrongAuthorPostRefusedBeforeTyping(t *testing.T) {
	bh, bot1, _ := newSharedBrowserFleet(t)
	post := liPost{"urn:li:activity:7400000000000000801", "in/ana-example", "Ana Example", "Need a site.", bh.clock.Now().Add(-time.Hour)}
	bh.seedCampaignPosts(bot1, "Author check", "author check", post)
	bh.searchAndDraft(bot1)
	bot1.approveAll()

	other := post
	other.handle, other.author = "in/someone-else", "Someone Else"
	bh.dialer.setPage(linkedInPostURL(post.urn), linkedInPostHTML(other))
	bh.advance(tick)

	if bot1.sentSocialCount("linkedin") != 0 {
		t.Errorf("bot 1 sent a comment on another author's post")
	}
	if state, _ := bh.accountState(1, "linkedin"); state != "live" {
		t.Errorf("account state = %q, want still live", state)
	}
	for _, c := range bh.dialer.recordedCalls() {
		if c.Op == "Type" || c.Op == "Click" {
			t.Errorf("browser ran %+v on a wrong-author post, want nothing typed or clicked", c)
		}
	}
}

func TestChallengeDuringReadStopsReadOnlyAccount(t *testing.T) {
	bh := newBrowserHarness(t)
	bh.addBrowserInstance(1)
	bh.prepare()
	bot1 := bh.createBot("Read only bot")
	bh.setupEnvironment("Read only env", "read_only", 1)
	bh.clock.Advance(2 * time.Hour)

	bh.dialer.setPage(linkedInSearchFor("clinic redesign"), linkedInWarningHTML)
	bh.createLinkedInCampaign(bot1, "Read only search", "clinic redesign")
	bot1.runOnce()

	if state, reason := bh.accountState(1, "linkedin"); state != "stopped" || reason != "warning" {
		t.Errorf("read_only account after warning during read = (%q, %q), want (stopped, warning)", state, reason)
	}
}
