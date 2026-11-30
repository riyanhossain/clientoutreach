package posts_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
)

func TestPublishedOutcomeStoresTheLink(t *testing.T) {
	ce := newCheckEnv(t, "bluesky")
	p, byNet := ce.handOver(t, "A plain post about web performance.", "bluesky")
	wantURL := "https://bsky.example/profile/bot/post/abc123"
	ce.postiz.SetOutcome(byNet["bluesky"].ExternalID, "PUBLISHED", wantURL, "")

	ce.clock.Advance(15 * time.Minute)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}

	got := ce.targetByNetwork(t, p.ID, "bluesky")
	if got.Status != "published" || got.URL != wantURL || !got.PublishedAt.Equal(baseTime) {
		t.Errorf("target = %+v, want published with URL %q and PublishedAt %v", got, wantURL, baseTime)
	}
	if out, err := ce.posts.Outstanding(t.Context()); err != nil || len(out) != 0 {
		t.Errorf("Outstanding = (%+v, %v), want empty", out, err)
	}
	if acts := ce.actions(t, actionlog.PostPublished); len(acts) != 1 || acts[0].Channel != "bluesky" {
		t.Errorf("post.published actions = %+v, want 1 for bluesky", acts)
	}
	if st, err := ce.guard.ChannelState(t.Context(), "bluesky"); err != nil || st.Status != "ok" {
		t.Errorf("ChannelState = (%+v, %v), want ok", st, err)
	}
	if alerts := ce.channelAlerts(t); len(alerts) != 0 {
		t.Errorf("channel_stopped alerts = %+v, want none", alerts)
	}
}

func TestUnsafeLinkIsNotStored(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"javascript scheme", "javascript:alert(1)"},
		{"data scheme", "data:text/html,<script>alert(1)</script>"},
		{"ftp scheme", "ftp://files.example/post/1"},
		{"scheme-relative", "//evil.example/post/1"},
		{"missing host", "https://"},
		{"embedded newline", "https://bsky.example/post/1\r\nEvil: 1"},
		{"over max length", "https://bsky.example/" + strings.Repeat("a", 2048)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubPublisher{
				name:    "bluesky",
				health:  channel.Health{Status: "ok"},
				outcome: channel.PostOutcome{Status: "published", URL: tc.raw, At: baseTime},
			}
			e, _, checker, postID := newStubCheckEnv(t, stub)
			if err := checker.Check(t.Context()); err != nil {
				t.Fatalf("Check: %v", err)
			}
			_, gotTargets, err := e.posts.Get(t.Context(), postID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if gotTargets[0].Status != "published" {
				t.Errorf("Status = %q, want published", gotTargets[0].Status)
			}
			if gotTargets[0].URL != "" {
				t.Errorf("URL = %q, want empty for unsafe link %q", gotTargets[0].URL, tc.raw)
			}
		})
	}
}

func TestFailedOutcomeStopsThatNetworkOnly(t *testing.T) {
	ce := newCheckEnv(t, "bluesky", "mastodon")
	p, byNet := ce.handOver(t, "Sharing a quick site check tip.", "bluesky", "mastodon")
	ce.postiz.SetOutcome(byNet["bluesky"].ExternalID, "ERROR", "", "token expired on Bluesky")
	mastoURL := "https://mastodon.example/@bot/99"
	ce.postiz.SetOutcome(byNet["mastodon"].ExternalID, "PUBLISHED", mastoURL, "")

	ce.clock.Advance(15 * time.Minute)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}

	bsky := ce.targetByNetwork(t, p.ID, "bluesky")
	if bsky.Status != "failed" || bsky.Error != "token expired on Bluesky" {
		t.Errorf("bluesky target = %+v, want failed with Postiz's error", bsky)
	}
	masto := ce.targetByNetwork(t, p.ID, "mastodon")
	if masto.Status != "published" || masto.URL != mastoURL {
		t.Errorf("mastodon target = %+v, want published with %q", masto, mastoURL)
	}

	stBsky, err := ce.guard.ChannelState(t.Context(), "bluesky")
	if err != nil || stBsky.Status != "stopped" || stBsky.Reason != "publish_failed" {
		t.Errorf("bluesky state = (%+v, %v), want stopped/publish_failed", stBsky, err)
	}
	stMasto, err := ce.guard.ChannelState(t.Context(), "mastodon")
	if err != nil || stMasto.Status != "ok" {
		t.Errorf("mastodon state = (%+v, %v), want ok", stMasto, err)
	}

	alerts := ce.channelAlerts(t)
	if len(alerts) != 1 {
		t.Fatalf("channel_stopped alerts = %+v, want 1", alerts)
	}
	if !strings.Contains(alerts[0].Body, "Channels") || alerts[0].Body == "publish_failed" {
		t.Errorf("alert body = %q, want plain-language instructions", alerts[0].Body)
	}
}

