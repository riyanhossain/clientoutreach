package safety_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// fakeFleet stands in for the fleet's internal API. Check and Claim answer
// answer. When fail is set, every call fails with what fail returns for the
// call's address, value or server, unless that is nil. checks holds every
// check asked; suppressions, claims, pauses and resumes hold only what the
// fleet accepted.
type fakeFleet struct {
	answer          fleetclient.CheckResult
	fail            func(value string) error
	checks          []fleetclient.CheckRequest
	suppressions    []fleetclient.Suppression
	claims          []fleetclient.Claim
	pauses, resumes []fleetclient.ServerPause
}

// newFakeFleet returns a fleet that allows every send.
func newFakeFleet() *fakeFleet {
	return &fakeFleet{answer: fleetclient.CheckResult{Allowed: true}}
}

// errDown is what a registry that cannot answer returns.
var errDown = errors.New("checking a send: database is locked")

// down makes every call fail as a registry that cannot answer does.
func (f *fakeFleet) down() { f.fail = func(string) error { return errDown } }

func (f *fakeFleet) err(value string) error {
	if f.fail == nil {
		return nil
	}
	return f.fail(value)
}

func (f *fakeFleet) Check(_ context.Context, r fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	f.checks = append(f.checks, r)
	if err := f.err(r.To); err != nil {
		return fleetclient.CheckResult{}, err
	}
	return f.answer, nil
}

func (f *fakeFleet) Suppress(_ context.Context, s fleetclient.Suppression) error {
	if err := f.err(s.Value); err != nil {
		return err
	}
	f.suppressions = append(f.suppressions, s)
	return nil
}

func (f *fakeFleet) Claim(_ context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error) {
	if err := f.err(c.Email); err != nil {
		return fleetclient.CheckResult{}, err
	}
	f.claims = append(f.claims, c)
	return f.answer, nil
}

func (f *fakeFleet) PauseServer(_ context.Context, p fleetclient.ServerPause) error {
	if err := f.err(p.ServerIPv4); err != nil {
		return err
	}
	f.pauses = append(f.pauses, p)
	return nil
}

func (f *fakeFleet) ResumeServer(_ context.Context, p fleetclient.ServerPause) error {
	if err := f.err(p.ServerIPv4); err != nil {
		return err
	}
	f.resumes = append(f.resumes, p)
	return nil
}

// newFleetEnv returns an env whose guard asks f before every send.
func newFleetEnv(t *testing.T, f *fakeFleet) env {
	t.Helper()
	return newEnv(t, safety.WithFleet(f))
}

// sendEmail authorizes, begins and confirms an email to the address `to` for
// lead l, failing t unless every step succeeds.
func (e env) sendEmail(t *testing.T, l leads.Lead, to string) {
	t.Helper()
	s := e.send(t, l, "email", "first_contact", to)
	checkReason(t, e.authorize(t, s), "")
	e.confirm(t, e.begin(t, s), "sent-1@example.com")
}

func TestAuthorizeWithoutFleetIsUnchanged(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "US")
	other := e.lead(t, "Example Clinic", "example.org", "US")
	e.suppress(t, safety.Suppression{Kind: "email", Value: "info@example.org", Reason: "stop"})

	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "")
	checkReason(t, e.authorize(t, e.send(t, other, "email", "first_contact", "info@example.org")), "suppressed")
	if err := e.guard.SyncFleet(t.Context()); err != nil {
		t.Errorf("SyncFleet without a fleet: %v", err)
	}
	if got := e.cursor(t, "fleet_suppression_cursor"); got != 0 {
		t.Errorf("fleet_suppression_cursor = %d, want 0: there is no fleet to send to", got)
	}
}

func TestFleetSuppressedBlocksAndIsCopiedLocally(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	f.answer = fleetclient.CheckResult{Reason: "suppressed"}

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, "fleet_suppressed")
	if !d.RetryAt.IsZero() {
		t.Errorf("RetryAt = %v, want none", d.RetryAt)
	}
	checkBlocked(t, e, l.ID, "fleet_suppressed")
	if m := e.suppressed(t, l, to); m != safety.MatchExact {
		t.Errorf("Suppressed after the fleet's answer = %q, want exact", m)
	}
	var reason string
	err := e.db.QueryRowContext(t.Context(), `SELECT reason FROM suppressions WHERE kind = 'email' AND value = ?`, to).
		Scan(&reason)
	if err != nil || reason != "fleet" {
		t.Errorf("local entry reason = %q (%v), want fleet", reason, err)
	}
}

