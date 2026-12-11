package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

const harbourEmail = "info@harbourdental.example"

// canSend gives agent id a ready mailbox and turns its email channel on, so
// the guard's answer turns on the do-not-contact lists alone.
func (f *leadsFixture) canSend(id string) int64 {
	f.t.Helper()
	svc := f.svc(id)
	mb, err := svc.Pool.Add(f.t.Context(), pool.Mailbox{Way: "other", Address: "outreach@example.com",
		Login: "outreach@example.com", IMAPAddr: "127.0.0.1:1", SMTPAddr: "127.0.0.1:1"})
	if err != nil {
		f.t.Fatalf("adding a mailbox: %v", err)
	}
	if err := svc.Guard.ResumeChannel(f.t.Context(), "email"); err != nil {
		f.t.Fatalf("turning email on: %v", err)
	}
	return mb
}

// enrolled puts the lead in an active campaign with email 2 planned, and
// returns the planned message's id.
func (f *leadsFixture) enrolled(id string, leadID int64) int64 {
	f.t.Helper()
	ctx, svc := f.t.Context(), f.svc(id)
	c, err := svc.Campaigns.Save(ctx, campaign.Campaign{Name: "Dentists", Segment: "A", Source: "manual",
		Channel: "email", Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active"}, nil, nil)
	if err != nil {
		f.t.Fatalf("saving a campaign: %v", err)
	}
	en, err := svc.Campaigns.Enroll(ctx, leadID, c.ID)
	if err != nil {
		f.t.Fatalf("enrolling: %v", err)
	}
	f.exec(id, `UPDATE enrollments SET status = 'active' WHERE id = ?`, en.ID)
	return f.addMessage(id, message.Message{LeadID: leadID, EnrollmentID: en.ID, Direction: "out", StepNo: 2,
		To: harbourEmail, Subject: "Re: Booking from a phone", Body: "Follow-up.", Status: message.StatusScheduled,
		ScheduledAt: leadsT0.Add(48 * time.Hour)})
}

func (f *leadsFixture) authorize(id string, leadID, mailbox int64) safety.Decision {
	f.t.Helper()
	d, err := f.svc(id).Guard.Authorize(f.t.Context(), safety.Send{Channel: "email", Action: "reply",
		LeadID: leadID, MailboxID: mailbox, To: harbourEmail})
	if err != nil {
		f.t.Fatalf("Authorize: %v", err)
	}
	return d
}

func (f *leadsFixture) count(id, query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.svc(id).DB.QueryRowContext(f.t.Context(), query, args...).Scan(&n); err != nil {
		f.t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func TestStopContactSuppressesAndCancelsAsAStopReply(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)
	planned := f.enrolled(f.a, h.lead.ID)
	mbA, mbB := f.canSend(f.a), f.canSend(f.b)
	other := f.addLead(f.b, leads.NewLead{Name: "Harbour Dental", Country: "US",
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: harbourEmail}}})

	rec := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/stop", h.lead.ID)), "application/json", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s, want 200", rec.Code, rec.Body)
	}
	for kind, value := range map[string]string{"email": harbourEmail, "lead": fmt.Sprint(h.lead.ID),
		"domain": "harbourdental.example"} {
		if n := f.count(f.a, `SELECT COUNT(*) FROM suppressions WHERE kind = ? AND value = ?`, kind, value); n != 1 {
			t.Errorf("A's list holds the %s %s %d times, want 1", kind, value, n)
		}
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM messages WHERE id = ? AND status = 'cancelled'`, planned); n != 1 {
		t.Error("the planned email is not cancelled")
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM enrollments WHERE lead_id = ? AND status = 'stopped'`, h.lead.ID); n != 1 {
		t.Error("the enrolment is not stopped")
	}
	var got leadAnswer
	f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", h.lead.ID)), &got)
	if got.Lead.Stage != "do_not_contact" {
		t.Errorf("the lead page shows stage %q, want do_not_contact", got.Lead.Stage)
	}
	if d := f.authorize(f.a, h.lead.ID, mbA); d.Allowed || d.Reason != "suppressed" {
		t.Errorf("A's later send = %+v, want refused as suppressed", d)
	}
	if d := f.authorize(f.b, other.ID, mbB); d.Allowed || d.Reason != "fleet_suppressed" {
		t.Errorf("B's send to the same address = %+v, want refused by the shared list", d)
	}
}

