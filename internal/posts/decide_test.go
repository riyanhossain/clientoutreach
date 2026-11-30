package posts_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func TestApproveRefusesProblemsAndMissingFacts(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	sched := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	// 1. Validation problem (mention).
	withMention, _ := e.insertOne(t, week, draftPost("Thanks @alice for the feedback.", sched, "bluesky"))
	if err := e.posts.Approve(t.Context(), withMention.ID); err == nil {
		t.Fatal("Approve with mention succeeded, want error")
	}
	got, _, err := e.posts.Get(t.Context(), withMention.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "draft" {
		t.Errorf("status after refused approve = %q, want draft", got.Status)
	}

	// 2. Validation problem (over network limit).
	tooLong, _ := e.insertOne(t, week, draftPost(strings.Repeat("a", 301), sched, "bluesky", "mastodon"))
	if err := e.posts.Approve(t.Context(), tooLong.ID); err == nil {
		t.Fatal("Approve over Bluesky limit succeeded, want error")
	}

	// 3. Missing facts.
	withMissingPost := draftPost("Fast pages keep visitors engaged.", sched, "bluesky")
	withMissingPost.Missing = []string{"recent client metric"}
	withMissing, _ := e.insertOne(t, week, withMissingPost)
	if err := e.posts.Approve(t.Context(), withMissing.ID); err == nil {
		t.Fatal("Approve with missing facts succeeded, want error")
	}
	got, _, err = e.posts.Get(t.Context(), withMissing.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "draft" {
		t.Errorf("status after missing-fact refusal = %q, want draft", got.Status)
	}

	// Editing clears missing facts, after which Approve succeeds.
	if err := e.posts.Edit(t.Context(), withMissing.ID, "Fast pages keep visitors engaged. See https://work.example.net/clinic."); err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if err := e.posts.Approve(t.Context(), withMissing.ID); err != nil {
		t.Fatalf("Approve after Edit: %v", err)
	}
	got, _, err = e.posts.Get(t.Context(), withMissing.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "approved" || len(got.Missing) != 0 || got.DecidedAt.IsZero() {
		t.Errorf("post after Edit+Approve = %+v, want approved with no missing facts and DecidedAt set", got)
	}

	// Approving an already approved post is an error.
	if err := e.posts.Approve(t.Context(), withMissing.ID); err == nil {
		t.Fatal("second Approve succeeded, want error")
	}
}

func TestApproveWeekApprovesOnlyCleanDrafts(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	t1 := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	t4 := time.Date(2026, 12, 11, 13, 0, 0, 0, time.UTC)

	clean1, _ := e.insertOne(t, week, draftPost("First clean post.", t1, "bluesky", "mastodon"))
	withProblem, _ := e.insertOne(t, week, draftPost("Foreign link https://other.example.net/x.", t2, "bluesky"))
	missingDraft := draftPost("Clean text but missing fact.", t3, "bluesky")
	missingDraft.Missing = []string{"turnaround time"}
	withMissing, _ := e.insertOne(t, week, missingDraft)
	clean2, _ := e.insertOne(t, week, draftPost("Second clean post.", t4, "mastodon"))

	// Draft in another week is untouched.
	otherWeek, _ := e.insertOne(t, "2026-12-14", draftPost("Next week clean post.", time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC), "bluesky"))

	n, err := e.posts.ApproveWeek(t.Context(), week)
	if err != nil {
		t.Fatalf("ApproveWeek: %v", err)
	}
	if n != 2 {
		t.Fatalf("ApproveWeek = %d, want 2", n)
	}

	wantStatus := map[int64]string{
		clean1.ID:      "approved",
		withProblem.ID: "draft",
		withMissing.ID: "draft",
		clean2.ID:      "approved",
		otherWeek.ID:   "draft",
	}
	for id, want := range wantStatus {
		got, _, err := e.posts.Get(t.Context(), id)
		if err != nil {
			t.Fatalf("Get(%d): %v", id, err)
		}
		if got.Status != want {
			t.Errorf("post %d status = %q, want %q", id, got.Status, want)
		}
	}

	if acts := e.actions(t, actionlog.PostApproved); len(acts) != 2 {
		t.Errorf("len(post.approved) = %d, want 2", len(acts))
	}
}

func TestEditKeepsOriginalAndReturnsToDraft(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	sched := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	p, _ := e.insertOne(t, week, draftPost("Original drafted body.", sched, "bluesky"))
	if err := e.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	// First edit on an approved post saves original_body and returns status to draft.
	if err := e.posts.Edit(t.Context(), p.ID, "First owner revision."); err != nil {
		t.Fatalf("first Edit: %v", err)
	}
	got, _, err := e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get after first Edit: %v", err)
	}
	if got.Status != "draft" {
		t.Errorf("status after Edit = %q, want draft", got.Status)
	}
	if got.Body != "First owner revision." {
		t.Errorf("Body = %q, want First owner revision.", got.Body)
	}
	if got.OriginalBody != "Original drafted body." {
		t.Errorf("OriginalBody = %q, want Original drafted body.", got.OriginalBody)
	}
	if !got.DecidedAt.IsZero() {
		t.Errorf("DecidedAt = %v, want zero after returning to draft", got.DecidedAt)
	}

	// Second edit keeps the FIRST original_body.
	if err := e.posts.Edit(t.Context(), p.ID, "Second owner revision."); err != nil {
		t.Fatalf("second Edit: %v", err)
	}
	got, _, err = e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get after second Edit: %v", err)
	}
	if got.Body != "Second owner revision." || got.OriginalBody != "Original drafted body." {
		t.Errorf("after second Edit: Body=%q OriginalBody=%q, want Second owner revision. / Original drafted body.",
			got.Body, got.OriginalBody)
	}
}

