package posts_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestApprovedPostGoesToEachNetworkOnce(t *testing.T) {
	r := newRunEnv(t)
	first := r.approved(t, "First note from the studio.", baseTime.Add(-2*time.Hour), "bluesky", "mastodon")
	second := r.approved(t, "Second note from the studio.", baseTime.Add(-time.Hour), "bluesky", "mastodon")

	r.tick(t)
	// A second tick at once: the guard's gap holds each network back.
	r.tick(t)
	want := []string{"bluesky: First note from the studio.", "mastodon: First note from the studio."}
	if got := r.created(); !slices.Equal(got, want) {
		t.Fatalf("handed over after the first ticks = %q, want %q (one post per network per tick)", got, want)
	}
	for range 2 {
		r.clock.Advance(5 * time.Minute)
		r.tick(t)
	}
	want = append(want, "bluesky: Second note from the studio.", "mastodon: Second note from the studio.")
	if got := r.created(); !slices.Equal(got, want) {
		t.Fatalf("handed over = %q, want %q", got, want)
	}
	for _, id := range []int64{first, second} {
		for _, net := range []string{"bluesky", "mastodon"} {
			if tg := r.target(t, id, net); tg.Status != "handed_over" || tg.ExternalID == "" {
				t.Errorf("post %d on %s = %s with id %q, want handed_over with Postiz's id", id, net, tg.Status, tg.ExternalID)
			}
		}
	}
	if got := len(r.actions(t, actionlog.SendSucceeded)); got != 4 {
		t.Errorf("%d send.succeeded actions, want 4", got)
	}
	if open, err := r.guard.Unresolved(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("Unresolved = %+v, %v; want none", open, err)
	}
}

