package summary_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestSummaryCountsPostsHandedOverToday(t *testing.T) {
	e := newEnv(t)
	if got := e.now(t).Today.Posts; got != 0 {
		t.Fatalf("empty Today.Posts = %d, want 0", got)
	}

	// Monday 16 Nov 2026 at 07:00 UTC is 01:00 Monday in America/Chicago (UTC-6);
	// local midnight is 06:00 UTC, so 05:30 UTC is still Sunday locally.
	now := time.Date(2026, time.November, 16, 7, 0, 0, 0, time.UTC)
	e.setClock(now)
	e.set(t, "working_hours", settings.WorkingHours{
		Timezone: "America/Chicago", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	})

	postID := e.insertPost(t, "2026-11-16", "approved", "Shipping a faster booking flow https://example.com/work", now.Add(-2*time.Hour))
	bskyToday := e.insertPostTarget(t, postID, "bluesky", "published", "ext-bsky-1", "https://bsky.example/p/1", now.Add(-30*time.Minute))
	mastoToday := e.insertPostTarget(t, postID, "mastodon", "handed_over", "ext-masto-1", "", now.Add(-20*time.Minute))
	liOpen := e.insertPostTarget(t, postID, "linkedin", "waiting", "", "", now.Add(-15*time.Minute))

	prevPost := e.insertPost(t, "2026-11-09", "approved", "Earlier post body", now.Add(-24*time.Hour))
	bskySundayLocal := e.insertPostTarget(t, prevPost, "bluesky", "published", "ext-sun", "https://bsky.example/p/0", now.Add(-90*time.Minute))
	mastoFailed := e.insertPostTarget(t, prevPost, "mastodon", "failed", "", "", now.Add(-10*time.Minute))

	// Confirmed during the bot's local day (06:30 UTC and 06:40 UTC >= 06:00 UTC).
	e.postLedger(t, bskyToday, "bluesky", now.Add(-31*time.Minute), now.Add(-30*time.Minute), time.Time{}, "ext-bsky-1")
	e.postLedger(t, mastoToday, "mastodon", now.Add(-21*time.Minute), now.Add(-20*time.Minute), time.Time{}, "ext-masto-1")
	// Confirmed at 05:30 UTC: same UTC date, but Sunday 23:30 in America/Chicago.
	e.postLedger(t, bskySundayLocal, "bluesky", now.Add(-91*time.Minute), now.Add(-90*time.Minute), time.Time{}, "ext-sun")
	// Intent recorded today, outcome still unknown (confirmed_at IS NULL).
	e.postLedger(t, liOpen, "linkedin", now.Add(-15*time.Minute), time.Time{}, time.Time{}, "")
	// Failed today (confirmed_at IS NULL, failed_at set).
	e.postLedger(t, mastoFailed, "mastodon", now.Add(-11*time.Minute), time.Time{}, now.Add(-10*time.Minute), "")
	// Confirmed email today must count toward EmailsSent, not Posts.
	lead := e.lead(t, "Example Dental", "example.com", "contacted", now.Add(-25*time.Minute))
	e.send(t, lead, now.Add(-25*time.Minute), now.Add(-24*time.Minute))

	sum := e.now(t)
	if sum.Today.Posts != 2 {
		t.Errorf("Today.Posts = %d, want 2 confirmed post targets in the bot's local day", sum.Today.Posts)
	}
	if sum.Today.EmailsSent != 1 {
		t.Errorf("Today.EmailsSent = %d, want 1 (post ledger rows must not count as emails)", sum.Today.EmailsSent)
	}

	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshalling summary: %v", err)
	}
	for _, forbidden := range []string{"Shipping a faster booking flow", "Earlier post body", "https://example.com/work", "https://bsky.example", "ext-bsky-1"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("summary leaked post text or link %q: %s", forbidden, raw)
		}
	}
}

func TestSummaryCountsDraftsWaiting(t *testing.T) {
	e := newEnv(t)
	if got := e.now(t).NeedsYou.Posts; got != 0 {
		t.Fatalf("empty NeedsYou.Posts = %d, want 0", got)
	}

	// t0 is Monday 2026-11-16 in UTC: current week is 2026-11-16, ended week 2026-11-09, coming week 2026-11-23.
	cur1 := e.insertPost(t, "2026-11-16", "draft", "Draft one with https://example.com/portfolio", t0.Add(2*time.Hour))
	// Multiple targets on one draft post still count as one post waiting.
	e.insertPostTarget(t, cur1, "bluesky", "waiting", "", "", t0)
	e.insertPostTarget(t, cur1, "mastodon", "waiting", "", "", t0)
	e.insertPost(t, "2026-11-16", "draft", "Draft two for this week", t0.Add(26*time.Hour))

	// Coming weeks count too.
	e.insertPost(t, "2026-11-23", "draft", "Next week draft one", t0.AddDate(0, 0, 7))
	e.insertPost(t, "2026-11-23", "draft", "Next week draft two", t0.AddDate(0, 0, 8))
	e.insertPost(t, "2026-11-30", "draft", "Two weeks out draft", t0.AddDate(0, 0, 14))

	// Ended week's un-expired draft, and decided posts of current/coming weeks, do not count.
	e.insertPost(t, "2026-11-09", "draft", "Last week's un-expired draft", t0.AddDate(0, 0, -5))
	e.insertPost(t, "2026-11-16", "approved", "Already approved", t0.Add(3*time.Hour))
	e.insertPost(t, "2026-11-23", "rejected", "Rejected draft", t0.AddDate(0, 0, 9))
	e.insertPost(t, "2026-11-16", "cancelled", "Cancelled draft", t0.Add(4*time.Hour))

	sum := e.now(t)
	if sum.NeedsYou.Posts != 5 {
		t.Errorf("NeedsYou.Posts = %d, want 5 drafts in the current or coming weeks", sum.NeedsYou.Posts)
	}

	// At 2026-11-16 03:00 UTC in America/Chicago (Sunday 2026-11-15 21:00 CST),
	// 2026-11-09 is still the current local week, so its draft counts too.
	e.setClock(time.Date(2026, time.November, 16, 3, 0, 0, 0, time.UTC))
	e.set(t, "working_hours", settings.WorkingHours{
		Timezone: "America/Chicago", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	})
	if got := e.now(t).NeedsYou.Posts; got != 6 {
		t.Errorf("NeedsYou.Posts on Sunday night local = %d, want 6 (2026-11-09 still current week)", got)
	}

	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshalling summary: %v", err)
	}
	for _, forbidden := range []string{"Draft one", "Draft two", "Next week", "https://example.com/portfolio"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("summary leaked post text or link %q: %s", forbidden, raw)
		}
	}
}
