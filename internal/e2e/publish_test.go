package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

func TestApprovedPostPublishesToTwoNetworks(t *testing.T) {
	p := newPublishHarness(t, nil, publishKey)
	testResp, testPage := p.postBody("/settings/connections/publishing/test", url.Values{"key": {publishKey}})
	if testResp.StatusCode != http.StatusOK || !strings.Contains(testPage, "2 connected accounts across 2 networks") {
		t.Fatalf("publishing test answered %s:\n%s", testResp.Status, testPage)
	}
	if strings.Contains(testPage, publishKey) {
		t.Fatal("Connections page leaked the Postiz key")
	}
	p.connectPublishing(publishKey, 3, "bluesky", "mastodon")
	if st := p.channelState("bluesky"); st.Status != "disabled" {
		t.Fatalf("bluesky initial state = %+v, want disabled until turned on", st)
	}
	p.turnOnNetworks("bluesky", "mastodon")
	p.runOnce()

	ps := p.weekPosts(publishWeek)
	if len(ps) != 3 {
		t.Fatalf("drafted %d posts for %s, want 3", len(ps), publishWeek)
	}
	if page := p.getBody("/posts"); !strings.Contains(page, ps[0].Body) {
		t.Fatalf("Posts screen missing drafted post %q", ps[0].Body)
	}
	p.approveWeek(publishWeek)

	// Before the first post's scheduled time, nothing reaches Postiz.
	p.advanceTo(ps[0].ScheduledAt.Add(-5 * time.Minute))
	if got := p.postiz.Created(); len(got) != 0 {
		t.Fatalf("before scheduled time, Postiz received %+v, want nothing", got)
	}

	// At its scheduled time, post 1 is handed over once per network as "now".
	p.advanceTo(ps[0].ScheduledAt)
	p.advance(5 * time.Minute)
	created := p.postiz.Created()
	if len(created) != 2 {
		t.Fatalf("Postiz received %d create calls, want 2: %+v", len(created), created)
	}
	for _, net := range []string{"bluesky", "mastodon"} {
		if !hasCreatedFor(created, publishKey, net, p.accounts[net], ps[0].Body) {
			t.Errorf("missing type=now hand-off for %s in %+v", net, created)
		}
	}

	// Postiz reports both published; posts.check records links and Posts renders them.
	tgs := p.targetsByNetwork(ps[0].ID)
	bskyURL := "https://bsky.example/profile/studio/post/1"
	mastoURL := "https://social.example/@studio/1"
	p.postiz.SetOutcome(tgs["bluesky"].ExternalID, "PUBLISHED", bskyURL, "")
	p.postiz.SetOutcome(tgs["mastodon"].ExternalID, "PUBLISHED", mastoURL, "")
	p.advance(15 * time.Minute)

	postsPage := p.getBody("/posts")
	if !strings.Contains(postsPage, bskyURL) || !strings.Contains(postsPage, mastoURL) {
		t.Errorf("Posts screen missing published links %q and %q", bskyURL, mastoURL)
	}
}

