package posts_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestDueReturnsOnlyApprovedWaitingTargetsAtOrPastTimeInCurrentWeek(t *testing.T) {
	e := newEnv(t)
	// baseTime is Monday 2026-12-07 12:00 UTC.
	currentWeek := "2026-12-07"
	pastWeek := "2026-11-30"
	nextWeek := "2026-12-14"

	// Due: approved, current week, scheduled at 10:00 and 12:00 (at or past 12:00).
	pEarly, tEarly := e.insertOne(t, currentWeek, draftPost("Due first.", time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), "bluesky"))
	if err := e.posts.Approve(t.Context(), pEarly.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	pNow, tNow := e.insertOne(t, currentWeek, draftPost("Due now.", baseTime, "mastodon"))
	if err := e.posts.Approve(t.Context(), pNow.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// Not due: approved, current week, scheduled in the future (14:00).
	pFuture, _ := e.insertOne(t, currentWeek, draftPost("Later today.", baseTime.Add(2*time.Hour), "bluesky"))
	if err := e.posts.Approve(t.Context(), pFuture.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// Not due: draft (not approved), scheduled in the past.
	e.insertOne(t, currentWeek, draftPost("Still a draft.", baseTime.Add(-time.Hour), "bluesky"))

	// Not due: approved, past week (ended week, even before ExpireWeeks runs).
	pPast, _ := e.insertOne(t, pastWeek, draftPost("Last week post.", time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), "bluesky"))
	if err := e.posts.Approve(t.Context(), pPast.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// Not due: approved, next week.
	pNext, _ := e.insertOne(t, nextWeek, draftPost("Next week post.", time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "bluesky"))
	if err := e.posts.Approve(t.Context(), pNext.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	due, err := e.posts.Due(t.Context())
	if err != nil {
		t.Fatalf("Due: %v", err)
	}
	if len(due) != 2 {
		t.Fatalf("len(Due) = %d, want 2 (%+v)", len(due), due)
	}
	if due[0].ID != tEarly[0].ID || due[1].ID != tNow[0].ID {
		t.Errorf("Due IDs = [%d, %d], want [%d, %d] (oldest first)", due[0].ID, due[1].ID, tEarly[0].ID, tNow[0].ID)
	}
}

func TestTargetTransitionsAndWrongStateErrors(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	p, targets := e.insertOne(t, week, draftPost("Target lifecycle.", baseTime, "bluesky", "mastodon"))
	if err := e.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	bskyID := targets[0].ID
	mastoID := targets[1].ID

	// Cannot MarkPublished directly from waiting.
	if err := e.posts.MarkPublished(t.Context(), bskyID, "https://bsky.app/x", baseTime); err == nil {
		t.Fatal("MarkPublished from waiting succeeded, want error")
	}

	// waiting -> handed_over -> appears in Outstanding.
	if err := e.posts.MarkHandedOver(t.Context(), bskyID, "postiz-1"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	out, err := e.posts.Outstanding(t.Context())
	if err != nil {
		t.Fatalf("Outstanding: %v", err)
	}
	if len(out) != 1 || out[0].ID != bskyID || out[0].ExternalID != "postiz-1" {
		t.Fatalf("Outstanding = %+v, want [id=%d ext=postiz-1]", out, bskyID)
	}

	// Cannot MarkHandedOver again or Requeue from handed_over.
	if err := e.posts.MarkHandedOver(t.Context(), bskyID, "postiz-2"); err == nil {
		t.Error("second MarkHandedOver succeeded, want error")
	}
	if err := e.posts.Requeue(t.Context(), bskyID); err == nil {
		t.Error("Requeue from handed_over succeeded, want error")
	}

	// handed_over -> published -> disappears from Outstanding.
	pubAt := baseTime.Add(15 * time.Minute)
	if err := e.posts.MarkPublished(t.Context(), bskyID, "https://bsky.app/profile/example/post/1", pubAt); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}
	out, err = e.posts.Outstanding(t.Context())
	if err != nil {
		t.Fatalf("Outstanding: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("Outstanding after publish = %+v, want empty", out)
	}

	// Cannot transition out of published.
	if err := e.posts.MarkFailed(t.Context(), bskyID, "too late"); err == nil {
		t.Error("MarkFailed from published succeeded, want error")
	}
	if err := e.posts.Requeue(t.Context(), bskyID); err == nil {
		t.Error("Requeue from published succeeded, want error")
	}

	// Verify published target fields are untouched by refused transitions.
	_, gotTargets, err := e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotTargets[0].Status != "published" || gotTargets[0].URL != "https://bsky.app/profile/example/post/1" || !gotTargets[0].PublishedAt.Equal(pubAt) {
		t.Errorf("published target = %+v, want published with URL and PublishedAt", gotTargets[0])
	}

	// Unresolved hand-off stays waiting: Requeue keeps it waiting; MarkFailed -> Requeue returns to waiting.
	if err := e.posts.Requeue(t.Context(), mastoID); err != nil {
		t.Fatalf("Requeue from waiting (unresolved hand-off): %v", err)
	}
	if err := e.posts.MarkFailed(t.Context(), mastoID, "refused"); err != nil {
		t.Fatalf("MarkFailed from waiting: %v", err)
	}
	if err := e.posts.MarkFailed(t.Context(), mastoID, "refused again"); err == nil {
		t.Error("MarkFailed from failed succeeded, want error")
	}
	if err := e.posts.Requeue(t.Context(), mastoID); err != nil {
		t.Fatalf("Requeue from failed: %v", err)
	}
	_, gotTargets, err = e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotTargets[1].Status != "waiting" || gotTargets[1].Error != "" {
		t.Errorf("requeued target = %+v, want waiting with empty error", gotTargets[1])
	}

	// handed_over -> failed works (outcome check path).
	if err := e.posts.MarkHandedOver(t.Context(), mastoID, "postiz-m1"); err != nil {
		t.Fatalf("MarkHandedOver(masto): %v", err)
	}
	if err := e.posts.MarkFailed(t.Context(), mastoID, "postiz failed"); err != nil {
		t.Fatalf("MarkFailed from handed_over: %v", err)
	}
	_, gotTargets, err = e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotTargets[1].Status != "failed" || gotTargets[1].Error != "postiz failed" {
		t.Errorf("failed target = %+v, want failed/postiz failed", gotTargets[1])
	}

	// MarkPublished strips non-http(s) links.
	pSafe, safeTargets := e.insertOne(t, week, draftPost("Unsafe link test.", baseTime, "bluesky"))
	if err := e.posts.Approve(t.Context(), pSafe.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := e.posts.MarkHandedOver(t.Context(), safeTargets[0].ID, "ext-safe"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	if err := e.posts.MarkPublished(t.Context(), safeTargets[0].ID, "javascript:alert(1)", baseTime); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}
	_, safeGot, err := e.posts.Get(t.Context(), pSafe.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if safeGot[0].URL != "" {
		t.Errorf("unsafe URL stored as %q, want empty", safeGot[0].URL)
	}
}

func TestExpireWeeksCancelsWhatIsLeft(t *testing.T) {
	e := newEnv(t)
	// baseTime is Monday 2026-12-07 12:00 UTC.
	pastWeek := "2026-11-30"
	currentWeek := "2026-12-07"
	pastSched := time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)

	// 1. Ended week draft -> post & targets cancelled.
	pastDraft, _ := e.insertOne(t, pastWeek, draftPost("Unapproved past draft.", pastSched, "bluesky", "mastodon"))

	// 2. Ended week approved, nothing handed over -> post & targets cancelled.
	pastApproved, _ := e.insertOne(t, pastWeek, draftPost("Approved but never sent.", pastSched, "bluesky"))
	if err := e.posts.Approve(t.Context(), pastApproved.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// 3. Ended week approved, one target published and one still waiting -> only waiting target cancelled.
	pastPartial, partialTargets := e.insertOne(t, pastWeek, draftPost("Half sent last week.", pastSched, "bluesky", "mastodon"))
	if err := e.posts.Approve(t.Context(), pastPartial.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := e.posts.MarkHandedOver(t.Context(), partialTargets[0].ID, "ext-ok"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	if err := e.posts.MarkPublished(t.Context(), partialTargets[0].ID, "https://bsky.app/profile/example/post/ok", pastSched.Add(time.Hour)); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}

	// 4. Ended week approved, all targets published -> untouched.
	pastDone, doneTargets := e.insertOne(t, pastWeek, draftPost("Fully sent last week.", pastSched, "bluesky"))
	if err := e.posts.Approve(t.Context(), pastDone.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := e.posts.MarkHandedOver(t.Context(), doneTargets[0].ID, "ext-done"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	if err := e.posts.MarkPublished(t.Context(), doneTargets[0].ID, "https://bsky.app/profile/example/post/done", pastSched.Add(time.Hour)); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}

	// 5. Current week draft -> untouched.
	curDraft, _ := e.insertOne(t, currentWeek, draftPost("Current week draft.", baseTime.Add(time.Hour), "bluesky"))

	n, err := e.posts.ExpireWeeks(t.Context())
	if err != nil {
		t.Fatalf("ExpireWeeks: %v", err)
	}
	if n != 3 {
		t.Fatalf("ExpireWeeks = %d, want 3", n)
	}

	// Check 1: past draft cancelled.
	p1, tg1, err := e.posts.Get(t.Context(), pastDraft.ID)
	if err != nil {
		t.Fatalf("Get(p1): %v", err)
	}
	if p1.Status != "cancelled" || tg1[0].Status != "cancelled" || tg1[1].Status != "cancelled" {
		t.Errorf("pastDraft = %q, targets = %+v, want all cancelled", p1.Status, tg1)
	}

	// Check 2: past approved with only waiting targets cancelled.
	p2, tg2, err := e.posts.Get(t.Context(), pastApproved.ID)
	if err != nil {
		t.Fatalf("Get(p2): %v", err)
	}
	if p2.Status != "cancelled" || tg2[0].Status != "cancelled" {
		t.Errorf("pastApproved = %q, targets = %+v, want all cancelled", p2.Status, tg2)
	}

	// Check 3: past partial keeps approved + published, cancels waiting target.
	p3, tg3, err := e.posts.Get(t.Context(), pastPartial.ID)
	if err != nil {
		t.Fatalf("Get(p3): %v", err)
	}
	if p3.Status != "approved" || tg3[0].Status != "published" || tg3[1].Status != "cancelled" {
		t.Errorf("pastPartial = %q, targets = [%q, %q], want approved / [published, cancelled]",
			p3.Status, tg3[0].Status, tg3[1].Status)
	}

	// Check 4: past done untouched.
	p4, tg4, err := e.posts.Get(t.Context(), pastDone.ID)
	if err != nil {
		t.Fatalf("Get(p4): %v", err)
	}
	if p4.Status != "approved" || tg4[0].Status != "published" {
		t.Errorf("pastDone = %q/%q, want approved/published", p4.Status, tg4[0].Status)
	}

	// Check 5: current week untouched.
	p5, tg5, err := e.posts.Get(t.Context(), curDraft.ID)
	if err != nil {
		t.Fatalf("Get(p5): %v", err)
	}
	if p5.Status != "draft" || tg5[0].Status != "waiting" {
		t.Errorf("curDraft = %q/%q, want draft/waiting", p5.Status, tg5[0].Status)
	}

	// Actions: 3 post.cancelled entries.
	if acts := e.actions(t, actionlog.PostCancelled); len(acts) != 3 {
		t.Errorf("len(post.cancelled) = %d, want 3", len(acts))
	}

	// Idempotent: second ExpireWeeks cancels nothing.
	n2, err := e.posts.ExpireWeeks(t.Context())
	if err != nil {
		t.Fatalf("second ExpireWeeks: %v", err)
	}
	if n2 != 0 {
		t.Errorf("second ExpireWeeks = %d, want 0", n2)
	}
}

func TestHandOffRecordedAfterMidFlightEdit(t *testing.T) {
	r := newRunEnv(t)
	id := r.approved(t, "The text that goes out.", baseTime.Add(-time.Hour), "bluesky")
	// The owner edits the post back to a draft while Postiz is taking it.
	r.pubs["bluesky"] = beforePublish{Publisher: r.pubs["bluesky"], fn: func() {
		if err := r.posts.Edit(t.Context(), id, "The owner's edited text."); err != nil {
			t.Errorf("Edit: %v", err)
		}
	}}

	r.tick(t)

	tg := r.target(t, id, "bluesky")
	if tg.Status != "handed_over" || tg.ExternalID == "" {
		t.Errorf("target = %s with external id %q, want handed_over with an external id", tg.Status, tg.ExternalID)
	}
	p, _, err := r.posts.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if p.Status != "draft" || p.Body != "The owner's edited text." {
		t.Errorf("post = %s %q, want the owner's edited draft", p.Status, p.Body)
	}

	// Even approved again, the edited text never goes out.
	if err := r.posts.Approve(t.Context(), id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	r.tick(t)

	want := []string{"bluesky: The text that goes out."}
	if got := r.created(); !slices.Equal(got, want) {
		t.Errorf("handed over = %q, want only %q", got, want)
	}
}

func TestOnlyAWaitingTargetIsMarkedHandedOver(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	newTarget := func(approve bool) (int64, int64) {
		t.Helper()
		p, targets := e.insertOne(t, week, draftPost("A post.", baseTime, "bluesky"))
		if approve {
			if err := e.posts.Approve(t.Context(), p.ID); err != nil {
				t.Fatalf("Approve: %v", err)
			}
		}
		return p.ID, targets[0].ID
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name  string
		setup func() int64
		ok    bool
	}{
		{"waiting of an approved post", func() int64 { _, id := newTarget(true); return id }, true},
		{"waiting of a draft post", func() int64 { _, id := newTarget(false); return id }, true},
		{"handed over", func() int64 {
			_, id := newTarget(true)
			must(e.posts.MarkHandedOver(t.Context(), id, "ext-1"))
			return id
		}, false},
		{"published", func() int64 {
			_, id := newTarget(true)
			must(e.posts.MarkHandedOver(t.Context(), id, "ext-1"))
			must(e.posts.MarkPublished(t.Context(), id, "https://bsky.app/profile/example/post/1", baseTime))
			return id
		}, false},
		{"failed", func() int64 {
			_, id := newTarget(true)
			must(e.posts.MarkFailed(t.Context(), id, "refused"))
			return id
		}, false},
		{"cancelled", func() int64 {
			postID, id := newTarget(false)
			must(e.posts.Reject(t.Context(), postID, "not this week"))
			return id
		}, false},
	}
	for _, c := range cases {
		id := c.setup()
		t.Run(c.name, func(t *testing.T) {
			err := e.posts.MarkHandedOver(t.Context(), id, "ext-new")
			if (err == nil) != c.ok {
				t.Errorf("MarkHandedOver err = %v, want ok = %v", err, c.ok)
			}
		})
	}
}