func TestPendingForADayCountsAsFailed(t *testing.T) {
	ce := newCheckEnv(t, "bluesky", "mastodon")
	p, _ := ce.handOver(t, "Still waiting on Postiz.", "bluesky")

	// Still pending at 24 hours: nothing changes yet.
	ce.clock.Advance(24 * time.Hour)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("Check at 24h: %v", err)
	}
	if got := ce.targetByNetwork(t, p.ID, "bluesky"); got.Status != "handed_over" {
		t.Fatalf("at 24h status = %q, want handed_over", got.Status)
	}
	if st, _ := ce.guard.ChannelState(t.Context(), "bluesky"); st.Status != "ok" {
		t.Fatalf("at 24h channel state = %+v, want ok", st)
	}

	// Past 24 hours: treated as failed and stops that network only.
	ce.clock.Advance(time.Minute)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("Check past 24h: %v", err)
	}

	got := ce.targetByNetwork(t, p.ID, "bluesky")
	if got.Status != "failed" || got.Error == "" {
		t.Errorf("past 24h target = %+v, want failed with a reason", got)
	}
	stBsky, err := ce.guard.ChannelState(t.Context(), "bluesky")
	if err != nil || stBsky.Status != "stopped" || stBsky.Reason != "publish_failed" {
		t.Errorf("bluesky state = (%+v, %v), want stopped/publish_failed", stBsky, err)
	}
	if stMasto, _ := ce.guard.ChannelState(t.Context(), "mastodon"); stMasto.Status != "ok" {
		t.Errorf("mastodon state = %+v, want ok", stMasto)
	}
	if alerts := ce.channelAlerts(t); len(alerts) != 1 {
		t.Errorf("channel_stopped alerts = %+v, want 1", alerts)
	}
}

func TestAccountNeedingSignInStopsNetworkAndAlertsOnce(t *testing.T) {
	ce := newCheckEnv(t, "bluesky", "mastodon")
	ce.postiz.Disable(ce.accIDs["bluesky"])

	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("first Check: %v", err)
	}

	stBsky, err := ce.guard.ChannelState(t.Context(), "bluesky")
	if err != nil || stBsky.Status != "stopped" || stBsky.Reason != "reconnect_needed" {
		t.Errorf("bluesky state = (%+v, %v), want stopped/reconnect_needed", stBsky, err)
	}
	if stMasto, _ := ce.guard.ChannelState(t.Context(), "mastodon"); stMasto.Status != "ok" {
		t.Errorf("mastodon state = %+v, want ok", stMasto)
	}
	alerts := ce.channelAlerts(t)
	if len(alerts) != 1 {
		t.Fatalf("alerts after first Check = %+v, want 1", alerts)
	}
	if !strings.Contains(alerts[0].Body, "Channels") || alerts[0].Body == "reconnect_needed" {
		t.Errorf("alert body = %q, want plain-language instructions", alerts[0].Body)
	}

	// Even after the owner reads the alert, a network already stopped is not
	// alerted or stopped again.
	if err := ce.notify.MarkRead(t.Context(), alerts[0].ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	ce.clock.Advance(15 * time.Minute)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("second Check: %v", err)
	}

	if got := ce.channelAlerts(t); len(got) != 1 {
		t.Errorf("alerts after second Check = %+v, want still 1", got)
	}
	if acts := ce.actions(t, actionlog.ChannelStopped); len(acts) != 1 {
		t.Errorf("channel.stopped actions = %+v, want 1", acts)
	}
}

