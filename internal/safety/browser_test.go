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
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// handle is the LinkedIn handle of the person browserEnv.person stores, and
// post the address of a post of theirs.
const (
	handle = "in/sam-example"
	post   = "https://www.linkedin.com/feed/update/urn:li:activity:1"
)

// browserEnv is an env whose guard knows browser channels, with the signals
// store it reads.
type browserEnv struct {
	env
	signals *signals.Store
}

// newBrowserEnv returns a browserEnv with LinkedIn on, in fleet f unless f
// is nil.
func newBrowserEnv(t *testing.T, f *fakeFleet) browserEnv {
	t.Helper()
	e := browserEnv{env: newEnv(t)}
	e.signals = signals.New(e.db, e.log, e.clock)
	e.env = e.rebuild(f)
	e.resume(t, "linkedin")
	return e
}

// rebuild returns e.env with a guard built WithSignals over the same
// database, in fleet f unless f is nil.
func (e browserEnv) rebuild(f *fakeFleet) env {
	opts := []safety.Option{safety.WithSignals(e.signals)}
	if f != nil {
		opts = append(opts, safety.WithFleet(f))
	}
	e.guard = safety.New(e.db, e.settings, e.log, e.notify, e.clock, opts...)
	return e.env
}

// person stores a person with the LinkedIn handle `handle`, written as a
// person might paste it.
func (e browserEnv) person(t *testing.T) leads.Lead {
	t.Helper()
	return e.upsert(t, leads.NewLead{Kind: "person", Name: "Sam Example", Country: "US",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "@In/Sam-Example", Published: true}}})
}

// signal records a signal of kind for lead l on LinkedIn, at url.
func (e browserEnv) signal(t *testing.T, l leads.Lead, kind, url string) {
	t.Helper()
	_, _, err := e.signals.Record(t.Context(), signals.Signal{LeadID: l.ID, Channel: "linkedin", Kind: kind,
		URL: url, ExternalID: kind + "|" + url, At: e.clock.Now()})
	if err != nil {
		t.Fatalf("recording a %s signal: %v", kind, err)
	}
}

// comment is a comment on `post` for lead l, which its intent_post allows.
func (e browserEnv) comment(t *testing.T, l leads.Lead) safety.Send {
	t.Helper()
	e.signal(t, l, "intent_post", post)
	return e.send(t, l, "linkedin", "comment", post)
}

// checkBrowserBlocked fails t unless the latest send.blocked action is on
// LinkedIn for lead leadID with reason.
func checkBrowserBlocked(t *testing.T, e env, leadID int64, reason string) {
	t.Helper()
	blocked := e.actions(t, actionlog.SendBlocked)
	if len(blocked) == 0 || blocked[0].Reason != reason || blocked[0].LeadID != leadID ||
		blocked[0].Channel != "linkedin" {
		t.Errorf("send.blocked actions = %+v, want the latest on linkedin for lead %d with reason %q",
			blocked, leadID, reason)
	}
}

func TestBrowserSendChecksTheHandleWhateverTheTarget(t *testing.T) {
	t.Run("a suppressed handle blocks a comment on a post", func(t *testing.T) {
		e := newBrowserEnv(t, nil)
		l := e.person(t)
		s := e.comment(t, l)
		e.suppress(t, safety.Suppression{Kind: "handle", Value: "IN/sam-example", Reason: "stop"})

		checkReason(t, e.authorize(t, s), "suppressed")
		checkBrowserBlocked(t, e.env, l.ID, "suppressed")
	})
	t.Run("a suppressed lead blocks it before its signals are read", func(t *testing.T) {
		e := newBrowserEnv(t, nil)
		l := e.person(t)
		e.suppress(t, safety.Suppression{Kind: "lead", LeadID: l.ID, Reason: "stop"})

		checkReason(t, e.authorize(t, e.send(t, l, "linkedin", "connect", handle)), "suppressed")
	})
	t.Run("the fleet is asked about the handle and the action", func(t *testing.T) {
		f := newFakeFleet()
		e := newBrowserEnv(t, f)
		l := e.person(t)

		checkReason(t, e.authorize(t, e.comment(t, l)), "")

		want := []fleetclient.CheckRequest{{To: handle, Name: "Sam Example", Country: "US", Action: "comment",
			Channel: "linkedin"}}
		if !reflect.DeepEqual(f.checks, want) {
			t.Errorf("checks = %+v, want %+v", f.checks, want)
		}
	})
	t.Run("the fleet's suppressed answer suppresses the handle", func(t *testing.T) {
		f := newFakeFleet()
		e := newBrowserEnv(t, f)
		l := e.person(t)
		f.answer = fleetclient.CheckResult{Reason: "suppressed"}

		checkReason(t, e.authorize(t, e.comment(t, l)), "fleet_suppressed")

		if m := e.suppressed(t, l, handle); m != safety.MatchExact {
			t.Errorf("Suppressed(%q) after the fleet's answer = %q, want exact", handle, m)
		}
	})
}

