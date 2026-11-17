package inbox_test

import (
	"fmt"
	"testing"
)

const unsubscribe = "Please unsubscribe me."

// people are the five leads whose stop requests reach the PRD-v2 §9.3
// minimum.
var people = []string{"acme", "globex", "initech", "umbrella", "hooli"}

// exec runs query, failing the test on an error.
func (e *env) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := e.db.ExecContext(t.Context(), query); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// classifyAll runs inbox.classify for each reply in turn.
func (e *env) classifyAll(t *testing.T, replies ...int64) {
	t.Helper()
	for _, id := range replies {
		if err := e.classify(t, id); err != nil {
			t.Fatalf("classifying reply %d: %v", id, err)
		}
	}
}

// stopsFromPeople seeds people, each with one stop request received, and
// returns the replies' ids.
func (e *env) stopsFromPeople(t *testing.T) []int64 {
	t.Helper()
	var replies []int64
	for _, name := range people {
		_, reply := e.received(t, name, unsubscribe)
		replies = append(replies, reply.ID)
	}
	return replies
}

// stops returns how many stop requests mailbox 1 has recorded.
func (e *env) stops(t *testing.T) int {
	t.Helper()
	return e.count(t, `SELECT COUNT(*) FROM mailbox_events WHERE kind = 'stop' AND mailbox_id = 1`)
}

func TestRepeatedStopsFromOneLeadCountOnce(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	var ids []string
	for i := range 5 {
		ids = append(ids, fmt.Sprintf("stop%d.acme@example.net", i+1))
		e.replyFrom(s.address, "acme", ids[i], unsubscribe)
	}
	e.refresh(t)

	for _, id := range ids {
		e.classifyAll(t, e.stored(t, id).ID)
	}

	if n := e.stops(t); n != 1 {
		t.Errorf("%d stop requests recorded for one lead's five replies, want 1", n)
	}
	if got := e.mailbox(t, 1); got.Status != "ok" {
		t.Errorf("mailbox 1 = %s (%s), want ok", got.Status, got.PauseReason)
	}
}

func TestFiveStopsFromFivePeoplePause(t *testing.T) {
	e := newEnv(t)
	replies := e.stopsFromPeople(t)

	e.classifyAll(t, replies[:4]...)
	if got := e.mailbox(t, 1); got.Status != "ok" {
		t.Fatalf("mailbox 1 = %s (%s) after four people asked to stop, want ok", got.Status, got.PauseReason)
	}
	e.classifyAll(t, replies[4])

	if got := e.mailbox(t, 1); got.Status != "paused" || got.PauseReason != "stop_requests" {
		t.Errorf("mailbox 1 = %s (%s), want paused (stop_requests)", got.Status, got.PauseReason)
	}
	if n := e.stops(t); n != len(people) {
		t.Errorf("%d stop requests recorded, want %d", n, len(people))
	}
}

func TestReviewAllRunsOnRetryAfterAPause(t *testing.T) {
	e := newEnv(t)
	replies := e.stopsFromPeople(t)
	e.exec(t, `UPDATE campaigns SET trust = 'trusted'`)
	e.classifyAll(t, replies[:4]...)
	// ReviewAll fails once, after the fifth stop request's pause commits.
	e.exec(t, `CREATE TRIGGER trust_locked BEFORE UPDATE OF trust ON campaigns
		BEGIN SELECT RAISE(ABORT, 'trust is locked'); END`)

	if err := e.classify(t, replies[4]); err == nil {
		t.Fatal("classify succeeded while trust could not change, want ReviewAll's error")
	}
	if got := e.mailbox(t, 1); got.Status != "paused" || got.PauseReason != "stop_requests" {
		t.Fatalf("mailbox 1 = %s (%s) after the failed attempt, want paused (stop_requests)", got.Status,
			got.PauseReason)
	}
	e.exec(t, `DROP TRIGGER trust_locked`)
	if err := e.classify(t, replies[4]); err != nil {
		t.Fatalf("retrying the fifth reply: %v", err)
	}

	if n := e.count(t, `SELECT COUNT(*) FROM campaigns WHERE trust = 'review_all'`); n != len(people) {
		t.Errorf("%d campaigns back to review all after the retry, want %d", n, len(people))
	}
}

func TestStopAtMailboxPausedForBouncesKeepsTrust(t *testing.T) {
	e := newEnv(t)
	_, reply := e.received(t, "acme", unsubscribe)
	e.exec(t, `UPDATE campaigns SET trust = 'trusted'`)
	if err := e.pool.Pause(t.Context(), 1, "bounces"); err != nil {
		t.Fatalf("pausing mailbox 1 for bounces: %v", err)
	}

	e.classifyAll(t, reply.ID)

	if n := e.count(t, `SELECT COUNT(*) FROM campaigns WHERE trust = 'trusted'`); n != 1 {
		t.Errorf("%d campaigns trusted after a stop at a mailbox paused for bounces, want 1", n)
	}
}