func TestHandedOverPostCannotChange(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	sched := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	p, targets := e.insertOne(t, week, draftPost("Ready for two networks.", sched, "bluesky", "mastodon"))
	if err := e.posts.Approve(t.Context(), p.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	// Hand over only the first target; the second is still waiting.
	if err := e.posts.MarkHandedOver(t.Context(), targets[0].ID, "ext-1"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}

	if err := e.posts.Edit(t.Context(), p.ID, "Too late to edit."); err == nil {
		t.Error("Edit on handed-over post succeeded, want error")
	}
	if err := e.posts.Reject(t.Context(), p.ID, "changed my mind"); err == nil {
		t.Error("Reject on handed-over post succeeded, want error")
	}
	if err := e.posts.Cancel(t.Context(), p.ID); err == nil {
		t.Error("Cancel on handed-over post succeeded, want error")
	}

	// Verify nothing changed.
	got, gotTargets, err := e.posts.Get(t.Context(), p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "approved" || got.Body != "Ready for two networks." {
		t.Errorf("post changed after refused operations: %+v", got)
	}
	if gotTargets[0].Status != "handed_over" || gotTargets[1].Status != "waiting" {
		t.Errorf("targets changed after refused operations: %+v", gotTargets)
	}
}

func TestEveryDecisionWritesItsAction(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	sched := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	// 1. Drafted -> Edited -> Approved -> HandedOver -> Published
	p1, t1 := e.insertOne(t, week, draftPost("Initial body.", sched, "bluesky"))
	if err := e.posts.Edit(t.Context(), p1.ID, "Edited body."); err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if err := e.posts.Approve(t.Context(), p1.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := e.posts.MarkHandedOver(t.Context(), t1[0].ID, "ext-1"); err != nil {
		t.Fatalf("MarkHandedOver: %v", err)
	}
	if err := e.posts.MarkPublished(t.Context(), t1[0].ID, "https://bsky.app/profile/example/post/1", baseTime.Add(2*time.Hour)); err != nil {
		t.Fatalf("MarkPublished: %v", err)
	}

	// 2. Drafted -> Rejected (cancels waiting targets)
	p2, _ := e.insertOne(t, week, draftPost("Off topic draft.", sched, "bluesky", "mastodon"))
	if err := e.posts.Reject(t.Context(), p2.ID, "off topic"); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	gotP2, targetsP2, err := e.posts.Get(t.Context(), p2.ID)
	if err != nil {
		t.Fatalf("Get(p2): %v", err)
	}
	if gotP2.Status != "rejected" {
		t.Errorf("p2.Status = %q, want rejected", gotP2.Status)
	}
	for _, tg := range targetsP2 {
		if tg.Status != "cancelled" {
			t.Errorf("rejected post target %s status = %q, want cancelled", tg.Network, tg.Status)
		}
	}

	// 3. Drafted -> Approved -> Cancelled (cancels waiting targets)
	p3, _ := e.insertOne(t, week, draftPost("Cancel me.", sched, "mastodon"))
	if err := e.posts.Approve(t.Context(), p3.ID); err != nil {
		t.Fatalf("Approve(p3): %v", err)
	}
	if err := e.posts.Cancel(t.Context(), p3.ID); err != nil {
		t.Fatalf("Cancel(p3): %v", err)
	}
	gotP3, targetsP3, err := e.posts.Get(t.Context(), p3.ID)
	if err != nil {
		t.Fatalf("Get(p3): %v", err)
	}
	if gotP3.Status != "cancelled" || targetsP3[0].Status != "cancelled" {
		t.Errorf("cancelled post/target = %q/%q, want cancelled/cancelled", gotP3.Status, targetsP3[0].Status)
	}

	// 4. Drafted -> Approved -> Failed
	p4, t4 := e.insertOne(t, week, draftPost("Will fail.", sched, "bluesky"))
	if err := e.posts.Approve(t.Context(), p4.ID); err != nil {
		t.Fatalf("Approve(p4): %v", err)
	}
	if err := e.posts.MarkFailed(t.Context(), t4[0].ID, "network refused"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}

	wantTypes := []string{
		actionlog.PostDrafted,
		actionlog.PostEdited,
		actionlog.PostApproved,
		actionlog.PostPublished,
		actionlog.PostRejected,
		actionlog.PostCancelled,
		actionlog.PostFailed,
	}
	acts := e.actions(t, wantTypes...)
	seen := make([]string, 0, len(acts))
	for _, a := range acts {
		seen = append(seen, a.Type)
		if a.Type == actionlog.PostRejected && a.Reason != "off topic" {
			t.Errorf("post.rejected Reason = %q, want off topic", a.Reason)
		}
		if a.Type == actionlog.PostFailed && (a.Result != actionlog.ResultFailed || a.Reason != "network refused" || a.Channel != "bluesky") {
			t.Errorf("post.failed = %+v, want failed/bluesky/network refused", a)
		}
		if a.Type == actionlog.PostPublished && a.Channel != "bluesky" {
			t.Errorf("post.published Channel = %q, want bluesky", a.Channel)
		}
	}
	for _, want := range wantTypes {
		if !slices.Contains(seen, want) {
			t.Errorf("missing action %q in %q", want, seen)
		}
	}
}
