package inbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestStopContactDoesWhatAStopReplyDoes(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")

	if err := e.inbox.StopContact(t.Context(), s.lead); err != nil {
		t.Fatalf("StopContact: %v", err)
	}

	for kind, value := range map[string]string{"email": s.address, "lead": itoa(s.lead), "domain": "acme.example.com"} {
		if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = ? AND value = ? AND reason = 'stop'`,
			kind, value); n != 1 {
			t.Errorf("%s suppression of %s stored %d times, want 1", kind, value, n)
		}
	}
	if got := e.stage(t, s.lead); got != leads.StageDoNotContact {
		t.Errorf("lead stage = %s, want do_not_contact", got)
	}
	if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "owner_stopped" {
		t.Errorf("enrolment = %s (%s), want stopped (owner_stopped)", status, reason)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE id = ? AND status = 'cancelled'`, s.step2); n != 1 {
		t.Errorf("planned step 2 is not cancelled")
	}
	d, err := e.guard.Authorize(t.Context(), safety.Send{Channel: "email", Action: "reply", LeadID: s.lead,
		MailboxID: 1, To: s.address})
	if err != nil || d.Allowed || d.Reason != "suppressed" {
		t.Errorf("a later send = %+v, %v; want refused as suppressed", d, err)
	}
}