func TestDraftOrRejectedPostIsNeverHandedOver(t *testing.T) {
	r := newRunEnv(t)
	// insertOne finds the latest-scheduled post, so posts go in in time order.
	at := baseTime.Add(-time.Hour)
	r.approved(t, "An approved post that goes first.", at.Add(-time.Hour), "bluesky")
	r.insertOne(t, "2026-12-07", draftPost("A draft the owner has not approved.", at, "bluesky"))
	rejected, _ := r.insertOne(t, "2026-12-07", draftPost("A post the owner rejected.", at, "mastodon"))
	if err := r.posts.Reject(t.Context(), rejected.ID, "not this week"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	edited := r.approved(t, "An approved post the owner edits.", at, "mastodon")
	// The owner edits the second post back to a draft while the first is
	// being handed over, after the tick read what is due.
	r.pubs["bluesky"] = beforePublish{Publisher: r.pubs["bluesky"], fn: func() {
		if err := r.posts.Edit(t.Context(), edited, "An approved post the owner edited."); err != nil {
			t.Errorf("Edit: %v", err)
		}
	}}

	r.tick(t)

	want := []string{"bluesky: An approved post that goes first."}
	if got := r.created(); !slices.Equal(got, want) {
		t.Errorf("handed over = %q, want only %q", got, want)
	}
	if status, targets := r.statuses(t, edited); status != "draft" || targets["mastodon"] != "waiting" {
		t.Errorf("edited post = %s with targets %v, want a draft still waiting", status, targets)
	}
}

func TestPostThatNowFailsTheRulesIsCancelled(t *testing.T) {
	r := newRunEnv(t)
	id := r.approved(t, "New clinic work: https://work.example.net/clinic", baseTime.Add(-time.Hour), "bluesky", "mastodon")
	// The owner removed the portfolio site the post links to.
	r.setProfile(t, settings.OwnerProfile{Name: "Alex Example", BookingURL: "https://cal.example.org/alex"})

	r.tick(t)

	if got := r.created(); len(got) != 0 {
		t.Errorf("handed over = %q, want nothing", got)
	}
	status, targets := r.statuses(t, id)
	if status != "cancelled" || targets["bluesky"] != "cancelled" || targets["mastodon"] != "cancelled" {
		t.Errorf("post = %s with targets %v, want it and every target cancelled", status, targets)
	}
	if got := len(r.actions(t, actionlog.PostCancelled)); got != 1 {
		t.Errorf("%d post.cancelled actions, want 1", got)
	}
}

func TestPostThatNowFailsAfterAHandOffFailsItsOtherTarget(t *testing.T) {
	r := newRunEnv(t)
	if err := r.guard.StopChannel(t.Context(), "mastodon", "publish_refused"); err != nil {
		t.Fatalf("StopChannel: %v", err)
	}
	id := r.approved(t, "New clinic work: https://work.example.net/clinic", baseTime.Add(-time.Hour), "bluesky", "mastodon")
	r.tick(t) // bluesky takes it; the stopped mastodon waits
	if err := r.guard.ResumeChannel(t.Context(), "mastodon"); err != nil {
		t.Fatalf("ResumeChannel: %v", err)
	}
	r.setProfile(t, settings.OwnerProfile{Name: "Alex Example", BookingURL: "https://cal.example.org/alex"})
	r.clock.Advance(5 * time.Minute)

	r.tick(t)

	want := []string{"bluesky: New clinic work: https://work.example.net/clinic"}
	if got := r.created(); !slices.Equal(got, want) {
		t.Errorf("handed over = %q, want only %q", got, want)
	}
	status, targets := r.statuses(t, id)
	if status != "approved" || targets["bluesky"] != "handed_over" || targets["mastodon"] != "failed" {
		t.Errorf("post = %s with targets %v, want approved, bluesky handed_over and mastodon failed", status, targets)
	}
	if tg := r.target(t, id, "mastodon"); !strings.Contains(tg.Error, "not the booking link") {
		t.Errorf("mastodon target error = %q, want the rule it now breaks", tg.Error)
	}
}

func TestUnknownOutcomeIsNeverRetried(t *testing.T) {
	r := newRunEnv(t)
	id := r.approved(t, "A note whose hand-off goes unanswered.", baseTime.Add(-time.Hour), "bluesky")
	r.postiz.Refuse(http.StatusBadGateway) // a 5xx: Postiz may have taken it

	r.tick(t)
	r.postiz.Refuse(0)
	for range 3 {
		r.clock.Advance(5 * time.Minute)
		r.tick(t)
	}

	if got := r.created(); len(got) != 1 {
		t.Errorf("create calls = %q, want exactly one", got)
	}
	tg := r.target(t, id, "bluesky")
	if tg.Status != "waiting" {
		t.Errorf("target = %s, want it left waiting for the owner", tg.Status)
	}
	open, err := r.guard.Unresolved(t.Context())
	if err != nil {
		t.Fatalf("Unresolved: %v", err)
	}
	if len(open) != 1 || open[0].PostTargetID != tg.ID {
		t.Errorf("Unresolved = %+v, want the one open hand-off of target %d", open, tg.ID)
	}
	if st, err := r.guard.ChannelState(t.Context(), "bluesky"); err != nil || st.Status != "ok" {
		t.Errorf("bluesky = %+v, %v; want it still on", st, err)
	}
}

func TestRefusalStopsThatNetworkOnly(t *testing.T) {
	r := newRunEnv(t)
	r.postiz.Disable(r.accounts["bluesky"])
	first := r.approved(t, "First note from the studio.", baseTime.Add(-2*time.Hour), "bluesky", "mastodon")
	second := r.approved(t, "Second note from the studio.", baseTime.Add(-time.Hour), "bluesky", "mastodon")

	r.tick(t)
	r.clock.Advance(5 * time.Minute)
	r.tick(t)

	want := []string{"mastodon: First note from the studio.", "mastodon: Second note from the studio."}
	if got := r.created(); !slices.Equal(got, want) {
		t.Errorf("handed over = %q, want %q", got, want)
	}
	if _, targets := r.statuses(t, first); targets["bluesky"] != "failed" || targets["mastodon"] != "handed_over" {
		t.Errorf("first post's targets = %v, want bluesky failed and mastodon handed_over", targets)
	}
	if _, targets := r.statuses(t, second); targets["bluesky"] != "waiting" || targets["mastodon"] != "handed_over" {
		t.Errorf("second post's targets = %v, want bluesky waiting and mastodon handed_over", targets)
	}
	if st, err := r.guard.ChannelState(t.Context(), "bluesky"); err != nil || st.Status != "stopped" || st.Reason != "publish_refused" {
		t.Errorf("bluesky = %+v, %v; want stopped for publish_refused", st, err)
	}
	if st, err := r.guard.ChannelState(t.Context(), "mastodon"); err != nil || st.Status != "ok" {
		t.Errorf("mastodon = %+v, %v; want it still on", st, err)
	}
	if got := r.alerts(t, notify.KindChannelStopped); got != 1 {
		t.Errorf("%d channel_stopped alerts, want 1", got)
	}
	if open, err := r.guard.Unresolved(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("Unresolved = %+v, %v; want none: the refusal is recorded as failed", open, err)
	}
}

func TestPausedBotHandsOverNothing(t *testing.T) {
	r := newRunEnv(t)
	id := r.approved(t, "A note while the bot is paused.", baseTime.Add(-time.Hour), "bluesky", "mastodon")
	if err := r.settings.Set(t.Context(), "paused", true); err != nil {
		t.Fatalf("pausing: %v", err)
	}

	r.tick(t)

	if got := r.created(); len(got) != 0 {
		t.Errorf("handed over = %q, want nothing", got)
	}
	if _, targets := r.statuses(t, id); targets["bluesky"] != "waiting" || targets["mastodon"] != "waiting" {
		t.Errorf("targets = %v, want both left waiting", targets)
	}
	blocked := r.actions(t, actionlog.SendBlocked)
	if len(blocked) != 2 || blocked[0].Reason != "paused" || blocked[1].Reason != "paused" {
		t.Errorf("send.blocked = %+v, want one paused refusal per network", blocked)
	}
}

func TestNothingGoesOutBeforeItsTimeOrAfterItsWeek(t *testing.T) {
	r := newRunEnv(t)
	lastWeek := r.approved(t, "A post from last week.", time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC), "bluesky")
	r.approved(t, "A post for Wednesday.", time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC), "bluesky")

	r.tick(t) // Monday noon: last week has ended and Wednesday's post is not due

	if got := r.created(); len(got) != 0 {
		t.Fatalf("handed over on Monday = %q, want nothing", got)
	}
	r.clock.Advance(48 * time.Hour)
	r.tick(t)
	want := []string{"bluesky: A post for Wednesday."}
	if got := r.created(); !slices.Equal(got, want) {
		t.Errorf("handed over on Wednesday = %q, want %q", got, want)
	}
	if tg := r.target(t, lastWeek, "bluesky"); tg.Status != "waiting" {
		t.Errorf("last week's target = %s, never handed over", tg.Status)
	}
}