func TestHeldWithLapseRetriesThen(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	lapse := t0.Add(20 * 24 * time.Hour)
	f.answer = fleetclient.CheckResult{Reason: "held", HolderAgentID: "ag_cccccccccccc", HeldUntil: lapse}

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, "fleet_held")
	if !d.RetryAt.Equal(lapse) {
		t.Errorf("RetryAt = %v, want the lapse %v", d.RetryAt, lapse)
	}
	checkBlocked(t, e, l.ID, "fleet_held")
}

// The holder's lead replied, so the fleet gives no lapse. A refusal without a
// retry time is what makes the sequence runner end the enrolment.
func TestHeldForGoodEndsTheEnrolment(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	f.answer = fleetclient.CheckResult{Reason: "held", HolderAgentID: "ag_cccccccccccc"}

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, "fleet_held")
	if !d.RetryAt.IsZero() {
		t.Errorf("RetryAt = %v, want none", d.RetryAt)
	}
	checkBlocked(t, e, l.ID, "fleet_held")
	if m := e.suppressed(t, l, to); m != safety.MatchNone {
		t.Errorf("Suppressed = %q, want none: a held contact is not on the do-not-contact list", m)
	}
}

func TestFleetUnreachableBlocksWithRetryInFiveMinutes(t *testing.T) {
	errs := []error{errDown, errors.New(`checking a send for agent "": invalid request`)}
	for _, fleetErr := range errs {
		t.Run(fleetErr.Error(), func(t *testing.T) {
			f := newFakeFleet()
			e := newFleetEnv(t, f)
			l := e.lead(t, "Example Dental", "example.com", "US")
			f.fail = func(string) error { return fleetErr }

			d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

			checkReason(t, d, "fleet_unreachable")
			if want := t0.Add(5 * time.Minute); !d.RetryAt.Equal(want) {
				t.Errorf("RetryAt = %v, want %v", d.RetryAt, want)
			}
			checkBlocked(t, e, l.ID, "fleet_unreachable")
		})
	}
}

func TestFleetIsAskedAfterLocalSuppressionAndBeforeCountry(t *testing.T) {
	t.Run("a local entry blocks without asking the fleet", func(t *testing.T) {
		f := newFakeFleet()
		e := newFleetEnv(t, f)
		l := e.lead(t, "Example Dental", "example.com", "US")
		e.suppress(t, safety.Suppression{Kind: "email", Value: to, Reason: "stop"})

		checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "suppressed")
		if len(f.checks) != 0 {
			t.Errorf("the fleet was asked %d times, want 0", len(f.checks))
		}
	})
	t.Run("the fleet answers before the country rule", func(t *testing.T) {
		f := newFakeFleet()
		e := newFleetEnv(t, f)
		l := e.lead(t, "Example Dental", "example.com", "JP")
		f.answer = fleetclient.CheckResult{Reason: "suppressed"}

		checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "fleet_suppressed")
		want := []fleetclient.CheckRequest{{To: to, Domain: "example.com", Name: "Example Dental", Country: "JP"}}
		if !reflect.DeepEqual(f.checks, want) {
			t.Errorf("checks = %+v, want %+v", f.checks, want)
		}
	})
}

func TestBeginRechecksFleet(t *testing.T) {
	refusals := []struct {
		name  string
		after func(f *fakeFleet)
	}{
		{"suppressed", func(f *fakeFleet) { f.answer = fleetclient.CheckResult{Reason: "suppressed"} }},
		{"held", func(f *fakeFleet) {
			f.answer = fleetclient.CheckResult{Reason: "held", HolderAgentID: "ag_dddddddddddd"}
		}},
		{"unreachable", func(f *fakeFleet) { f.down() }},
	}
	for _, r := range refusals {
		t.Run(r.name, func(t *testing.T) {
			f := newFakeFleet()
			e := newFleetEnv(t, f)
			l := e.lead(t, "Example Dental", "example.com", "US")
			s := e.send(t, l, "email", "first_contact", to)
			checkReason(t, e.authorize(t, s), "")
			r.after(f)

			_, err := e.guard.Begin(t.Context(), s)

			if !errors.Is(err, safety.ErrNotNow) {
				t.Errorf("Begin error = %v, want ErrNotNow", err)
			}
			if n := e.count(t, "send_ledger"); n != 0 {
				t.Errorf("send_ledger has %d rows, want 0", n)
			}
			if len(f.checks) != 2 {
				t.Errorf("the fleet was asked %d times, want 2: at Authorize and at Begin", len(f.checks))
			}
		})
	}
}

