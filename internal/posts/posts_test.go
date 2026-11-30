package posts_test

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/posts"
)

func TestWeekOfUsesWorkingHoursTimezoneMondayFirst(t *testing.T) {
	e := newEnv(t)
	e.setWorkingHours(t, "America/New_York")

	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		// Monday 2026-12-07 02:00 UTC is Sunday 2026-12-06 21:00 EST -> previous week's Monday.
		{"sunday night in NY is prior week", time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC), "2026-11-30"},
		// Monday 2026-12-07 05:00 UTC is Monday 2026-12-07 00:00 EST -> that Monday.
		{"monday midnight in NY", time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC), "2026-12-07"},
		// Thursday in NY -> Monday of same week.
		{"thursday afternoon in NY", time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC), "2026-12-07"},
		// Friday 2027-01-01 15:00 UTC -> Monday 2026-12-28 across year boundary.
		{"year boundary", time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC), "2026-12-28"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := e.posts.WeekOf(t.Context(), tt.at)
			if err != nil {
				t.Fatalf("WeekOf: %v", err)
			}
			if got != tt.want {
				t.Errorf("WeekOf(%v) = %q, want %q", tt.at, got, tt.want)
			}
		})
	}
}

func TestInsertDraftsMakesOneWaitingTargetPerNetwork(t *testing.T) {
	e := newEnv(t)
	week := "2026-12-07"
	t1 := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)

	batch := []posts.Post{
		{
			Body:          "Fast sites convert better. Book at https://cal.example.org/alex.",
			ScheduledAt:   t1,
			Networks:      []string{"bluesky", "mastodon", "linkedin"},
			PromptID:      "post_batch",
			PromptVersion: 1,
			Model:         "example/model",
		},
		{
			Body:          "Second post of the week.",
			ScheduledAt:   t2,
			Networks:      []string{"bluesky", "mastodon"},
			Missing:       []string{"a customer testimonial"},
			PromptID:      "post_batch",
			PromptVersion: 1,
			Model:         "example/model",
		},
	}

	if err := e.posts.InsertDrafts(t.Context(), week, batch); err != nil {
		t.Fatalf("InsertDrafts: %v", err)
	}

	got, err := e.posts.Week(t.Context(), week)
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(Week) = %d, want 2", len(got))
	}

	// Verify first post and its three waiting targets.
	p1, targets1, err := e.posts.Get(t.Context(), got[0].ID)
	if err != nil {
		t.Fatalf("Get(p1): %v", err)
	}
	if p1.Status != "draft" || p1.WeekOf != week || !p1.ScheduledAt.Equal(t1) || !p1.DecidedAt.IsZero() {
		t.Errorf("p1 = %+v, want draft in %s scheduled at %v", p1, week, t1)
	}
	if p1.OriginalBody != "" || !p1.CreatedAt.Equal(baseTime) {
		t.Errorf("p1 OriginalBody=%q CreatedAt=%v, want empty / %v", p1.OriginalBody, p1.CreatedAt, baseTime)
	}
	if !slices.Equal(p1.Networks, []string{"bluesky", "mastodon", "linkedin"}) {
		t.Errorf("p1.Networks = %q, want bluesky, mastodon, linkedin", p1.Networks)
	}
	if len(targets1) != 3 {
		t.Fatalf("len(targets1) = %d, want 3", len(targets1))
	}
	for i, wantNet := range []string{"bluesky", "mastodon", "linkedin"} {
		if targets1[i].Network != wantNet || targets1[i].Status != "waiting" || targets1[i].PostID != p1.ID {
			t.Errorf("target[%d] = %+v, want waiting %s for post %d", i, targets1[i], wantNet, p1.ID)
		}
	}

	// Verify second post preserves Missing facts and gets 2 waiting targets.
	p2, targets2, err := e.posts.Get(t.Context(), got[1].ID)
	if err != nil {
		t.Fatalf("Get(p2): %v", err)
	}
	if !slices.Equal(p2.Missing, []string{"a customer testimonial"}) {
		t.Errorf("p2.Missing = %q, want [a customer testimonial]", p2.Missing)
	}
	if len(targets2) != 2 {
		t.Fatalf("len(targets2) = %d, want 2", len(targets2))
	}

	// Verify one post.drafted action per post.
	acts := e.actions(t, actionlog.PostDrafted)
	if len(acts) != 2 {
		t.Fatalf("len(post.drafted) = %d, want 2", len(acts))
	}
}

func TestInsertDraftsRejectsBadInputAtomically(t *testing.T) {
	e := newEnv(t)
	good := draftPost("Clean post.", baseTime.Add(time.Hour), "bluesky")
	bad := draftPost("Bad network post.", baseTime.Add(2*time.Hour), "unknown_net")

	if err := e.posts.InsertDrafts(t.Context(), "2026-12-07", []posts.Post{good, bad}); err == nil {
		t.Fatal("InsertDrafts with unknown network succeeded, want error")
	}
	got, err := e.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Week has %d posts after failed InsertDrafts, want 0 (rollback)", len(got))
	}

	// Non-Monday weekOf is rejected.
	if err := e.posts.InsertDrafts(t.Context(), "2026-12-08", []posts.Post{good}); err == nil {
		t.Fatal("InsertDrafts with Tuesday weekOf succeeded, want error")
	}

	// Empty Post.Networks falls back to settings.PublishNetworks (bluesky, mastodon).
	noNets := draftPost("Uses bot networks.", baseTime.Add(time.Hour))
	pDefault, targetsDefault := e.insertOne(t, "2026-12-07", noNets)
	if !slices.Equal(pDefault.Networks, []string{"bluesky", "mastodon"}) || len(targetsDefault) != 2 {
		t.Errorf("default networks = %q (targets=%d), want [bluesky mastodon] (2)", pDefault.Networks, len(targetsDefault))
	}
}

func TestPendingReturnsDraftsOldestWeekFirst(t *testing.T) {
	e := newEnv(t)
	laterWeek := "2026-12-14"
	earlierWeek := "2026-12-07"

	e.insertOne(t, laterWeek, draftPost("Later week post.", time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC), "bluesky"))
	pEarly, _ := e.insertOne(t, earlierWeek, draftPost("Earlier week post.", time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC), "bluesky"))
	pApproved, _ := e.insertOne(t, earlierWeek, draftPost("Approved post.", time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC), "bluesky"))
	if err := e.posts.Approve(t.Context(), pApproved.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	pending, err := e.posts.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("len(Pending) = %d, want 2", len(pending))
	}
	if pending[0].ID != pEarly.ID || pending[0].WeekOf != earlierWeek || pending[1].WeekOf != laterWeek {
		t.Errorf("Pending order = [%s (id %d), %s (id %d)], want %s then %s",
			pending[0].WeekOf, pending[0].ID, pending[1].WeekOf, pending[1].ID, earlierWeek, laterWeek)
	}
}

func TestGetMissingPostReturnsErrNoRows(t *testing.T) {
	e := newEnv(t)
	_, _, err := e.posts.Get(t.Context(), 999)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Get(999) err = %v, want sql.ErrNoRows", err)
	}
}
