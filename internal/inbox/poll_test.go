package inbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestReplyMatchedByThreadStopsSequenceBeforeClassification(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.replyFrom(s.address, "acme", "reply.acme@example.net", "Sounds good, tell me more.")

	e.refresh(t)

	if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "replied" {
		t.Errorf("enrolment = %s (%s), want stopped (replied)", status, reason)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times during Refresh, want 0", n)
	}
	reply := e.stored(t, "reply.acme@example.net")
	if reply.Direction != message.DirectionIn || reply.Status != message.StatusReceived || reply.LeadID != s.lead ||
		reply.Body != "Sounds good, tell me more." || reply.Classification != "" {
		t.Errorf("stored reply = %+v, want an unclassified received message of lead %d with its body", reply, s.lead)
	}
	if got := e.stage(t, s.lead); got != leads.StageReplied {
		t.Errorf("lead stage = %s, want replied", got)
	}
	step2, err := e.messages.Get(t.Context(), s.step2)
	if err != nil || step2.Status != message.StatusCancelled {
		t.Errorf("step 2 = %q, %v; want cancelled", step2.Status, err)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'reply.received' AND lead_id = ?`, s.lead); n != 1 {
		t.Errorf("reply.received recorded %d times, want 1", n)
	}
	if _, _, ok := e.job(t, "inbox.classify", "classify:"+itoa(reply.ID)); !ok {
		t.Error("no inbox.classify job queued for the reply")
	}
}

func TestReplyFromDifferentAddressMatchesByThreadThenDomain(t *testing.T) {
	t.Run("thread headers", func(t *testing.T) {
		e := newEnv(t)
		s := e.contacted(t, "acme")
		e.replyFrom("assistant@elsewhere.example.org", "acme", "reply@elsewhere.example.org", "Forwarding to my boss.")

		e.refresh(t)

		if got := e.stored(t, "reply@elsewhere.example.org"); got.LeadID != s.lead {
			t.Errorf("reply matched to lead %d, want %d", got.LeadID, s.lead)
		}
		if status, _ := e.enrollment(t, s.enrollment); status != "stopped" {
			t.Errorf("enrolment = %s, want stopped", status)
		}
	})
	t.Run("sender domain", func(t *testing.T) {
		e := newEnv(t)
		e.contacted(t, "other")
		s := e.contacted(t, "acme")
		e.deliver("From: sales@acme.example.com\nTo: outreach@example.com\nMessage-ID: <fresh@acme.example.com>\n"+
			"Subject: Your email", "Our manager saw your note.")

		e.refresh(t)

		if got := e.stored(t, "fresh@acme.example.com"); got.LeadID != s.lead {
			t.Errorf("reply matched to lead %d, want %d", got.LeadID, s.lead)
		}
		if status, _ := e.enrollment(t, s.enrollment); status != "stopped" {
			t.Errorf("enrolment = %s, want stopped", status)
		}
	})
	t.Run("thread wins over sender address", func(t *testing.T) {
		e := newEnv(t)
		other := e.contacted(t, "other")
		s := e.contacted(t, "acme")
		e.replyFrom(other.address, "acme", "cross@other.example.com", "Replying from my other company.")

		e.refresh(t)

		if got := e.stored(t, "cross@other.example.com"); got.LeadID != s.lead {
			t.Errorf("reply matched to lead %d, want %d (the thread's)", got.LeadID, s.lead)
		}
	})
}

func TestOwnerHandReplyStopsSequenceWithoutStoringBody(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.srv.DeliverToSent("Date: " + t0.Format(time.RFC1123Z) + "\nFrom: owner@example.com\nTo: " + s.address +
		"\nMessage-ID: <owner.hand@example.com>\nIn-Reply-To: <" + firstID("acme") + ">\nSubject: Re: Quick idea\n\n" +
		"Private text the owner typed on their phone.")

	e.refresh(t)

	if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "owner_handled" {
		t.Errorf("enrolment = %s (%s), want stopped (owner_handled)", status, reason)
	}
	got := e.stored(t, "owner.hand@example.com")
	if got.Direction != message.DirectionOut || got.Classification != "owner" || got.Body != "" || got.LeadID != s.lead {
		t.Errorf("owner message = %+v, want an outbound message classified owner with no body", got)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times, want 0", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'inbox.classify'`); n != 0 {
		t.Errorf("%d inbox.classify jobs queued, want 0", n)
	}
}

