package inbox_test

import (
	"testing"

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
