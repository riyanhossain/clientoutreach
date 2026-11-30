package safety_test

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// postTarget stores an approved post with one waiting target on network, as
// the posts package does, and returns the target's id.
func (e env) postTarget(t *testing.T, network string) int64 {
	t.Helper()
	now := store.Ms(e.clock.Now())
	res, err := e.db.ExecContext(t.Context(), `INSERT INTO posts (week_of, body, status, scheduled_at, missing_json,
		prompt_id, prompt_version, model, created_at) VALUES ('2026-11-16', 'Hello', 'approved', ?, '[]', 'post_batch', 1,
		'test', ?)`, now, now)
	if err != nil {
		t.Fatalf("storing a post: %v", err)
	}
	postID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("storing a post: %v", err)
	}
	res, err = e.db.ExecContext(t.Context(), `INSERT INTO post_targets (post_id, network, status, external_id, url, error,
		updated_at) VALUES (?, ?, 'waiting', '', '', '', ?)`, postID, network, now)
	if err != nil {
		t.Fatalf("storing a %s target: %v", network, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("storing a %s target: %v", network, err)
	}
	return id
}

// postSend is the Send that hands post target id to network.
func postSend(network string, id int64) safety.Send {
	return safety.Send{Channel: network, Action: "post", PostTargetID: id, To: network}
}

// postAction returns the one typ action in the log, failing t unless it is
// on s's network for s's post target, with no lead and no message.
func (e env) postAction(t *testing.T, typ string, s safety.Send) actionlog.Entry {
	t.Helper()
	got := e.actions(t, typ)
	if len(got) != 1 {
		t.Fatalf("%s actions = %+v, want one", typ, got)
	}
	a := got[0]
	if a.Channel != s.Channel || a.LeadID != 0 || a.Detail["post_target_id"] != float64(s.PostTargetID) ||
		a.Detail["action"] != "post" || a.Detail["message_id"] != nil {
		t.Errorf("%s action = %+v, want one on %s for post target %d, with no lead or message",
			typ, a, s.Channel, s.PostTargetID)
	}
	return a
}

func TestPostTakesTheOnePath(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "bluesky")
	s := postSend("bluesky", e.postTarget(t, "bluesky"))

	checkReason(t, e.authorize(t, s), "")
	id := e.begin(t, s)
	e.confirm(t, id, "postiz-1")

	var messageID sql.NullInt64
	var postTargetID int64
	var channel, action string
	err := e.db.QueryRowContext(t.Context(), `SELECT message_id, post_target_id, channel, action FROM send_ledger
		WHERE id = ?`, id).Scan(&messageID, &postTargetID, &channel, &action)
	if err != nil {
		t.Fatalf("reading ledger row %d: %v", id, err)
	}
	if n := e.count(t, "send_ledger"); n != 1 || messageID.Valid || postTargetID != s.PostTargetID ||
		channel != "bluesky" || action != "post" {
		t.Errorf("ledger = %d rows, row %d is message %v, post target %d, %s/%s; want one bluesky/post row "+
			"for post target %d and no message", n, id, messageID, postTargetID, channel, action, s.PostTargetID)
	}
	if r := e.ledgerRow(t, id); !r.confirmedAt.Equal(t0) || r.externalID != "postiz-1" {
		t.Errorf("ledger row = %+v, want confirmed at %v as postiz-1", r, t0)
	}
	e.postAction(t, actionlog.SendAttempted, s)
	e.postAction(t, actionlog.SendSucceeded, s)
	if st := e.channelState(t, "bluesky"); !st.LastSuccess.Equal(t0) {
		t.Errorf("bluesky's last success = %v, want %v", st.LastSuccess, t0)
	}
	if started := e.rampStartedAt(t); !started.IsZero() {
		t.Errorf("ramp_started_at = %v, want unset: a post starts no ramp", started)
	}
}