func TestCheckNeverResumesANetwork(t *testing.T) {
	ce := newCheckEnv(t, "bluesky", "mastodon")
	if err := ce.guard.StopChannel(t.Context(), "bluesky", "reconnect_needed"); err != nil {
		t.Fatalf("StopChannel: %v", err)
	}
	resumedBefore := len(ce.actions(t, actionlog.ChannelResumed))

	// Both accounts are healthy in Postiz now, and a bluesky target reports published.
	p, byNet := ce.handOver(t, "Published while stopped.", "bluesky")
	ce.postiz.SetOutcome(byNet["bluesky"].ExternalID, "PUBLISHED", "https://bsky.example/post/ok", "")

	ce.clock.Advance(15 * time.Minute)
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}

	if got := ce.targetByNetwork(t, p.ID, "bluesky"); got.Status != "published" {
		t.Errorf("target status = %q, want published", got.Status)
	}
	st, err := ce.guard.ChannelState(t.Context(), "bluesky")
	if err != nil || st.Status != "stopped" || st.Reason != "reconnect_needed" {
		t.Errorf("bluesky state = (%+v, %v), want still stopped/reconnect_needed", st, err)
	}
	if got := len(ce.actions(t, actionlog.ChannelResumed)); got != resumedBefore {
		t.Errorf("channel.resumed count = %d, want %d (Check must never resume)", got, resumedBefore)
	}

	// A disabled network whose account is healthy stays disabled too.
	ce.postiz.AddAccount(testPostizKey, "linkedin", "bot-linkedin")
	ce.pubs["linkedin"] = postiz.New(ce.postiz.URL, ce.sec, "linkedin", &http.Client{Timeout: 5 * time.Second}, ce.clock)
	if err := ce.settings.SetPublishNetworks(t.Context(), []string{"bluesky", "mastodon", "linkedin"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	if err := ce.checker.Check(t.Context()); err != nil {
		t.Fatalf("second Check: %v", err)
	}
	if st, err := ce.guard.ChannelState(t.Context(), "linkedin"); err != nil || st.Status != "disabled" {
		t.Errorf("linkedin state = (%+v, %v), want disabled", st, err)
	}
}

func TestOutcomeReadErrorChangesNothingAndNextRunAsksAgain(t *testing.T) {
	stub := &stubPublisher{
		name:   "bluesky",
		health: channel.Health{Status: "ok"},
		err:    errors.New("postiz temporarily unavailable"),
	}
	e, g, checker, postID := newStubCheckEnv(t, stub)

	if err := checker.Check(t.Context()); err == nil {
		t.Fatal("Check with Outcome error returned nil, want error")
	}
	_, got, err := e.posts.Get(t.Context(), postID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got[0].Status != "handed_over" {
		t.Errorf("Status after read error = %q, want handed_over", got[0].Status)
	}
	if st, _ := g.ChannelState(t.Context(), "bluesky"); st.Status != "ok" {
		t.Errorf("ChannelState after read error = %+v, want ok", st)
	}

	// Next run succeeds and stores the link.
	stub.err = nil
	stub.outcome = channel.PostOutcome{Status: "published", URL: "https://bsky.example/post/retry", At: baseTime}
	if err := checker.Check(t.Context()); err != nil {
		t.Fatalf("second Check: %v", err)
	}
	_, got, err = e.posts.Get(t.Context(), postID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got[0].Status != "published" || got[0].URL != "https://bsky.example/post/retry" {
		t.Errorf("target after second Check = %+v, want published with link", got[0])
	}
}

func TestFailedOutcomeErrorIsBounded(t *testing.T) {
	stub := &stubPublisher{
		name:    "bluesky",
		health:  channel.Health{Status: "ok"},
		outcome: channel.PostOutcome{Status: "failed", Error: strings.Repeat("é", 800)},
	}
	e, _, checker, postID := newStubCheckEnv(t, stub)
	if err := checker.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}
	_, got, err := e.posts.Get(t.Context(), postID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got[0].Status != "failed" || len(got[0].Error) == 0 || len(got[0].Error) > 1000 || !utf8.ValidString(got[0].Error) {
		t.Errorf("failed error len = %d valid=%v (status=%q), want 1..1000 valid UTF-8",
			len(got[0].Error), utf8.ValidString(got[0].Error), got[0].Status)
	}
}
