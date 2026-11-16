package safety_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func (e env) syncFleet(t *testing.T) {
	t.Helper()
	if err := e.guard.SyncFleet(t.Context()); err != nil {
		t.Fatalf("SyncFleet: %v", err)
	}
}

// cursor returns the setting key, one of the fleet cursors.
func (e env) cursor(t *testing.T, key string) int64 {
	t.Helper()
	var n int64
	if err := e.settings.Get(t.Context(), key, &n); err != nil {
		t.Fatalf("reading %s: %v", key, err)
	}
	return n
}

// suppressionID returns the id of the local entry for value.
func (e env) suppressionID(t *testing.T, value string) int64 {
	t.Helper()
	var id int64
	if err := e.db.QueryRowContext(t.Context(), `SELECT id FROM suppressions WHERE value = ?`, value).Scan(&id); err != nil {
		t.Fatalf("finding the entry for %q: %v", value, err)
	}
	return id
}

// joinFleet returns e with a guard over the same database that belongs to f,
// as when a version 1 bot joins a fleet.
func (e env) joinFleet(f *fakeFleet) env {
	e.guard = safety.New(e.db, e.settings, e.log, e.notify, e.clock, safety.WithFleet(f))
	return e
}

// reply records that lead l replied now, as the inbox does.
func (e env) reply(t *testing.T, l leads.Lead) {
	t.Helper()
	_, err := e.log.Record(t.Context(), actionlog.Entry{Type: actionlog.ReplyReceived, Channel: "email", LeadID: l.ID,
		Result: actionlog.ResultSuccess, Detail: map[string]any{"message_id": 999}})
	if err != nil {
		t.Fatalf("recording the reply: %v", err)
	}
}

func TestSyncSendsExistingEntriesInOrderAndAdvancesCursor(t *testing.T) {
	alone := newEnv(t)
	l := alone.lead(t, "Example Dental", "example.com", "US")
	alone.suppress(t, safety.Suppression{Kind: "email", Value: "zed@example.com", Reason: "stop"})
	alone.suppress(t, safety.Suppression{Kind: "lead", LeadID: l.ID, Reason: "stop"})
	alone.suppress(t, safety.Suppression{Kind: "domain", Value: "example.org", Reason: "bounce"})
	alone.suppress(t, safety.Suppression{Kind: "email", Value: "amy@example.com", Reason: "owner"})
	alone.suppress(t, safety.Suppression{Kind: "handle", Value: "sam-example", Reason: "stop"})
	f := newFakeFleet()
	e := alone.joinFleet(f)

	e.syncFleet(t)

	want := []fleetclient.Suppression{
		{Kind: "email", Value: "zed@example.com", Reason: "stop"},
		{Kind: "domain", Value: "example.org", Reason: "bounce"},
		{Kind: "email", Value: "amy@example.com", Reason: "owner"},
	}
	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("the fleet received %+v, want %+v", f.suppressions, want)
	}
	if got, want := e.cursor(t, "fleet_suppression_cursor"), e.suppressionID(t, "amy@example.com"); got != want {
		t.Errorf("fleet_suppression_cursor = %d, want %d, the last entry sent", got, want)
	}

	e.syncFleet(t)

	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("after a second sync the fleet has %+v, want nothing more than %+v", f.suppressions, want)
	}
}

func TestSyncStopsAtTheFirstFailureAndResumesThere(t *testing.T) {
	alone := newEnv(t)
	for _, v := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		alone.suppress(t, safety.Suppression{Kind: "email", Value: v, Reason: "stop"})
	}
	f := newFakeFleet()
	e := alone.joinFleet(f)
	f.fail = func(v string) error {
		if v == "b@example.com" {
			return errDown
		}
		return nil
	}

	if err := e.guard.SyncFleet(t.Context()); !errors.Is(err, fleetclient.ErrUnreachable) {
		t.Fatalf("SyncFleet error = %v, want ErrUnreachable", err)
	}
	if got, want := e.cursor(t, "fleet_suppression_cursor"), e.suppressionID(t, "a@example.com"); got != want {
		t.Errorf("fleet_suppression_cursor = %d, want %d: it stops before the entry that failed", got, want)
	}
	f.fail = nil
	e.syncFleet(t)

	var got []string
	for _, s := range f.suppressions {
		got = append(got, s.Value)
	}
	if want := []string{"a@example.com", "b@example.com", "c@example.com"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the fleet received %v, want %v", got, want)
	}
}