func TestPostIsNeverHandedOverTwice(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "bluesky")
	s := postSend("bluesky", e.postTarget(t, "bluesky"))
	id := e.begin(t, s)

	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrAlreadySent) {
		t.Errorf("Begin while unresolved = %v, want ErrAlreadySent", err)
	}
	e.confirm(t, id, "postiz-1")
	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrAlreadySent) {
		t.Errorf("Begin after Confirm = %v, want ErrAlreadySent", err)
	}

	e.clock.Advance(2 * time.Minute) // past Begin's minimum gap
	failed := postSend("bluesky", e.postTarget(t, "bluesky"))
	failedID := e.begin(t, failed)
	e.fail(t, failedID, "publish refused")
	if a := e.postAction(t, actionlog.SendFailed, failed); a.Result != actionlog.ResultFailed || a.Reason != "publish refused" {
		t.Errorf("send.failed action = %+v, want failed with reason %q", a, "publish refused")
	}
	if again := e.begin(t, failed); again != failedID {
		t.Errorf("Begin after Fail = row %d, want the failed row %d reused", again, failedID)
	}

	if n := e.count(t, "send_ledger"); n != 2 {
		t.Errorf("ledger rows = %d, want 2, one per post target", n)
	}
	if st := e.channelState(t, "bluesky"); !st.LastSuccess.Equal(t0) {
		t.Errorf("bluesky's last success = %v, want %v: a failure is no success", st.LastSuccess, t0)
	}
}

func TestPostBlockedWhenPausedOrNetworkStopped(t *testing.T) {
	cases := []struct {
		name, reason string
		setup        func(t *testing.T, e env)
	}{
		{"paused", "paused", func(t *testing.T, e env) { e.resume(t, "bluesky"); e.set(t, "paused", true) }},
		{"network stopped", "channel_stopped", func(t *testing.T, e env) {
			if err := e.guard.StopChannel(t.Context(), "bluesky", "publish_refused"); err != nil {
				t.Fatalf("StopChannel: %v", err)
			}
		}},
		{"network never turned on", "channel_stopped", func(*testing.T, env) {}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(t, e)
			s := postSend("bluesky", e.postTarget(t, "bluesky"))

			d := e.authorize(t, s)

			checkReason(t, d, c.reason)
			if !d.RetryAt.IsZero() {
				t.Errorf("RetryAt = %v, want none: only the owner lifts it", d.RetryAt)
			}
			if a := e.postAction(t, actionlog.SendBlocked, s); a.Reason != c.reason || a.Result != actionlog.ResultSkipped {
				t.Errorf("send.blocked action = %+v, want skipped with reason %q", a, c.reason)
			}
		})
	}
}

func TestPostCapIsPerNetwork(t *testing.T) {
	e := newEnv(t)
	e.set(t, "caps", []settings.Cap{{Channel: "bluesky", Action: "post", PerDay: 1},
		{Channel: "email", Action: "first_contact", PerDay: 5}})
	e.resume(t, "bluesky")
	e.resume(t, "mastodon")
	first := postSend("bluesky", e.postTarget(t, "bluesky"))
	checkReason(t, e.authorize(t, first), "")
	e.confirm(t, e.begin(t, first), "postiz-1")
	e.clock.Advance(2 * time.Minute) // past Begin's minimum gap

	full := postSend("bluesky", e.postTarget(t, "bluesky"))
	d := e.authorize(t, full)
	checkReason(t, d, "cap_reached")
	if want := at(17, 9, 0); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v, the next day's window", d.RetryAt, want)
	}
	if _, err := e.guard.Begin(t.Context(), full); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin on a full bluesky day = %v, want ErrNotNow", err)
	}

	mastodon := postSend("mastodon", e.postTarget(t, "mastodon"))
	checkReason(t, e.authorize(t, mastodon), "")
	e.begin(t, mastodon)
	email := e.send(t, e.lead(t, "Example Dental", "example.com", "US"), "email", "first_contact", to)
	checkReason(t, e.authorize(t, email), "")
	e.begin(t, email)
}

func TestPostBeginKeepsTheGapPerNetwork(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "bluesky")
	e.resume(t, "mastodon")
	e.begin(t, postSend("bluesky", e.postTarget(t, "bluesky")))
	next := postSend("bluesky", e.postTarget(t, "bluesky"))

	if _, err := e.guard.Begin(t.Context(), next); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin under 90 seconds after the last bluesky post = %v, want ErrNotNow", err)
	}
	e.begin(t, postSend("mastodon", e.postTarget(t, "mastodon")))
	e.clock.Advance(91 * time.Second)
	e.begin(t, next)
}