func TestStopContactOfAMissingLeadChangesNothing(t *testing.T) {
	e := newEnv(t)

	if err := e.inbox.StopContact(t.Context(), 99); err == nil {
		t.Fatal("StopContact of a missing lead succeeded")
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions`); n != 0 {
		t.Errorf("%d suppressions, want none", n)
	}
}

// stopHonoured checks that the message with externalID stopped lead s as a
// stop request does, with no model call: the read cancelled the planned
// step 2, and inbox.classify put the address, the lead and its domain on the
// do-not-contact list and counted the stop against mailbox 1.
func (e *env) stopHonoured(t *testing.T, s seeded, externalID string) {
	t.Helper()
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE id = ? AND status = 'cancelled'`, s.step2); n != 1 {
		t.Errorf("planned step 2 is not cancelled by the read")
	}
	if err := e.classify(t, e.stored(t, externalID).ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	if got := e.stored(t, externalID).Classification; got != "stop" {
		t.Errorf("class = %q, want stop", got)
	}
	for kind, value := range map[string]string{"email": s.address, "lead": itoa(s.lead), "domain": "acme.example.com"} {
		if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = ? AND value = ?`, kind, value); n != 1 {
			t.Errorf("%s suppression of %s stored %d times, want 1", kind, value, n)
		}
	}
	if got := e.stage(t, s.lead); got != leads.StageDoNotContact {
		t.Errorf("lead stage = %s, want do_not_contact", got)
	}
	if n := e.stops(t); n != 1 {
		t.Errorf("%d stop requests recorded against mailbox 1, want 1", n)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times, want 0", n)
	}
}

// headerUnsubscribe delivers what a mail program sends from the
// List-Unsubscribe header: a new message from address with that subject, no
// thread headers and an empty body, plus any extra header lines.
func (e *env) headerUnsubscribe(address, id, subject, extra string) {
	e.deliver("From: "+address+"\nTo: outreach@example.com\nMessage-ID: <"+id+">\nSubject: "+subject+extra, "")
}

func TestHeaderUnsubscribeWithAnEmptyBodyIsAStop(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.headerUnsubscribe(s.address, "unsub@acme.example.com", "unsubscribe", "")

	e.refresh(t)

	e.stopHonoured(t, s, "unsub@acme.example.com")
}

func TestHeaderUnsubscribeMarkedAutomaticIsStillAStop(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.headerUnsubscribe(s.address, "unsub@acme.example.com", " Unsubscribe ", "\nAuto-Submitted: auto-generated")

	e.refresh(t)

	e.stopHonoured(t, s, "unsub@acme.example.com")
}

func TestAutoReplyWithAStopPhraseIsAStop(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.deliver("From: "+s.address+"\nTo: outreach@example.com\nMessage-ID: <ooo@acme.example.com>\n"+
		"In-Reply-To: <"+firstID("acme")+">\nAuto-Submitted: auto-replied\nSubject: Out of office",
		"I am away until next week. Please remove me from your list.")

	e.refresh(t)

	e.stopHonoured(t, s, "ooo@acme.example.com")
}

func TestUnmatchedUnsubscribeSuppressesItsSenderAndAlertsOnce(t *testing.T) {
	e := newEnv(t)
	e.headerUnsubscribe("stranger@unrelated.example.org", "unsub@unrelated.example.org", "unsubscribe", "")

	e.refresh(t)
	e.clock.Advance(5 * time.Minute)
	e.refresh(t) // reads it again inside the overlap

	if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = 'email' AND value = ? AND reason = 'stop'
		AND lead_id IS NULL`, "stranger@unrelated.example.org"); n != 1 {
		t.Errorf("the sender's address is suppressed %d times with no lead, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM alerts WHERE kind = 'needs_review' AND lead_id IS NULL`); n != 1 {
		t.Errorf("%d needs_review alerts, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM alerts WHERE title LIKE '%@%'`); n != 0 {
		t.Errorf("%d alert titles hold an address, want none", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE direction = 'in'`); n != 0 {
		t.Errorf("%d inbound messages stored, want 0", n)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times, want 0", n)
	}
}

func TestUnmatchedUnsubscribeWithNoSenderAddressIsLeftAlone(t *testing.T) {
	e := newEnv(t)
	e.deliver("To: outreach@example.com\nMessage-ID: <unsub@nowhere.example.org>\nSubject: unsubscribe", "")

	e.refresh(t) // fails if the read stops at the message

	if n := e.count(t, `SELECT COUNT(*) FROM suppressions`) + e.count(t, `SELECT COUNT(*) FROM alerts`); n != 0 {
		t.Errorf("%d suppressions and alerts, want none", n)
	}
}

func TestUnmatchedDeliveryReportAlertsOnce(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.deliver("From: MAILER-DAEMON@mail.example.net\nTo: outreach@example.com\nMessage-ID: <orphan@mail.example.net>\n"+
		"In-Reply-To: <unknown@outreach.example.com>\nSubject: Delivery Status Notification (Failure)",
		"Delivery to someone@elsewhere.example.org failed: address not found.")

	e.refresh(t)
	e.clock.Advance(5 * time.Minute)
	e.refresh(t) // reads it again inside the overlap

	var title, body string
	err := e.db.QueryRowContext(t.Context(), `SELECT title, body FROM alerts WHERE kind = 'needs_review'
		AND lead_id IS NULL`).Scan(&title, &body)
	if err != nil {
		t.Fatalf("reading the one needs_review alert: %v", err)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM alerts`); n != 1 {
		t.Errorf("%d alerts, want 1", n)
	}
	if strings.Contains(title, "@") {
		t.Errorf("alert title %q holds an address", title)
	}
	if !strings.Contains(body, "outreach@example.com") {
		t.Errorf("alert body %q does not name mailbox outreach@example.com", body)
	}
	for _, a := range []string{"someone@elsewhere.example.org", "MAILER-DAEMON"} {
		if strings.Contains(body, a) {
			t.Errorf("alert body %q holds %s from the report", body, a)
		}
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions`); n != 0 {
		t.Errorf("%d suppressions, want none", n)
	}
	if status, _ := e.enrollment(t, s.enrollment); status != "active" {
		t.Errorf("enrolment = %s, want active", status)
	}
}

func TestSubjectThatOnlyContainsUnsubscribeIsLeftToTheBody(t *testing.T) {
	e := newEnv(t, classReply("not_interested"))
	s := e.contacted(t, "acme")
	e.deliver("From: "+s.address+"\nTo: outreach@example.com\nMessage-ID: <q@acme.example.com>\n"+
		"In-Reply-To: <"+firstID("acme")+">\nSubject: Re: how do I unsubscribe my old list?",
		"Our old newsletter still goes out every week.")

	e.refresh(t)
	if err := e.classify(t, e.stored(t, "q@acme.example.com").ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	if got := e.stored(t, "q@acme.example.com").Classification; got != "not_interested" {
		t.Errorf("class = %q, want the model's not_interested", got)
	}
	if n := len(e.model.Requests()); n != 1 {
		t.Errorf("model called %d times, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions`); n != 0 {
		t.Errorf("%d suppressions, want none", n)
	}
}
