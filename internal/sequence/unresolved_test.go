package sequence_test

import (
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// postBody is the body of every post unresolvedPost stores; no alert may
// carry it.
const postBody = "Three small fixes that make a clinic site calmer."

// unresolvedPost stores an approved post with one target on network, hands
// it over through the guard and leaves its outcome unknown, as an interrupted
// posts.tick would.
func (e *env) unresolvedPost(t *testing.T, network string) {
	t.Helper()
	now := store.Ms(e.clock.Now())
	postID := e.exec(t, `INSERT INTO posts (week_of, body, status, scheduled_at, missing_json, prompt_id,
		prompt_version, model, created_at) VALUES ('2026-11-16', ?, 'approved', ?, '[]', 'post_batch', 1, 'test', ?)`,
		postBody, now, now)
	targetID := e.exec(t, `INSERT INTO post_targets (post_id, network, status, external_id, url, error, updated_at)
		VALUES (?, ?, 'waiting', '', '', '', ?)`, postID, network, now)
	if err := e.guard.ResumeChannel(t.Context(), network); err != nil {
		t.Fatalf("turning %s on: %v", network, err)
	}
	s := safety.Send{Channel: network, Action: "post", PostTargetID: targetID, To: network}
	if _, err := e.guard.Begin(t.Context(), s); err != nil {
		t.Fatalf("handing post target %d to %s: %v", targetID, network, err)
	}
}

// unresolvedEmail leaves step 1 of a sequence to the lead called name with an
// unknown outcome: the connection drops after the server took the data.
func (e *env) unresolvedEmail(t *testing.T, name string) sequenceIDs {
	t.Helper()
	s := e.approvedSequence(t, name)
	e.schedule(t, s.steps[0], e.clock.Now())
	e.mail.DropAfterData()
	e.mustSend(t, s.steps[0])
	return s
}

func TestUnresolvedPostRaisesOneAlertNamingTheNetwork(t *testing.T) {
	e := newEnv(t)
	e.unresolvedPost(t, "bluesky")
	e.unresolvedPost(t, "mastodon")

	e.clock.Advance(5 * time.Minute)
	e.tick(t)
	e.tick(t)

	alerts := e.alerts(t, notify.KindNeedsReview)
	if len(alerts) != 2 {
		t.Fatalf("%d needs_review alerts, want 2: one per unresolved post, raised once", len(alerts))
	}
	for i, network := range []string{"mastodon", "bluesky"} { // newest first
		a := alerts[i]
		if a.LeadID != 0 || !strings.Contains(a.Body, "A post to "+network+" ") ||
			strings.Contains(a.Body, postBody) || strings.Contains(a.Title, postBody) {
			t.Errorf("alert %d = %+v, want one naming %s, with no lead and no post body", i, a, network)
		}
	}
}

func TestUnresolvedPostDoesNotStopEmailAlerts(t *testing.T) {
	e := newEnv(t)
	s := e.unresolvedEmail(t, "smile")
	e.unresolvedPost(t, "bluesky")

	e.clock.Advance(5 * time.Minute)
	e.tick(t)

	var email, post int
	for _, a := range e.alerts(t, notify.KindNeedsReview) {
		switch {
		case a.LeadID == s.leadID && strings.Contains(a.Body, "smile"):
			email++
		case a.LeadID == 0 && strings.Contains(a.Body, "bluesky"):
			post++
		}
	}
	if email != 1 || post != 1 {
		t.Errorf("%d email and %d post alerts, want one of each", email, post)
	}
}

func TestUnresolvedEmailAlertUnchanged(t *testing.T) {
	e := newEnv(t)
	s := e.unresolvedEmail(t, "smile")

	e.clock.Advance(5 * time.Minute)
	e.tick(t)
	e.tick(t)

	alerts := e.alerts(t, notify.KindNeedsReview)
	if len(alerts) != 1 {
		t.Fatalf("%d needs_review alerts, want 1", len(alerts))
	}
	want := notify.Alert{Kind: notify.KindNeedsReview, Title: "A send may or may not have gone out",
		Body: "The first contact to smile was interrupted before the mail server confirmed it. " +
			"It will not be retried: check the sent mail, then mark it sent or not sent on the Channels screen.",
		LeadID: s.leadID}
	if a := alerts[0]; a.Kind != want.Kind || a.Title != want.Title || a.Body != want.Body || a.LeadID != want.LeadID {
		t.Errorf("alert = %+v, want %+v", a, want)
	}
}
