package safety_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ledgerRow is a send_ledger row as the tests inspect it. Unset times are
// zero.
type ledgerRow struct {
	intentAt, confirmedAt, failedAt time.Time
	externalID, failReason          string
}

func (e env) ledgerRow(t *testing.T, id int64) ledgerRow {
	t.Helper()
	var r ledgerRow
	var intentAt int64
	var confirmedAt, failedAt sql.NullInt64
	err := e.db.QueryRowContext(t.Context(), `SELECT intent_at, confirmed_at, failed_at, external_id, fail_reason
		FROM send_ledger WHERE id = ?`, id).Scan(&intentAt, &confirmedAt, &failedAt, &r.externalID, &r.failReason)
	if err != nil {
		t.Fatalf("reading ledger row %d: %v", id, err)
	}
	r.intentAt, r.confirmedAt, r.failedAt = store.FromMs(intentAt), store.FromMs(confirmedAt.Int64), store.FromMs(failedAt.Int64)
	return r
}

func (e env) rampStartedAt(t *testing.T) time.Time {
	t.Helper()
	var started time.Time
	if err := e.settings.Get(t.Context(), "ramp_started_at", &started); err != nil {
		t.Fatalf("reading ramp_started_at: %v", err)
	}
	return started
}

func TestBeginWritesAnIntentRowAndRecordsTheAttempt(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)

	id := e.begin(t, s)

	if r := e.ledgerRow(t, id); !r.intentAt.Equal(t0) || !r.confirmedAt.IsZero() || !r.failedAt.IsZero() {
		t.Errorf("ledger row = %+v, want an open intent at %v", r, t0)
	}
	attempted := e.actions(t, actionlog.SendAttempted)
	if len(attempted) != 1 || attempted[0].LeadID != l.ID || attempted[0].Channel != "email" ||
		attempted[0].Detail["message_id"] != float64(s.MessageID) {
		t.Errorf("send.attempted actions = %+v, want one for message %d", attempted, s.MessageID)
	}
}

func TestBeginTwiceReturnsErrAlreadySent(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	id := e.begin(t, s)

	// At the same instant the minimum gap would also refuse it: ErrAlreadySent
	// comes first for the same message.
	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrAlreadySent) {
		t.Errorf("Begin while unresolved = %v, want ErrAlreadySent", err)
	}
	e.confirm(t, id, "<1@example.com>")
	if _, err := e.guard.Begin(t.Context(), s); !errors.Is(err, safety.ErrAlreadySent) {
		t.Errorf("Begin after Confirm = %v, want ErrAlreadySent", err)
	}

	if n := e.count(t, "send_ledger"); n != 1 {
		t.Errorf("ledger rows = %d, want 1", n)
	}
	if attempted := e.actions(t, actionlog.SendAttempted); len(attempted) != 1 {
		t.Errorf("send.attempted actions = %d, want 1", len(attempted))
	}
}

func TestBeginRefusesWhenCapReachedAfterConcurrentAuthorize(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "email", "follow_up", 1)
	l := e.lead(t, "Example Dental", "example.com", "US")
	first, second := e.send(t, l, "email", "follow_up", to), e.send(t, l, "email", "follow_up", to)
	// Two jobs authorize before either begins, as after the Mac wakes.
	checkReason(t, e.authorize(t, first), "")
	checkReason(t, e.authorize(t, second), "")

	e.begin(t, first)
	e.clock.Advance(2 * time.Minute) // past the minimum gap, so only the cap stops it
	_, err := e.guard.Begin(t.Context(), second)

	if !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("second Begin = %v, want ErrNotNow", err)
	}
	if n := e.count(t, "send_ledger"); n != 1 {
		t.Errorf("ledger rows = %d, want 1", n)
	}
	if attempted := e.actions(t, actionlog.SendAttempted); len(attempted) != 1 {
		t.Errorf("send.attempted actions = %d, want 1", len(attempted))
	}
}

func TestBeginRefusesWithinNinetySecondsOfAnotherSend(t *testing.T) {
	e := newEnv(t)
	e.setCap(t, "email", "follow_up", 40)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.begin(t, e.send(t, l, "email", "follow_up", to))
	next := e.send(t, l, "email", "follow_up", to)
	e.clock.Advance(89 * time.Second)

	if _, err := e.guard.Begin(t.Context(), next); !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin 89s after another send = %v, want ErrNotNow", err)
	}
	if n := e.count(t, "send_ledger"); n != 1 {
		t.Errorf("ledger rows = %d, want 1", n)
	}

	e.clock.Advance(time.Second)
	e.begin(t, next) // 90 seconds after: allowed
}

func TestBeginIgnoresAFailedSendForTheGap(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.fail(t, e.begin(t, e.send(t, l, "email", "first_contact", to)), "connection refused")

	e.begin(t, e.send(t, l, "email", "first_contact", to))
}

func TestBeginAfterFailReusesRow(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	id := e.begin(t, s)
	e.fail(t, id, "connection refused")
	e.clock.Advance(time.Hour)

	again := e.begin(t, s)

	if again != id {
		t.Errorf("Begin after Fail = row %d, want the failed row %d", again, id)
	}
	r := e.ledgerRow(t, id)
	if !r.intentAt.Equal(t0.Add(time.Hour)) || !r.failedAt.IsZero() || r.failReason != "" {
		t.Errorf("ledger row = %+v, want an open intent at %v", r, t0.Add(time.Hour))
	}
	if n := e.count(t, "send_ledger"); n != 1 {
		t.Errorf("ledger rows = %d, want 1", n)
	}
	if attempted := e.actions(t, actionlog.SendAttempted); len(attempted) != 2 {
		t.Errorf("send.attempted actions = %d, want 2", len(attempted))
	}
}