func TestLeadWithoutAHandleIsNoSignal(t *testing.T) {
	e := newBrowserEnv(t, nil)
	l := e.upsert(t, leads.NewLead{Kind: "person", Name: "Sam Example", Country: "US",
		Identities: []leads.Identity{
			{Channel: "email", Kind: "email", Value: "sam@example.com", Published: true},
			{Channel: "x", Kind: "handle", Value: "sam-example", Published: true},
		}})

	d := e.authorize(t, e.comment(t, l))

	checkReason(t, d, "no_signal")
	if !d.RetryAt.IsZero() {
		t.Errorf("RetryAt = %v, want none", d.RetryAt)
	}
	checkBrowserBlocked(t, e.env, l.ID, "no_signal")
}

func TestNoSignalRefusesEachActionWithoutItsSignal(t *testing.T) {
	other := "https://www.linkedin.com/feed/update/urn:li:activity:2"
	cases := []struct {
		name, action, target string
		signals              []string // kinds recorded, each on post
		want                 string
	}{
		{"comment with no signal", "comment", post, nil, "no_signal"},
		{"comment on another post", "comment", other, []string{"intent_post"}, "no_signal"},
		{"comment after a reply only", "comment", post, []string{"comment_reply"}, "no_signal"},
		{"comment on the intent post", "comment", post, []string{"intent_post"}, ""},
		{"connect with no signal", "connect", handle, nil, "no_signal"},
		{"connect after a message only", "connect", handle, []string{"message"}, "no_signal"},
		{"connect after an intent post", "connect", handle, []string{"intent_post"}, ""},
		{"connect after a comment reply", "connect", handle, []string{"comment_reply"}, ""},
		{"message with no signal", "message", handle, nil, "no_signal"},
		{"message after an intent post only", "message", handle, []string{"intent_post", "comment_reply"}, "no_signal"},
		{"message after an accepted connection", "message", handle, []string{"connection_accepted"}, ""},
		{"message after their message", "message", handle, []string{"message"}, ""},
		{"message to another handle", "message", "in/someone-else", []string{"connection_accepted"}, "no_signal"},
		{"connect to another handle", "connect", "in/someone-else", []string{"intent_post"}, "no_signal"},
		{"message to the handle as pasted", "message", "@IN/Sam-Example", []string{"message"}, ""},
		{"an action no signal allows", "first_contact", handle, []string{"intent_post", "message"}, "no_signal"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newBrowserEnv(t, nil)
			l := e.person(t)
			for _, kind := range c.signals {
				e.signal(t, l, kind, post)
			}

			checkReason(t, e.authorize(t, e.send(t, l, "linkedin", c.action, c.target)), c.want)
		})
	}
}

func TestFleetAccountReasonsMapAndRetry(t *testing.T) {
	cases := []struct {
		answer, want string
		retryAt      time.Time
	}{
		{"account_stopped", "fleet_account_stopped", time.Time{}},
		{"account_not_live", "fleet_account_not_live", time.Time{}},
		// t0 is a Monday at 10:00; the window opens again on Tuesday at 09:00.
		{"account_cap", "fleet_account_cap", at(17, 9, 0)},
	}
	for _, c := range cases {
		t.Run(c.answer, func(t *testing.T) {
			f := newFakeFleet()
			e := newBrowserEnv(t, f)
			l := e.person(t)
			f.answer = fleetclient.CheckResult{Reason: c.answer}

			d := e.authorize(t, e.comment(t, l))

			checkReason(t, d, c.want)
			if !d.RetryAt.Equal(c.retryAt) {
				t.Errorf("RetryAt = %v, want %v", d.RetryAt, c.retryAt)
			}
			checkBrowserBlocked(t, e.env, l.ID, c.want)
		})
	}
}

func TestBeginRecheckRefusesAStoppedAccount(t *testing.T) {
	f := newFakeFleet()
	e := newBrowserEnv(t, f)
	l := e.person(t)
	s := e.comment(t, l)
	checkReason(t, e.authorize(t, s), "")
	f.answer = fleetclient.CheckResult{Reason: "account_stopped"}

	_, err := e.guard.Begin(t.Context(), s)

	if !errors.Is(err, safety.ErrNotNow) {
		t.Errorf("Begin error = %v, want ErrNotNow", err)
	}
	if n := e.count(t, "send_ledger"); n != 0 {
		t.Errorf("send_ledger has %d rows, want 0", n)
	}
	if len(f.checks) != 2 || f.checks[1].To != handle || f.checks[1].Channel != "linkedin" ||
		f.checks[1].Action != "comment" {
		t.Errorf("checks = %+v, want two, the second about a comment to %s on linkedin", f.checks, handle)
	}
}

func TestConfirmClaimsTheHandle(t *testing.T) {
	f := newFakeFleet()
	e := newBrowserEnv(t, f)
	l := e.person(t)
	s := e.comment(t, l)
	checkReason(t, e.authorize(t, s), "")

	e.confirm(t, e.begin(t, s), "linkedin-1")

	want := []fleetclient.Claim{{At: t0, Channel: "linkedin", Handle: handle}}
	if !reflect.DeepEqual(f.claims, want) {
		t.Errorf("claims = %+v, want %+v", f.claims, want)
	}
}