func TestHandOffIsAlwaysTypeNow(t *testing.T) {
	r := newRunEnv(t)
	r.approved(t, "A post handed over after its time.", baseTime.Add(-3*time.Hour), "bluesky")

	r.tick(t)

	got := r.postiz.Created()
	if len(got) != 1 || got[0].Type != "now" {
		t.Fatalf("create calls = %+v, want one of type now", got)
	}
	now := r.clock.Now()
	if n := r.listed(t, now.Add(time.Second), now.AddDate(1, 0, 0)); n != 0 {
		t.Errorf("Postiz holds %d posts dated after now, want none", n)
	}
	if n := r.listed(t, now.Add(-time.Minute), now); n != 1 {
		t.Errorf("Postiz holds %d posts dated now, want the one handed over", n)
	}
}

func TestTargetOnANetworkTheBotLeftIsMarkedFailed(t *testing.T) {
	tests := []struct {
		name  string
		leave func(t *testing.T, r *runEnv)
	}{
		{"no longer in publish_networks", func(t *testing.T, r *runEnv) {
			if err := r.settings.SetPublishNetworks(t.Context(), []string{"mastodon"}); err != nil {
				t.Fatalf("SetPublishNetworks: %v", err)
			}
		}},
		{"no publisher", func(_ *testing.T, r *runEnv) { delete(r.pubs, "bluesky") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRunEnv(t)
			id := r.approved(t, "A note for bluesky.", baseTime.Add(-time.Hour), "bluesky")
			tt.leave(t, r)

			r.tick(t)

			if got := r.created(); len(got) != 0 {
				t.Errorf("handed over = %q, want nothing", got)
			}
			if tg := r.target(t, id, "bluesky"); tg.Status != "failed" || tg.Error != "This bot no longer posts there" {
				t.Errorf("target = %s (%q), want failed: This bot no longer posts there", tg.Status, tg.Error)
			}
			if got := len(r.actions(t, actionlog.SendAttempted)); got != 0 {
				t.Errorf("%d send.attempted actions, want none", got)
			}
		})
	}
}