func TestUnmatchedMailIsIgnored(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.deliver("From: stranger@unrelated.example.org\nTo: outreach@example.com\nMessage-ID: <stranger@example.org>\n"+
		"In-Reply-To: <someone.else@example.org>\nSubject: Hello", "Unrelated mail.")
	e.deliver("From: info@gmail.com\nTo: outreach@example.com\nMessage-ID: <friend@example.org>\n"+
		"Subject: Hi", "A free-mail sender that no lead uses.")

	e.refresh(t)

	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE direction = 'in'`); n != 0 {
		t.Errorf("%d inbound messages stored, want 0", n)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times, want 0", n)
	}
	if status, _ := e.enrollment(t, s.enrollment); status != "active" {
		t.Errorf("enrolment = %s, want active", status)
	}
	if got := e.unmatchedAlerts(t); len(got) != 1 || !strings.HasPrefix(got[0].body, "2 messages arrived") {
		t.Errorf("alerts = %+v, want one counting the 2 messages", got)
	}
}

func TestBounceSuppressesAddressAndStops(t *testing.T) {
	for _, tc := range []struct {
		name         string
		otherAddress bool
		wantStage    leads.Stage
	}{
		{"only address", false, leads.StageDisqualified},
		{"another address left", true, leads.StageContacted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			s := e.contacted(t, "acme")
			if tc.otherAddress {
				err := e.leads.AddIdentity(t.Context(), leads.Identity{LeadID: s.lead, Channel: "email", Kind: "email",
					Value: "owner@acme.example.com"})
				if err != nil {
					t.Fatalf("adding identity: %v", err)
				}
			}
			e.deliver("From: MAILER-DAEMON@mail.example.net\nTo: outreach@example.com\nMessage-ID: <bounce@mail.example.net>\n"+
				"In-Reply-To: <"+firstID("acme")+">\nSubject: Delivery Status Notification (Failure)",
				"Address not found.")

			e.refresh(t)

			if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "bounced" {
				t.Errorf("enrolment = %s (%s), want stopped (bounced)", status, reason)
			}
			if got := e.stored(t, "bounce@mail.example.net"); got.Classification != "bounce" {
				t.Errorf("bounce classification = %q, want bounce", got.Classification)
			}
			if got := e.suppressed(t, s.lead, s.address); got != safety.MatchExact {
				t.Errorf("bounced address suppression = %s, want exact", got)
			}
			if got := e.stage(t, s.lead); got != tc.wantStage {
				t.Errorf("lead stage = %s, want %s", got, tc.wantStage)
			}
			if n := len(e.model.Requests()); n != 0 {
				t.Errorf("model called %d times, want 0", n)
			}
		})
	}
}

func TestPlainOutOfOfficeOnlyDelaysTheSequence(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.deliver("From: "+s.address+"\nTo: outreach@example.com\nMessage-ID: <ooo@acme.example.com>\n"+
		"In-Reply-To: <"+firstID("acme")+">\nAuto-Submitted: auto-replied\nSubject: Out of office",
		"I am away until next week.")

	e.refresh(t)

	if status, _ := e.enrollment(t, s.enrollment); status != "active" {
		t.Errorf("enrolment = %s, want active", status)
	}
	step2, err := e.messages.Get(t.Context(), s.step2)
	if err != nil {
		t.Fatalf("reading step 2: %v", err)
	}
	if want := t0.Add(48*time.Hour + 7*24*time.Hour); step2.Status != message.StatusScheduled || !step2.ScheduledAt.Equal(want) {
		t.Errorf("step 2 = %s at %v, want scheduled at %v", step2.Status, step2.ScheduledAt, want)
	}
	if got := e.stored(t, "ooo@acme.example.com"); got.Classification != "out_of_office" {
		t.Errorf("auto-reply classification = %q, want out_of_office", got.Classification)
	}
	if got := e.stage(t, s.lead); got != leads.StageContacted {
		t.Errorf("lead stage = %s, want contacted", got)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'inbox.classify'`); n != 0 {
		t.Errorf("%d inbox.classify jobs queued, want 0", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions`); n != 0 {
		t.Errorf("%d suppressions, want none", n)
	}
}

func TestSameMessageFetchedTwiceIsProcessedOnce(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.replyFrom(s.address, "acme", "reply.acme@example.net", "Yes please.")

	e.refresh(t)
	e.clock.Advance(5 * time.Minute)
	if err := e.inbox.HandlePoll(t.Context(), nil); err != nil { // inbox.poll does what Refresh does
		t.Fatalf("inbox.poll: %v", err)
	}

	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE external_id = 'reply.acme@example.net'`); n != 1 {
		t.Errorf("reply stored %d times, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'reply.received'`); n != 1 {
		t.Errorf("reply.received recorded %d times, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'inbox.classify'`); n != 1 {
		t.Errorf("%d inbox.classify jobs, want 1", n)
	}
}

func TestRefreshReadsSevenDaysBackFirstThenFromTheCursorLessOneDay(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.clock.Advance(-8 * 24 * time.Hour)
	e.replyFrom(s.address, "acme", "old@acme.example.com", "Too old to read.")
	e.clock.Advance(2 * 24 * time.Hour)
	e.replyFrom(s.address, "acme", "recent@acme.example.com", "Inside the first window.")
	e.clock.Advance(6 * 24 * time.Hour) // back at t0

	e.refresh(t)

	if _, ok, _ := e.messages.FindByExternalID(t.Context(), "old@acme.example.com"); ok {
		t.Error("a message from eight days ago was read on the first run")
	}
	e.stored(t, "recent@acme.example.com")
	cursor := e.mailbox(t, 1).InboxCursorAt
	if want := t0.Add(-6 * 24 * time.Hour); !cursor.Equal(want) {
		t.Errorf("inbox_cursor_at = %v, want %v (the newest message read)", cursor, want)
	}
}

func TestRefreshDoesNothingWhileTheChannelIsDisabled(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	if _, err := e.db.ExecContext(t.Context(), `UPDATE channel_state SET status = 'disabled' WHERE channel = 'email'`); err != nil {
		t.Fatalf("disabling channel: %v", err)
	}
	e.replyFrom(s.address, "acme", "reply.acme@example.net", "Yes please.")

	e.refresh(t)

	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE direction = 'in'`); n != 0 {
		t.Errorf("%d inbound messages stored, want 0", n)
	}
}

func TestLaterReplyLeavesALeadFurtherAlongAtItsStage(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	if err := e.leads.SetStage(t.Context(), s.lead, leads.StagePositive, "interested"); err != nil {
		t.Fatalf("setting stage: %v", err)
	}
	e.replyFrom(s.address, "acme", "again@acme.example.com", "One more thing.")

	e.refresh(t)

	if got := e.stage(t, s.lead); got != leads.StagePositive {
		t.Errorf("lead stage = %s, want positive", got)
	}
	e.stored(t, "again@acme.example.com")
}
