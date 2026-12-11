package api

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// harbour is the mockup's lead (design/web/lead.html) in one agent: email 1
// sent on Mon 30 Nov, an interested reply today, emails 2 and 3 cancelled,
// and the drafted answer waiting in the approval queue.
type harbour struct {
	lead          leads.Lead
	reply, answer int64 // message ids
	item          int64 // the approval item holding the answer
}

var day0 = time.Date(2026, 11, 30, 8, 40, 0, 0, time.UTC)

func (f *leadsFixture) seedHarbour(id string) harbour {
	f.t.Helper()
	ctx := f.t.Context()
	h := harbour{lead: f.addLead(id, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example",
		Country: "US", City: "Austin", Segment: "A",
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "info@harbourdental.example"}}})}
	svc := f.svc(id)
	if err := svc.Leads.SetScore(ctx, h.lead.ID, 82, "A clinic that takes bookings online, with a booking page that doesn't work on a phone."); err != nil {
		f.t.Fatalf("scoring: %v", err)
	}
	f.addMessage(id, message.Message{LeadID: h.lead.ID, Direction: "out", StepNo: 1, To: "info@harbourdental.example",
		Subject: "Booking from a phone", Body: "Hi, I tried to book a cleaning from my phone.", Status: message.StatusSent,
		SentAt: day0, ExternalID: "<step1@example.com>"})
	h.reply = f.addMessage(id, message.Message{LeadID: h.lead.ID, Direction: "in", From: "dana@harbourdental.example",
		Subject: "Re: Booking from a phone", Body: "Could we do a quick call on Friday morning?", Status: message.StatusReceived,
		SentAt: leadsT0.Add(-40 * time.Minute), ExternalID: "<reply1@harbourdental.example>", InReplyTo: "<step1@example.com>",
		Classification: "interested"})
	for step, at := range map[int]time.Time{2: day0.AddDate(0, 0, 14), 3: day0.AddDate(0, 0, 21)} {
		f.addMessage(id, message.Message{LeadID: h.lead.ID, Direction: "out", StepNo: step, To: "info@harbourdental.example",
			Subject: "Re: Booking from a phone", Body: fmt.Sprintf("Follow-up %d.", step), Status: message.StatusCancelled, ScheduledAt: at})
	}
	h.answer = f.addMessage(id, message.Message{LeadID: h.lead.ID, Direction: "out", To: "dana@harbourdental.example",
		Subject: "Re: Booking from a phone", Body: "Hi Dana, Friday at 9:30 works for me.", Status: message.StatusDraft,
		InReplyTo: "<reply1@harbourdental.example>"})
	item, err := svc.Approvals.Submit(ctx, approval.Item{Kind: "reply", LeadID: h.lead.ID, Urgent: true}, []int64{h.answer})
	if err != nil {
		f.t.Fatalf("queueing the answer: %v", err)
	}
	h.item = item
	f.record(id, actionlog.Entry{At: leadsT0.Add(-39 * time.Minute), Type: actionlog.ReplyClassified, LeadID: h.lead.ID,
		Detail: map[string]any{"message_id": h.reply, "class": "interested", "summary": "Asks for a call on Friday morning."}})
	err = store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		return evidence.Add(ctx, tx, evidence.Quote{LeadID: h.lead.ID, BearsOn: "need", FoundAt: day0,
			PageURL: "https://harbourdental.example/contact",
			Quote:   "Our online booking form works best on a desktop screen; from a phone, please call us."})
	})
	if err != nil {
		f.t.Fatalf("storing evidence: %v", err)
	}
	return h
}

// leadAnswer is the part of GET .../leads/{lid} the tests read.
type leadAnswer struct {
	Lead struct {
		Name, Stage string
		StageLabel  string `json:"stage_label"`
		Score       *int
	}
	Conversation []struct {
		ID              int64
		Direction, Body string
		ClassLabel      string `json:"class_label"`
	}
	Answer *struct {
		ItemID    int64 `json:"item_id"`
		MessageID int64 `json:"message_id"`
		Body      string
	}
	Strip *struct {
		Days, Today int
		Steps       []struct {
			Day  int
			Kind string
		}
	}
	Timeline []struct{ Title, Mark string }
	Quotes   []struct {
		BearsLabel string `json:"bears_label"`
		Quote      string
		SafeURL    bool `json:"safe_url"`
	}
	Contacts []struct{ Label, Value string }
}