// The lead's handle went between Begin and Confirm. The send still counts,
// and there is no handle to claim.
func TestConfirmWithoutAHandleClaimsNothing(t *testing.T) {
	f := newFakeFleet()
	e := newBrowserEnv(t, f)
	l := e.person(t)
	s := e.comment(t, l)
	checkReason(t, e.authorize(t, s), "")
	id := e.begin(t, s)
	if _, err := e.db.ExecContext(t.Context(), `DELETE FROM lead_identities WHERE lead_id = ?`, l.ID); err != nil {
		t.Fatalf("removing the handle: %v", err)
	}

	e.confirm(t, id, "linkedin-1")

	if len(f.claims) != 0 {
		t.Errorf("claims = %+v, want none", f.claims)
	}
	if got := e.actions(t, actionlog.SendSucceeded); len(got) != 1 {
		t.Errorf("send.succeeded actions = %+v, want one", got)
	}
}

func TestConfirmOfAPostClaimsNothing(t *testing.T) {
	f := newFakeFleet()
	e := newBrowserEnv(t, f)
	s := postSend("linkedin", e.postTarget(t, "linkedin"))
	checkReason(t, e.authorize(t, s), "")

	e.confirm(t, e.begin(t, s), "post-1")

	if len(f.claims) != 0 || len(f.checks) != 0 {
		t.Errorf("checks = %+v, claims = %+v, want none: a post reaches no person", f.checks, f.claims)
	}
}

func TestSyncClaimsHandlesForBrowserSendsAndReplies(t *testing.T) {
	alone := newBrowserEnv(t, nil)
	l := alone.person(t)
	s := alone.comment(t, l)
	checkReason(t, alone.authorize(t, s), "")
	alone.confirm(t, alone.begin(t, s), "linkedin-1")
	alone.advanceTo(t, t0.Add(time.Hour))
	stranger := alone.lead(t, "Example Dental", "example.com", "US")
	for _, id := range []int64{l.ID, stranger.ID} {
		_, err := alone.log.Record(t.Context(), actionlog.Entry{Type: actionlog.ReplyReceived, Channel: "linkedin",
			LeadID: id, Result: actionlog.ResultSuccess})
		if err != nil {
			t.Fatalf("recording a reply: %v", err)
		}
	}
	f := newFakeFleet()
	e := alone.rebuild(f)

	e.syncFleet(t)

	want := []fleetclient.Claim{
		{At: t0, Channel: "linkedin", Handle: handle},
		{At: t0.Add(time.Hour), Replied: true, Channel: "linkedin", Handle: handle},
	}
	if !reflect.DeepEqual(f.claims, want) {
		t.Errorf("claims = %+v, want %+v: a lead with no handle there has nothing to claim", f.claims, want)
	}
}

func TestHandleSuppressionsReachTheFleetIncludingOldOnes(t *testing.T) {
	alone := newEnv(t)
	alone.suppress(t, safety.Suppression{Kind: "handle", Value: "in/old-example", Reason: "stop"})
	alone.suppress(t, safety.Suppression{Kind: "email", Value: to, Reason: "stop"})
	// The bot had sent its email entries before handles were shared.
	alone.set(t, "fleet_suppression_cursor", alone.suppressionID(t, to))
	f := newFakeFleet()
	e := browserEnv{env: alone, signals: signals.New(alone.db, alone.log, alone.clock)}
	e.env = e.rebuild(f)

	e.syncFleet(t)
	e.suppress(t, safety.Suppression{Kind: "handle", Value: "@In/New-Example", Reason: "stop"})

	want := []fleetclient.Suppression{
		{Kind: "handle", Value: "in/old-example", Reason: "stop"},
		{Kind: "handle", Value: "in/new-example", Reason: "stop"},
	}
	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("the fleet received %+v, want %+v", f.suppressions, want)
	}
	if got, want := e.cursor(t, "fleet_handle_cursor"), e.suppressionID(t, "in/old-example"); got != want {
		t.Errorf("fleet_handle_cursor = %d, want %d, the last handle sent", got, want)
	}
}

func TestHandleSuppressionWhileFleetDownIsSentBySync(t *testing.T) {
	f := newFakeFleet()
	e := newBrowserEnv(t, f)
	f.down()
	e.suppress(t, safety.Suppression{Kind: "handle", Value: handle, Reason: "stop"})

	if err := e.guard.SyncFleet(t.Context()); err == nil {
		t.Fatal("SyncFleet with the fleet down returned no error")
	}
	if got := e.cursor(t, "fleet_handle_cursor"); got != 0 {
		t.Fatalf("fleet_handle_cursor = %d while the fleet is down, want 0", got)
	}
	f.fail = nil
	e.syncFleet(t)

	want := []fleetclient.Suppression{{Kind: "handle", Value: handle, Reason: "stop"}}
	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("the fleet received %+v, want %+v", f.suppressions, want)
	}
}