func TestSyncMarksRepliedLeads(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.sendEmail(t, l, to)
	e.clock.Advance(time.Hour)
	e.reply(t, l)

	e.syncFleet(t)

	sent := fleetclient.Claim{Email: to, Domain: "example.com", At: t0}
	replied := fleetclient.Claim{Email: to, Domain: "example.com", At: t0.Add(time.Hour), Replied: true}
	// Confirm's own claim, then the sync's: the send again, then the reply.
	want := []fleetclient.Claim{sent, sent, replied}
	if !reflect.DeepEqual(f.claims, want) {
		t.Errorf("claims = %+v, want %+v", f.claims, want)
	}

	e.syncFleet(t)

	if !reflect.DeepEqual(f.claims, want) {
		t.Errorf("after a second sync claims = %+v, want nothing more than %+v", f.claims, want)
	}
}

func TestSyncRetriesAFailedConfirmClaim(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	checkReason(t, e.authorize(t, s), "")
	id := e.begin(t, s)
	f.down()
	e.confirm(t, id, "sent-1@example.com")
	f.fail = nil

	e.syncFleet(t)

	if want := []fleetclient.Claim{{Email: to, Domain: "example.com", At: t0}}; !reflect.DeepEqual(f.claims, want) {
		t.Errorf("claims = %+v, want %+v", f.claims, want)
	}
}

func TestSyncTakesAHeldAnswerAsAnAnswer(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.sendEmail(t, l, to)
	f.answer = fleetclient.CheckResult{Reason: "held", HolderSlot: 2}

	e.syncFleet(t)
	e.syncFleet(t)

	if len(f.claims) != 2 {
		t.Errorf("claims = %+v, want Confirm's and one from the first sync only", f.claims)
	}
}

func TestSyncStopsClaimingAtTheFirstFailure(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.sendEmail(t, l, to)
	e.reply(t, l)
	f.down()

	if err := e.guard.SyncFleet(t.Context()); !errors.Is(err, fleetclient.ErrUnreachable) {
		t.Fatalf("SyncFleet error = %v, want ErrUnreachable", err)
	}
	if got := e.cursor(t, "fleet_claim_cursor"); got != 0 {
		t.Errorf("fleet_claim_cursor = %d, want 0: nothing reached the fleet", got)
	}
	f.fail = nil
	e.syncFleet(t)

	if n := len(f.claims); n != 3 || !f.claims[2].Replied {
		t.Errorf("claims = %+v, want Confirm's, then the send and the reply", f.claims)
	}
}

func TestSyncSkipsAReplyFromALeadNeverEmailed(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	e.reply(t, l)

	e.syncFleet(t)

	if len(f.claims) != 0 {
		t.Errorf("claims = %+v, want none: the bot never wrote to this lead", f.claims)
	}
	if e.cursor(t, "fleet_claim_cursor") == 0 {
		t.Error("fleet_claim_cursor did not move past the reply")
	}
}

func TestFleetGuardReturnsErrorsWhenTheStoreFails(t *testing.T) {
	e := newFleetEnv(t, newFakeFleet())
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	if err := e.db.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}

	if _, err := e.guard.Begin(t.Context(), s); err == nil || errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin on a closed database = %v, want an error other than ErrNotNow", err)
	}
	if err := e.guard.SyncFleet(t.Context()); err == nil {
		t.Error("SyncFleet on a closed database: got no error")
	}
}