func TestConfirmClaimsAddressAndDomain(t *testing.T) {
	cases := []struct{ name, site, to, wantDomain string }{
		{"business domain", "example.com", to, "example.com"},
		{"free-mail domain is not claimed", "gmail.com", "info@gmail.com", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeFleet()
			e := newFleetEnv(t, f)
			l := e.lead(t, "Example Dental", c.site, "US")

			e.sendEmail(t, l, c.to)

			want := []fleetclient.Claim{{Email: c.to, Domain: c.wantDomain, At: t0}}
			if !reflect.DeepEqual(f.claims, want) {
				t.Errorf("claims = %+v, want %+v", f.claims, want)
			}
		})
	}
}

func TestConfirmClaimsOnlyEmail(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	e.resume(t, "linkedin")
	e.setCap(t, "linkedin", "message", 5)
	l := e.upsert(t, leads.NewLead{Kind: "person", Name: "Sam Example",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "sam-example"}}})
	s := e.send(t, l, "linkedin", "message", "sam-example")
	checkReason(t, e.authorize(t, s), "")

	e.confirm(t, e.begin(t, s), "linkedin-1")

	if len(f.claims) != 0 {
		t.Errorf("claims = %+v, want none: the fleet registers email contacts only", f.claims)
	}
}

func TestConfirmSucceedsWhenTheClaimFails(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	s := e.send(t, l, "email", "first_contact", to)
	checkReason(t, e.authorize(t, s), "")
	id := e.begin(t, s)
	f.down()

	e.confirm(t, id, "sent-1@example.com")

	if got := e.actions(t, actionlog.SendSucceeded); len(got) != 1 {
		t.Errorf("send.succeeded actions = %+v, want one: a failed claim never undoes the send", got)
	}
}

func TestSuppressReachesFleet(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")

	e.suppress(t, safety.Suppression{Kind: "email", Value: " Info@Example.com ", Reason: "stop"})
	e.suppress(t, safety.Suppression{Kind: "domain", Value: "https://www.example.org/", Reason: "stop"})
	e.suppress(t, safety.Suppression{Kind: "lead", LeadID: l.ID, Reason: "stop"})
	e.suppress(t, safety.Suppression{Kind: "handle", Value: "@sam-example", Reason: "stop"})

	want := []fleetclient.Suppression{
		{Kind: "email", Value: "info@example.com", Reason: "stop"},
		{Kind: "domain", Value: "example.org", Reason: "stop"},
	}
	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("the fleet received %+v, want %+v", f.suppressions, want)
	}
}

func TestSuppressWhileFleetDownIsSentBySync(t *testing.T) {
	f := newFakeFleet()
	e := newFleetEnv(t, f)
	f.down()

	e.suppress(t, safety.Suppression{Kind: "email", Value: to, Reason: "stop"})
	if len(f.suppressions) != 0 {
		t.Fatalf("the fleet received %+v while down", f.suppressions)
	}
	f.fail = nil
	e.syncFleet(t)

	want := []fleetclient.Suppression{{Kind: "email", Value: to, Reason: "stop"}}
	if !reflect.DeepEqual(f.suppressions, want) {
		t.Errorf("the fleet received %+v, want %+v", f.suppressions, want)
	}
}

func TestBeginReservesTheMessagesPlaceAndAuthorizeDoesNot(t *testing.T) {
	f := newFakeFleet()
	e, own, gmail := newFleetPoolEnv(t, f)
	l := e.lead(t, "Example Dental", "example.com", "US")
	reply, first := e.mailSend(t, l, own, "reply"), e.mailSend(t, l, gmail, "first_contact")

	for _, s := range []safety.Send{reply, first} {
		checkReason(t, e.authorize(t, s), "")
		e.begin(t, s)
	}

	type reserve struct {
		ServerIPv4 string
		MessageID  int64
		Reserve    bool
	}
	var got []reserve
	for _, c := range f.checks {
		got = append(got, reserve{c.ServerIPv4, c.MessageID, c.Reserve})
	}
	want := []reserve{
		{mailServerIP, 0, false}, {mailServerIP, reply.MessageID, true}, // Authorize, then Begin
		{}, {}, // a gmail mailbox names no server, so it reserves nothing
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checks' server, message and reserve = %+v\nwant %+v", got, want)
	}
}