func TestLeadShowsConversationAndStrip(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)

	var got leadAnswer
	rec := f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", h.lead.ID)), &got)
	if rec.Code != 200 {
		t.Fatalf("GET lead = %d %s", rec.Code, rec.Body)
	}

	if len(got.Conversation) != 2 || got.Conversation[0].Direction != "out" || got.Conversation[1].ID != h.reply ||
		got.Conversation[1].ClassLabel != "Interested" {
		t.Errorf("conversation = %+v, want email 1 then the interested reply", got.Conversation)
	}
	if got.Answer == nil || got.Answer.ItemID != h.item || got.Answer.MessageID != h.answer {
		t.Errorf("answer = %+v, want the drafted answer in item %d", got.Answer, h.item)
	}
	type mark struct {
		Day  int
		Kind string
	}
	var steps []mark
	if got.Strip != nil {
		for _, s := range got.Strip.Steps {
			steps = append(steps, mark(s))
		}
	}
	want := []mark{{0, "sent"}, {10, "reply"}, {14, "cancelled"}, {21, "cancelled"}}
	if got.Strip == nil || fmt.Sprint(steps) != fmt.Sprint(want) || got.Strip.Days != 21 || got.Strip.Today != 10 {
		t.Errorf("strip = %+v, want %v over 21 days, today day 10", got.Strip, want)
	}
	if got.Lead.Score == nil || *got.Lead.Score != 82 || len(got.Quotes) != 1 || got.Quotes[0].BearsLabel != "Visible need" ||
		!got.Quotes[0].SafeURL {
		t.Errorf("why it qualified = score %v, quotes %+v; want 82 and the visible need", got.Lead.Score, got.Quotes)
	}
	if len(got.Contacts) != 1 || got.Contacts[0].Value != "info@harbourdental.example" {
		t.Errorf("contacts = %+v, want the email", got.Contacts)
	}
	titles := map[string]string{}
	for _, e := range got.Timeline {
		titles[e.Title] = e.Mark
	}
	for title, mark := range map[string]string{"Step 1 sent": "sent", "Reply received": "reply", "Reply classified": "reply",
		"Step 2 cancelled": "cancelled", "Queued for your approval": "sent"} {
		if titles[title] != mark {
			t.Errorf("timeline lacks %q marked %s: %v", title, mark, titles)
		}
	}
}

func TestMissingLeadIs404(t *testing.T) {
	f := newLeadsFixture(t)
	for _, path := range []string{"/leads/999", "/leads/not-a-number"} {
		var body errorBody
		rec := f.get(leadsURL(f.a, path), nil)
		apitest.JSON(t, rec, &body)
		if rec.Code != 404 || body.Error.Code != "no_such_lead" {
			t.Errorf("GET %s = %d %q, want 404 no_such_lead", path, rec.Code, body.Error.Code)
		}
	}
}

func TestLeadStaysInItsAgent(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)
	f.addLead(f.b, leads.NewLead{Name: "Lakeside Bakery"}) // B's lead 1 is its own
	apitest.CrossAgent(t, f.h, fmt.Sprintf("/api/agents/{id}/leads/%d", h.lead.ID), f.a, f.b, "Harbour Dental Studio")
}

func TestLeadShowsLinkedInSignals(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Taylor Example"})
	f.addMessage(f.a, message.Message{LeadID: l.ID, Channel: "linkedin", Direction: "in", Body: "Happy to chat.",
		Status: message.StatusReceived, SentAt: leadsT0, ExternalID: "li-msg-1", Classification: "interested"})
	for _, sg := range []signals.Signal{
		{Kind: "connection_accepted", ExternalID: "li-conn-1", URL: "javascript:alert(1)"},
		{Kind: "message", ExternalID: "li-msg-1", Text: " Happy to chat. ", URL: "https://www.linkedin.com/in/taylor-example"},
	} {
		sg.LeadID, sg.Channel, sg.At = l.ID, "linkedin", leadsT0
		if _, _, err := f.svc(f.a).Signals.Record(t.Context(), sg); err != nil {
			t.Fatalf("recording a signal: %v", err)
		}
	}

	var got struct {
		Signals []struct {
			Label, Note, Allows, Quote, URL string
			ReplyLabel                      string `json:"reply_label"`
		}
		SignalNetwork string                   `json:"signal_network"`
		SignalRules   []struct{ Label string } `json:"signal_rules"`
	}
	f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", l.ID)), &got)

	if len(got.Signals) != 2 || got.SignalNetwork != "LinkedIn" || len(got.SignalRules) != 4 {
		t.Fatalf("signals = %+v, want 2 on LinkedIn with the 4 rules", got)
	}
	accepted, msg := got.Signals[0], got.Signals[1]
	if accepted.Note != "Accepted your connection request on LinkedIn" || accepted.Allows != "Allows a LinkedIn message" ||
		accepted.URL != "" {
		t.Errorf("connection signal = %+v, want its note and rule, and no javascript: link", accepted)
	}
	if msg.ReplyLabel != "Interested" || msg.Quote != "Happy to chat." || msg.URL != "https://www.linkedin.com/in/taylor-example" {
		t.Errorf("message signal = %+v, want the reply's class, the trimmed quote and the profile link", msg)
	}
}