func TestConfirmRecordsTheSendAndTheChannelsSuccess(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	id := e.begin(t, e.send(t, l, "email", "first_contact", to))
	e.clock.Advance(time.Second)
	sentAt := e.clock.Now()

	e.confirm(t, id, "<1@example.com>")

	if r := e.ledgerRow(t, id); !r.confirmedAt.Equal(sentAt) || r.externalID != "<1@example.com>" {
		t.Errorf("ledger row = %+v, want confirmed at %v with the external id", r, sentAt)
	}
	if st := e.channelState(t, "email"); st.Status != "ok" || !st.LastSuccess.Equal(sentAt) {
		t.Errorf("email state = %+v, want ok with last success %v", st, sentAt)
	}
	succeeded := e.actions(t, actionlog.SendSucceeded)
	if len(succeeded) != 1 || succeeded[0].LeadID != l.ID || succeeded[0].Channel != "email" {
		t.Errorf("send.succeeded actions = %+v, want one for lead %d", succeeded, l.ID)
	}
}

func TestConfirmSetsRampStartOnce(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.confirm(t, e.begin(t, e.send(t, l, "email", "first_contact", to)), "<1@example.com>")
	if got := e.rampStartedAt(t); !got.Equal(t0) {
		t.Fatalf("ramp_started_at = %v, want %v", got, t0)
	}
	e.clock.Advance(24 * time.Hour)
	e.confirm(t, e.begin(t, e.send(t, l, "email", "follow_up", to)), "<2@example.com>")

	if got := e.rampStartedAt(t); !got.Equal(t0) {
		t.Errorf("ramp_started_at = %v after a later send, want it kept at %v", got, t0)
	}
}

func TestConfirmOffEmailLeavesTheRampUnset(t *testing.T) {
	e := newEnv(t)
	e.resume(t, "linkedin")
	e.setCap(t, "linkedin", "message", 5)
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.confirm(t, e.begin(t, e.send(t, l, "linkedin", "message", "example-dental")), "")

	if got := e.rampStartedAt(t); !got.IsZero() {
		t.Errorf("ramp_started_at = %v, want unset: the ramp is for email", got)
	}
}

func TestFailRecordsTheReason(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	id := e.begin(t, e.send(t, l, "email", "first_contact", to))
	e.clock.Advance(time.Second)

	e.fail(t, id, "connection refused")

	if r := e.ledgerRow(t, id); !r.failedAt.Equal(t0.Add(time.Second)) || r.failReason != "connection refused" {
		t.Errorf("ledger row = %+v, want failed at %v with the reason", r, t0.Add(time.Second))
	}
	failed := e.actions(t, actionlog.SendFailed)
	if len(failed) != 1 || failed[0].Result != actionlog.ResultFailed || failed[0].Reason != "connection refused" ||
		failed[0].LeadID != l.ID || failed[0].Channel != "email" {
		t.Errorf("send.failed actions = %+v, want one failed for lead %d with the reason", failed, l.ID)
	}
}

func TestConfirmAndFailNeedAnOpenSend(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	confirmed := e.begin(t, e.send(t, l, "email", "first_contact", to))
	e.confirm(t, confirmed, "<1@example.com>")
	e.clock.Advance(90 * time.Second)
	failed := e.begin(t, e.send(t, l, "email", "first_contact", to))
	e.fail(t, failed, "connection refused")
	ctx := t.Context()

	calls := []struct {
		name string
		call func() error
	}{
		{"confirm an unknown row", func() error { return e.guard.Confirm(ctx, 999, "") }},
		{"confirm a confirmed row", func() error { return e.guard.Confirm(ctx, confirmed, "") }},
		{"confirm a failed row", func() error { return e.guard.Confirm(ctx, failed, "") }},
		{"fail a confirmed row", func() error { return e.guard.Fail(ctx, confirmed, "refused") }},
		{"fail a failed row", func() error { return e.guard.Fail(ctx, failed, "refused") }},
	}
	for _, c := range calls {
		if err := c.call(); err == nil {
			t.Errorf("%s: got no error", c.name)
		}
	}
	if n := len(e.actions(t, actionlog.SendSucceeded)) + len(e.actions(t, actionlog.SendFailed)); n != 2 {
		t.Errorf("send.succeeded and send.failed actions = %d, want only the first 2", n)
	}
}

func TestUnresolvedListsOnlyOldOpenIntents(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.confirm(t, e.begin(t, e.send(t, l, "email", "follow_up", to)), "<1@example.com>")
	e.clock.Advance(90 * time.Second) // Begin's minimum gap
	e.fail(t, e.begin(t, e.send(t, l, "email", "follow_up", to)), "connection refused")
	openAt := e.clock.Now()
	open := e.send(t, l, "email", "follow_up", to)
	openID := e.begin(t, open)
	e.clock.Advance(90 * time.Second)
	e.begin(t, e.send(t, l, "email", "follow_up", to)) // may still be sending
	e.clock.Advance(30 * time.Second)

	if got, err := e.guard.Unresolved(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("Unresolved at exactly two minutes = %+v, %v; want none", got, err)
	}

	e.clock.Advance(time.Second)
	got, err := e.guard.Unresolved(t.Context())
	if err != nil {
		t.Fatalf("Unresolved: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("Unresolved = %+v, want only the open intent older than two minutes", got)
	}
	want := safety.LedgerEntry{ID: openID, MessageID: open.MessageID, Channel: "email", Action: "follow_up", To: to}
	if g := got[0]; g.ID != want.ID || g.MessageID != want.MessageID || g.Channel != want.Channel ||
		g.Action != want.Action || g.To != want.To || !g.IntentAt.Equal(openAt) {
		t.Errorf("Unresolved()[0] = %+v, want %+v with IntentAt %v", g, want, openAt)
	}
}