func TestEffectiveCapOfAPostIsTheNetworksCap(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "bluesky", "post", 4)

	// mastodon and linkedin have no caps entry, so they read their default.
	for network, want := range map[string]int{"bluesky": 4, "mastodon": 2, "linkedin": 1} {
		limit, ramping, err := e.guard.EffectiveCap(t.Context(), network, "post")
		if err != nil || limit != want || ramping {
			t.Errorf("EffectiveCap(%s, post) = %d, %v, %v; want %d, not ramping", network, limit, ramping, err, want)
		}
	}
}

func TestPostOutsideHoursWaits(t *testing.T) {
	e := newEnvAt(t, at(16, 18, 0))
	e.resume(t, "bluesky")
	s := postSend("bluesky", e.postTarget(t, "bluesky"))

	d := e.authorize(t, s)

	checkReason(t, d, "outside_hours")
	if want := at(17, 9, 0); !d.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v, the next working window", d.RetryAt, want)
	}
	e.postAction(t, actionlog.SendBlocked, s)
}

func TestPostNeverAsksTheFleet(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	e.resume(t, "bluesky")
	s := postSend("bluesky", e.postTarget(t, "bluesky"))

	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "postiz-1")
	if err := e.guard.SyncFleet(t.Context()); err != nil {
		t.Fatalf("SyncFleet: %v", err)
	}

	if len(f.checks) != 0 || len(f.claims) != 0 {
		t.Errorf("fleet checks = %+v, claims = %+v; want none for a post", f.checks, f.claims)
	}
}

func TestMalformedPostSendIsRefused(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "bluesky")
	// Room under a bluesky first-contact cap, so only the post rule refuses
	// a post target on another action.
	e.setCap(t, "bluesky", "first_contact", 5)
	target := e.postTarget(t, "bluesky")
	email := e.send(t, e.lead(t, "Example Dental", "example.com", "US"), "email", "first_contact", to)
	with := func(change func(*safety.Send)) safety.Send {
		s := postSend("bluesky", target)
		change(&s)
		return s
	}
	cases := []struct {
		name string
		s    safety.Send
	}{
		{"email is no social network", with(func(s *safety.Send) { s.Channel = "email" })},
		{"unknown network", with(func(s *safety.Send) { s.Channel = "example" })},
		{"no post target", with(func(s *safety.Send) { s.PostTargetID = 0 })},
		{"a lead", with(func(s *safety.Send) { s.LeadID = email.LeadID })},
		{"a message", with(func(s *safety.Send) { s.MessageID = email.MessageID })},
		{"a mailbox", with(func(s *safety.Send) { s.MailboxID = 1 })},
		{"a post target on another action", with(func(s *safety.Send) { s.Action = "first_contact" })},
		{"a post target on an email", func() safety.Send { s := email; s.PostTargetID = target; return s }()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if d, err := e.guard.Authorize(t.Context(), c.s); err == nil {
				t.Errorf("Authorize(%+v) = %+v, want an error", c.s, d)
			}
			if id, err := e.guard.Begin(t.Context(), c.s); err == nil {
				t.Errorf("Begin(%+v) = %d, want an error", c.s, id)
			}
		})
	}

	if n := e.count(t, "send_ledger"); n != 0 {
		t.Errorf("ledger rows = %d, want none", n)
	}
	for _, typ := range []string{actionlog.SendBlocked, actionlog.SendAttempted} {
		if got := e.actions(t, typ); len(got) != 0 {
			t.Errorf("%s actions = %+v, want none", typ, got)
		}
	}
}

func TestUnresolvedListsPostsAndEmails(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "bluesky")
	email := e.send(t, e.lead(t, "Example Dental", "example.com", "US"), "email", "first_contact", to)
	emailID := e.begin(t, email)
	e.clock.Advance(time.Minute)
	post := postSend("bluesky", e.postTarget(t, "bluesky"))
	postID := e.begin(t, post)
	e.clock.Advance(3 * time.Minute)

	got, err := e.guard.Unresolved(t.Context())
	if err != nil {
		t.Fatalf("Unresolved: %v", err)
	}

	want := []safety.LedgerEntry{
		{ID: emailID, MessageID: email.MessageID, Channel: "email", Action: "first_contact", To: to, IntentAt: t0},
		{ID: postID, PostTargetID: post.PostTargetID, Channel: "bluesky", Action: "post", To: "bluesky",
			IntentAt: t0.Add(time.Minute)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Unresolved = %+v, want %+v, oldest first", got, want)
	}
}
