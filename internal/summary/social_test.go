package summary_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSummaryCountsSocialToday(t *testing.T) {
	e := newEnv(t)
	if got := e.now(t).SocialToday; got.Comments != 0 || got.Connects != 0 || got.Messages != 0 {
		t.Fatalf("empty SocialToday = %+v, want all zero", got)
	}

	// Monday 16 Nov 2026 at 07:00 UTC is 01:00 Monday in America/Chicago (UTC-6);
	// local midnight is 06:00 UTC, so 05:30 UTC is still Sunday locally.
	now := time.Date(2026, time.November, 16, 7, 0, 0, 0, time.UTC)
	e.setClock(now)
	e.set(t, "working_hours", settings.WorkingHours{
		Timezone: "America/Chicago", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	})

	person := e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('person', 'Maya Lin', '', '', 'US', 'Austin', 'B',
		'contacted', '', 'posts', 'linkedin:in/maya-lin', ?, ?)`, store.Ms(now.Add(-2*time.Hour)), store.Ms(now))

	socialSend := func(action, to, body string, intent, confirmed, failed time.Time) {
		msgID := e.exec(t, `INSERT INTO messages (lead_id, channel, direction, action, to_addr, from_addr, subject,
			body, status, external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
			VALUES (?, 'linkedin', 'out', ?, ?, '', '', ?, 'sent', '', '', 'social.v1', 1, 'example/draft', '', ?)`,
			person, action, to, body, store.Ms(intent))
		var confirmedAt, failedAt any
		if !confirmed.IsZero() {
			confirmedAt = store.Ms(confirmed)
		}
		if !failed.IsZero() {
			failedAt = store.Ms(failed)
		}
		e.exec(t, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at, failed_at,
			external_id, fail_reason) VALUES (?, 'linkedin', ?, ?, ?, ?, ?, 'li-ext', '')`,
			msgID, action, to, store.Ms(intent), confirmedAt, failedAt)
	}

	// Confirmed during the bot's local day (>= 06:00 UTC): 3 comments, 1 connect, 2 messages.
	for i := range 3 {
		socialSend("comment", "https://linkedin.example/posts/maya-7269", "Helpful comment draft.",
			now.Add(-time.Duration(40-i*5)*time.Minute), now.Add(-time.Duration(39-i*5)*time.Minute), time.Time{})
	}
	socialSend("connect", "in/maya-lin", "Following up on your reply.",
		now.Add(-25*time.Minute), now.Add(-24*time.Minute), time.Time{})
	socialSend("message", "in/maya-lin", "Thanks for connecting.",
		now.Add(-20*time.Minute), now.Add(-19*time.Minute), time.Time{})
	socialSend("message", "in/maya-lin", "Tuesday morning works.",
		now.Add(-15*time.Minute), now.Add(-14*time.Minute), time.Time{})

	// Excluded: confirmed on the previous local day (05:30 UTC), open intent, and failed send.
	socialSend("comment", "https://linkedin.example/posts/old", "Sunday comment.",
		now.Add(-91*time.Minute), now.Add(-90*time.Minute), time.Time{})
	socialSend("connect", "in/maya-lin", "Unresolved connect.",
		now.Add(-10*time.Minute), time.Time{}, time.Time{})
	socialSend("message", "in/maya-lin", "Failed message.",
		now.Add(-8*time.Minute), time.Time{}, now.Add(-7*time.Minute))

	// Excluded from SocialToday: a confirmed email and a confirmed LinkedIn post target.
	biz := e.lead(t, "Example Dental", "example.com", "contacted", now.Add(-30*time.Minute))
	e.send(t, biz, now.Add(-30*time.Minute), now.Add(-29*time.Minute))
	postID := e.insertPost(t, "2026-11-16", "approved", "Weekly post body", now.Add(-2*time.Hour))
	targetID := e.insertPostTarget(t, postID, "linkedin", "handed_over", "ext-li-post", "", now.Add(-12*time.Minute))
	e.postLedger(t, targetID, "linkedin", now.Add(-13*time.Minute), now.Add(-12*time.Minute), time.Time{}, "ext-li-post")

	// NeedsYou.Approvals counts pending and due-snoozed social items alongside email items.
	addItem := func(kind, status string, snoozedUntil any) {
		e.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, snoozed_until, created_at)
			VALUES (?, ?, 0, ?, '', ?, ?)`, kind, person, status, snoozedUntil, store.Ms(now.Add(-time.Hour)))
	}
	addItem("social", "pending", nil)
	addItem("social", "pending", nil)
	addItem("social", "snoozed", store.Ms(now.Add(-time.Minute))) // due again
	addItem("social", "snoozed", store.Ms(now.Add(time.Hour)))    // still snoozed
	addItem("social", "approved", nil)
	addItem("social", "rejected", nil)
	addItem("sequence", "pending", nil)

	sum := e.now(t)
	if sum.SocialToday.Comments != 3 || sum.SocialToday.Connects != 1 || sum.SocialToday.Messages != 2 {
		t.Errorf("SocialToday = %+v, want {Comments:3 Connects:1 Messages:2}", sum.SocialToday)
	}
	if sum.Today.EmailsSent != 1 || sum.Today.Posts != 1 {
		t.Errorf("Today.EmailsSent = %d, Today.Posts = %d; want 1 and 1", sum.Today.EmailsSent, sum.Today.Posts)
	}
	if sum.NeedsYou.Approvals != 4 || sum.NeedsYou.Replies != 0 || sum.NeedsYou.SpotChecks != 0 {
		t.Errorf("NeedsYou = %+v, want 4 approvals (3 social + 1 sequence), 0 replies, 0 spot checks", sum.NeedsYou)
	}

	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshalling summary: %v", err)
	}
	for _, forbidden := range []string{"Maya Lin", "in/maya-lin", "linkedin.example", "Helpful comment draft", "li-ext"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("summary leaked %q: %s", forbidden, raw)
		}
	}
}