func TestOwnersOwnAnswerWaitsForApproval(t *testing.T) {
	answer := `{"subject":"Re: Booking from a phone","body":"Hi Dana, Friday at 10 suits me better."}`
	t.Run("with a drafted answer", func(t *testing.T) {
		f := newLeadsFixture(t)
		h := f.seedHarbour(f.a)

		rec := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/reply", h.lead.ID)), "application/json", answer)

		var out struct {
			ItemID int64 `json:"item_id"`
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("reply = %d %s, want 200", rec.Code, rec.Body)
		}
		apitest.JSON(t, rec, &out)
		if out.ItemID != h.item {
			t.Errorf("item = %d, want the drafted answer's %d", out.ItemID, h.item)
		}
		m, _ := f.svc(f.a).Messages.Get(t.Context(), h.answer)
		if m.Body != "Hi Dana, Friday at 10 suits me better." || m.OriginalBody != "Hi Dana, Friday at 9:30 works for me." ||
			m.Status != message.StatusDraft {
			t.Errorf("answer = %+v, want the owner's words as a draft, the drafted ones kept", m)
		}
		f.notSent(h.lead.ID, h.item)
	})
	t.Run("without one", func(t *testing.T) {
		f := newLeadsFixture(t)
		h := f.seedHarbour(f.a)
		if err := f.svc(f.a).Approvals.Reject(t.Context(), h.item, "too short"); err != nil {
			t.Fatalf("rejecting the drafted answer: %v", err)
		}

		rec := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/reply", h.lead.ID)), "application/json", answer)

		var out struct {
			ItemID int64 `json:"item_id"`
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("reply = %d %s, want 200", rec.Code, rec.Body)
		}
		apitest.JSON(t, rec, &out)
		it, ms, err := f.svc(f.a).Approvals.Get(t.Context(), out.ItemID)
		if err != nil || it.Kind != "reply" || it.LeadID != h.lead.ID || len(ms) != 1 {
			t.Fatalf("item %d = %+v with %d messages, %v; want a reply to the lead", out.ItemID, it, len(ms), err)
		}
		if m := ms[0]; m.Body != "Hi Dana, Friday at 10 suits me better." || m.To != "dana@harbourdental.example" ||
			m.InReplyTo != "<reply1@harbourdental.example>" {
			t.Errorf("draft = %+v, want the owner's words answering Dana's email", m)
		}
		f.notSent(h.lead.ID, out.ItemID)
	})
}

// notSent checks that item waits for approval and nothing went to the lead
// but the first email.
func (f *leadsFixture) notSent(leadID, item int64) {
	f.t.Helper()
	if n := f.count(f.a, `SELECT COUNT(*) FROM approval_items WHERE id = ? AND status = 'pending'`, item); n != 1 {
		f.t.Errorf("item %d is not waiting for approval", item)
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM messages WHERE lead_id = ? AND direction = 'out' AND status = 'sent'`,
		leadID); n != 1 {
		f.t.Errorf("%d emails sent to the lead, want only the first", n)
	}
}

func TestOwnersOwnAnswerNeedsWordsAndAnEmailToAnswer(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)
	quiet := f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})

	blank := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/reply", h.lead.ID)), "application/json",
		`{"subject":" ","body":"  "}`)
	none := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/reply", quiet.ID)), "application/json",
		`{"subject":"Hello","body":"Hi."}`)

	var e errorBody
	if blank.Code != http.StatusUnprocessableEntity {
		t.Errorf("blank answer = %d, want 422", blank.Code)
	} else if apitest.JSON(t, blank, &e); e.Error.Fields["subject"] == "" || e.Error.Fields["body"] == "" {
		t.Errorf("blank answer fields = %v, want subject and body", e.Error.Fields)
	}
	if none.Code != http.StatusUnprocessableEntity {
		t.Errorf("answer to a lead who never wrote = %d, want 422", none.Code)
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM approval_items WHERE lead_id = ?`, quiet.ID); n != 0 {
		t.Errorf("%d items for the lead who never wrote, want none", n)
	}
}

func TestLeadActionsStayInTheirAgent(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)

	stop := f.post(leadsURL(f.b, fmt.Sprintf("/leads/%d/stop", h.lead.ID)), "application/json", "")
	reply := f.post(leadsURL(f.b, fmt.Sprintf("/leads/%d/reply", h.lead.ID)), "application/json",
		`{"subject":"Hi","body":"From B."}`)

	if stop.Code != http.StatusNotFound || reply.Code != http.StatusNotFound {
		t.Errorf("B's stop and reply on A's lead id = %d and %d, want 404 (B has no such lead)", stop.Code, reply.Code)
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM suppressions`); n != 0 {
		t.Errorf("A has %d suppressions after B's stop, want none", n)
	}
	if got, _ := f.svc(f.a).Leads.Get(t.Context(), h.lead.ID); got.Stage == leads.StageDoNotContact {
		t.Error("A's lead was stopped through B")
	}
	m, _ := f.svc(f.a).Messages.Get(t.Context(), h.answer)
	if m.Body != "Hi Dana, Friday at 9:30 works for me." {
		t.Errorf("A's drafted answer = %q after B's reply", m.Body)
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM approval_items`); n != 1 {
		t.Errorf("A has %d approval items, want its 1", n)
	}
}