func TestUnapprovedOrMentioningPostNeverReachesPostiz(t *testing.T) {
	batch := postBatchJSON(
		"Plain draft that will be rejected by the owner.",
		"Ask @client.example how a faster mobile site helps.",
		"Clean post that will be edited back to draft.",
	)
	p := newPublishHarness(t, nil, publishKey, batch, batch, batch)
	ps := p.setupAndDraft("bluesky", "mastodon")
	if len(ps) != 3 {
		t.Fatalf("drafted %d posts, want 3", len(ps))
	}

	// Reject post 1 through Posts.
	resp, body := p.postBody(fmt.Sprintf("/posts/%d/reject", ps[0].ID), url.Values{"reason": {"off topic"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("rejecting post 1 answered %s:\n%s", resp.Status, body)
	}
	// Approve the week: skips post 1 (rejected) and post 2 (mention), approves only post 3.
	p.approveWeek(publishWeek)
	if err := p.posts.Approve(p.ctx, ps[1].ID); err == nil {
		t.Fatal("Approve accepted a post containing a mention")
	}
	// Edit post 3 through Posts so it returns to draft (never re-approved).
	resp, body = p.postBody(fmt.Sprintf("/posts/%d/edit", ps[2].ID),
		url.Values{"body": {"Revised draft waiting for approval."}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("editing post 3 answered %s:\n%s", resp.Status, body)
	}

	got := p.weekPosts(publishWeek)
	if got[0].Status != "rejected" || got[1].Status != "draft" || got[2].Status != "draft" {
		t.Fatalf("post statuses = [%s %s %s], want [rejected draft draft]",
			got[0].Status, got[1].Status, got[2].Status)
	}
	// Run across the entire week; none of the three posts ever reaches Postiz.
	for _, ts := range []time.Time{got[0].ScheduledAt, got[1].ScheduledAt, got[2].ScheduledAt} {
		p.advanceTo(ts)
		p.advance(5 * time.Minute)
	}
	if created := p.postiz.Created(); len(created) != 0 {
		t.Fatalf("Postiz received %+v, want nothing", created)
	}
}

func TestPauseAndStoppedNetworkHoldPosts(t *testing.T) {
	p := newPublishHarness(t, nil, publishKey)
	ps := p.setupAndDraft("bluesky", "mastodon")
	p.approveWeek(publishWeek)

	// Pausing the bot hands nothing over.
	p.postOK("/pause", nil)
	p.advanceTo(ps[0].ScheduledAt)
	p.advance(5 * time.Minute)
	if got := p.postiz.Created(); len(got) != 0 {
		t.Fatalf("while paused, Postiz received %+v, want nothing", got)
	}

	// Resume the bot with Bluesky stopped: only Mastodon publishes.
	p.check(p.app.Guard().StopChannel(p.ctx, "bluesky", "publish_refused"), "stopping bluesky")
	p.postOK("/resume", nil)
	p.advance(5 * time.Minute)
	tgs := p.targetsByNetwork(ps[0].ID)
	if tgs["bluesky"].Status != "waiting" || tgs["mastodon"].Status != "handed_over" {
		t.Fatalf("post 1 targets = %+v, want bluesky waiting and mastodon handed_over", tgs)
	}
	p.postiz.SetOutcome(tgs["mastodon"].ExternalID, "PUBLISHED", "https://social.example/@studio/1", "")
	p.advance(15 * time.Minute)
	p.advanceTo(ps[1].ScheduledAt)

	created := p.postiz.Created()
	if countCreatedByNetwork(created, "mastodon") != 2 || countCreatedByNetwork(created, "bluesky") != 0 {
		t.Fatalf("while bluesky stopped, created = %+v, want 2 mastodon and 0 bluesky", created)
	}
	if tgs := p.targetsByNetwork(ps[1].ID); tgs["bluesky"].Status != "waiting" || tgs["mastodon"].Status != "handed_over" {
		t.Fatalf("post 2 targets = %+v, want bluesky waiting and mastodon handed_over", tgs)
	}

	// Resuming Bluesky lets its held target publish on the next tick.
	p.turnOnNetworks("bluesky")
	p.advance(5 * time.Minute)
	if countCreatedByNetwork(p.postiz.Created(), "bluesky") != 1 {
		t.Fatalf("after resuming bluesky, created = %+v, want 1 bluesky hand-off", p.postiz.Created())
	}
}

func TestTimedOutHandOffIsNeverRetried(t *testing.T) {
	p := newPublishHarness(t, nil, publishKey)
	ps := p.setupAndDraft("bluesky", "mastodon")
	p.approveWeek(publishWeek)

	// Time out the first post's hand-off (504 Gateway Timeout -> unknown outcome).
	p.postiz.Refuse(http.StatusGatewayTimeout)
	p.advanceTo(ps[0].ScheduledAt)
	p.postiz.Refuse(0)
	// Advance past unresolvedAfter (2m) across several ticks: never retried.
	for range 3 {
		p.advance(5 * time.Minute)
	}
	if got := p.postiz.Created(); len(got) != 2 {
		t.Fatalf("after timeout and 3 ticks, Postiz saw %d calls, want 2 (no auto-retry)", len(got))
	}
	unresolved := p.unresolvedEntries()
	if len(unresolved) != 2 {
		t.Fatalf("unresolved entries = %+v, want 2", unresolved)
	}
	// CO-106: one needs_review alert per unresolved post, naming its network.
	alerts := p.alertsOf(notify.KindNeedsReview)
	if len(alerts) != 2 || !hasAlertNaming(alerts, "bluesky", ps[0].Body) || !hasAlertNaming(alerts, "mastodon", ps[0].Body) {
		t.Errorf("needs_review alerts = %+v, want one each for bluesky and mastodon without post body", alerts)
	}
	bskyLedgerID := unresolvedIDForNetwork(t, unresolved, "bluesky")
	mastoLedgerID := unresolvedIDForNetwork(t, unresolved, "mastodon")
	channelsPage := p.getBody("/channels")
	if !strings.Contains(channelsPage, fmt.Sprintf("/channels/unresolved/%d/not-sent", bskyLedgerID)) ||
		!strings.Contains(channelsPage, "It did not") {
		t.Fatalf("Channels screen missing unresolved post controls:\n%s", channelsPage)
	}

	// Owner's "It did not" hands Bluesky over again once; Mastodon stays unresolved until resolved.
	p.postOK(fmt.Sprintf("/channels/unresolved/%d/not-sent", bskyLedgerID), nil)
	p.advance(5 * time.Minute)
	p.advance(5 * time.Minute)
	if got := p.postiz.Created(); len(got) != 3 || countCreatedByNetwork(got, "bluesky") != 2 || countCreatedByNetwork(got, "mastodon") != 1 {
		t.Fatalf("after bluesky It did not, created = %+v, want 1 retry for bluesky only", got)
	}
	p.postOK(fmt.Sprintf("/channels/unresolved/%d/not-sent", mastoLedgerID), nil)
	p.advance(5 * time.Minute)
	tgs := p.targetsByNetwork(ps[0].ID)
	if tgs["bluesky"].Status != "handed_over" || tgs["mastodon"].Status != "handed_over" {
		t.Fatalf("post 1 targets = %+v, want both handed_over", tgs)
	}
	p.postiz.SetOutcome(tgs["bluesky"].ExternalID, "PUBLISHED", "https://bsky.example/profile/studio/post/1", "")
	p.postiz.SetOutcome(tgs["mastodon"].ExternalID, "PUBLISHED", "https://social.example/@studio/1", "")
	p.advance(15 * time.Minute)
	assertEditDuringHandOffRecorded(t, p, ps[1].ID, ps[1].ScheduledAt)
}

// assertEditDuringHandOffRecorded verifies CO-107: an edit while a hand-off is
// unresolved still allows "It went out" to record the target as handed over.
func assertEditDuringHandOffRecorded(t *testing.T, p *publishHarness, postID int64, scheduledAt time.Time) {
	t.Helper()
	p.postiz.Refuse(http.StatusGatewayTimeout)
	p.advanceTo(scheduledAt)
	p.postiz.Refuse(0)
	p.advance(5 * time.Minute)
	editResp, editBody := p.postBody(fmt.Sprintf("/posts/%d/edit", postID),
		url.Values{"body": {"Edited while hand-off was in flight."}})
	if editResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("mid-flight edit answered %s:\n%s", editResp.Status, editBody)
	}
	bskyMidID := unresolvedIDForNetwork(t, p.unresolvedEntries(), "bluesky")
	p.postOK(fmt.Sprintf("/channels/unresolved/%d/sent", bskyMidID), nil)
	if tg := p.targetsByNetwork(postID)["bluesky"]; tg.Status != "handed_over" {
		t.Errorf("target after mid-flight edit + It went out = %+v, want handed_over", tg)
	}
}

func TestNetworkNeedingSignInStopsAlone(t *testing.T) {
	p := newPublishHarness(t, nil, publishKey)
	ps := p.setupAndDraft("bluesky", "mastodon")
	p.approveWeek(publishWeek)

	// Disabling Bluesky in Postiz stops only Bluesky (reconnect_needed) on posts.check.
	p.postiz.Disable(p.accounts["bluesky"])
	p.advance(15 * time.Minute)
	if st := p.channelState("bluesky"); st.Status != "stopped" || st.Reason != "reconnect_needed" {
		t.Fatalf("bluesky state = %+v, want stopped/reconnect_needed", st)
	}
	if st := p.channelState("mastodon"); st.Status != "ok" {
		t.Fatalf("mastodon state = %+v, want ok", st)
	}
	if got := p.alertsOf(notify.KindChannelStopped); len(got) != 1 {
		t.Fatalf("channel_stopped alerts = %d, want 1", len(got))
	}

	// While Bluesky is stopped, Mastodon keeps publishing and resume is refused while disabled.
	p.advanceTo(ps[0].ScheduledAt)
	if got := p.postiz.Created(); countCreatedByNetwork(got, "mastodon") != 1 || countCreatedByNetwork(got, "bluesky") != 0 {
		t.Fatalf("while bluesky disabled, created = %+v, want mastodon only", got)
	}
	tgs := p.targetsByNetwork(ps[0].ID)
	p.postiz.SetOutcome(tgs["mastodon"].ExternalID, "PUBLISHED", "https://social.example/@studio/1", "")
	p.advance(15 * time.Minute)
	if resp, body := p.postBody("/channels/bluesky/resume", nil); resp.StatusCode != http.StatusOK || !strings.Contains(body, "was not resumed") {
		t.Fatalf("resuming disabled bluesky answered %s, want refusal:\n%s", resp.Status, body)
	}

	// Once Bluesky is signed in again (healthy account), the owner resumes it and its target publishes.
	p.postiz.AddAccount(publishKeyFresh, "bluesky", "Example Studio Bluesky")
	p.postiz.AddAccount(publishKeyFresh, "mastodon", "Example Studio Mastodon")
	p.connectPublishing(publishKeyFresh, 3, "bluesky", "mastodon")
	p.turnOnNetworks("bluesky")
	p.advance(5 * time.Minute)
	if countCreatedByNetwork(p.postiz.Created(), "bluesky") != 1 {
		t.Fatalf("after reconnecting bluesky, created = %+v, want 1 bluesky hand-off", p.postiz.Created())
	}

	// A failed post from Postiz also stops only its network (publish_failed) until resumed.
	tgs = p.targetsByNetwork(ps[0].ID)
	p.postiz.SetOutcome(tgs["bluesky"].ExternalID, "ERROR", "", "Session expired, sign in again")
	p.advance(15 * time.Minute)
	if st := p.channelState("bluesky"); st.Status != "stopped" || st.Reason != "publish_failed" {
		t.Fatalf("bluesky after failed post = %+v, want stopped/publish_failed", st)
	}
	if st := p.channelState("mastodon"); st.Status != "ok" {
		t.Fatalf("mastodon after bluesky failed post = %+v, want ok", st)
	}
	p.advanceTo(ps[1].ScheduledAt)
	if got := p.postiz.Created(); countCreatedByNetwork(got, "mastodon") != 2 || countCreatedByNetwork(got, "bluesky") != 1 {
		t.Fatalf("on post 2 with bluesky stopped, created = %+v, want 2 mastodon and 1 bluesky", got)
	}
	p.turnOnNetworks("bluesky")
	p.advance(5 * time.Minute)
	if countCreatedByNetwork(p.postiz.Created(), "bluesky") != 2 {
		t.Fatalf("after resuming bluesky, created = %+v, want 2 bluesky hand-offs", p.postiz.Created())
	}
}

func TestEachBotPublishesOnlyToItsOwnWorkspace(t *testing.T) {
	shared := postiztest.New(t)
	acc1Bsky := shared.AddAccount(publishKey, "bluesky", "Studio One Bluesky")
	acc1Masto := shared.AddAccount(publishKey, "mastodon", "Studio One Mastodon")
	acc2Bsky := shared.AddAccount(publishKey2, "bluesky", "Studio Two Bluesky")
	acc2LinkedIn := shared.AddAccount(publishKey2, "linkedin", "Studio Two LinkedIn")

	batch1 := postBatchJSON("Bot one shares a website tip.", "Bot one second tip.", "Bot one third tip.")
	batch2 := postBatchJSON("Bot two shares an app tip.", "Bot two second tip.", "Bot two third tip.")
	bot1 := newPublishHarness(t, shared, publishKey, batch1, batch1)
	bot2 := newPublishHarness(t, shared, publishKey2, batch2, batch2)

	// Each bot's Connections test sees only its own workspace's accounts and never leaks its key.
	_, page1 := bot1.postBody("/settings/connections/publishing/test", url.Values{"key": {publishKey}})
	if !strings.Contains(page1, "Studio One Bluesky") || !strings.Contains(page1, "Studio One Mastodon") ||
		strings.Contains(page1, "Studio Two") || strings.Contains(page1, publishKey) {
		t.Fatalf("bot 1 saw wrong workspace accounts or leaked key:\n%s", page1)
	}
	_, page2 := bot2.postBody("/settings/connections/publishing/test", url.Values{"key": {publishKey2}})
	if !strings.Contains(page2, "Studio Two Bluesky") || !strings.Contains(page2, "Studio Two LinkedIn") ||
		strings.Contains(page2, "Studio One") || strings.Contains(page2, publishKey2) {
		t.Fatalf("bot 2 saw wrong workspace accounts or leaked key:\n%s", page2)
	}

	ps1 := bot1.setupAndDraft("bluesky", "mastodon")
	ps2 := bot2.setupAndDraft("bluesky", "linkedin")
	bot1.approveWeek(publishWeek)
	bot2.approveWeek(publishWeek)
	bot1.advanceTo(ps1[0].ScheduledAt)
	bot2.advanceTo(ps2[0].ScheduledAt)

	created := shared.Created()
	if len(created) != 4 {
		t.Fatalf("shared Postiz received %d calls, want 4: %+v", len(created), created)
	}
	if !hasCreatedFor(created, publishKey, "bluesky", acc1Bsky, ps1[0].Body) ||
		!hasCreatedFor(created, publishKey, "mastodon", acc1Masto, ps1[0].Body) ||
		!hasCreatedFor(created, publishKey2, "bluesky", acc2Bsky, ps2[0].Body) ||
		!hasCreatedFor(created, publishKey2, "linkedin", acc2LinkedIn, ps2[0].Body) {
		t.Fatalf("created posts crossed workspace boundaries: %+v", created)
	}
}

func TestBotWithoutPublisherUnchanged(t *testing.T) {
	clearPublishEnv(t, t.TempDir(), "")
	cfg, err := config.Load()
	if err != nil || cfg.PostizAPI != "" {
		t.Fatalf("config.Load() = %+v, %v; want empty PostizAPI", cfg, err)
	}

	b := dentist(1, "brightsmile.example.net")
	h := newHarness(t, b)

	// Screens render unchanged and publishing routes/panels stay absent.
	for _, path := range []string{"/", "/channels", "/settings/connections", "/approvals", "/campaigns", "/leads", "/inbox"} {
		req := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "http://"+h.cfg.Addr+path, nil)
		rec := httptest.NewRecorder()
		h.app.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s answered %d, want 200", path, rec.Code)
		}
		if path == "/channels" && strings.Contains(rec.Body.String(), "Social publishing") {
			t.Error("Channels shows Social publishing without OUTREACH_POSTIZ_API")
		}
	}
	if resp := h.post("/settings/connections/publishing", url.Values{"key": {publishKey}}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST /settings/connections/publishing without PostizAPI answered %s, want 404", resp.Status)
	}

	// Email discovery, approval, send and reply flow runs unchanged.
	h.findAndDraft("10")
	if n := h.approveAll(); n != 1 {
		t.Fatalf("approved %d sequences, want 1", n)
	}
	sent := h.runUntilSent(1)
	h.mail.Deliver(replyTo(h, sent[0], b, "Yes, let us talk next week."))
	h.advance(tick)
	if n := h.approveAll(); n != 1 {
		t.Fatalf("approved %d reply drafts, want 1", n)
	}
	h.runUntilSent(2)
}
