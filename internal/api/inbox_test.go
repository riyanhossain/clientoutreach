package api

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

type inboxAnswer struct {
	Total, Waiting int
	Classes        []struct {
		Class, Label string
		Count        int
	}
	Replies []struct {
		LeadID           int64 `json:"lead_id"`
		Lead, Class      string
		Summary          string
		ItemID           int64 `json:"item_id"`
		Pinned, Answered bool
	}
}

func TestInboxPinsRepliesWaitingForAnAnswer(t *testing.T) {
	f := newLeadsFixture(t)
	h := f.seedHarbour(f.a)
	other := f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})
	f.addMessage(f.a, message.Message{LeadID: other.ID, Direction: "in", Body: "Not for us, thanks.",
		Status: message.StatusReceived, SentAt: leadsT0.Add(-time.Minute), Classification: "not_interested"})

	var got inboxAnswer
	f.get(leadsURL(f.a, "/inbox"), &got)

	if got.Total != 2 || got.Waiting != 1 || len(got.Replies) != 2 {
		t.Fatalf("inbox = %+v, want 2 replies, 1 waiting", got)
	}
	first := got.Replies[0]
	if first.LeadID != h.lead.ID || !first.Pinned || first.ItemID != h.item || first.Summary != "Asks for a call on Friday morning." {
		t.Errorf("first reply = %+v, want Harbour's, pinned, with its drafted answer and summary", first)
	}
	if len(got.Classes) != 2 || got.Classes[0].Label != "Interested" || got.Classes[1].Label != "Not interested" {
		t.Errorf("classes = %+v, want Interested then Not interested", got.Classes)
	}

	var filtered inboxAnswer
	f.get(leadsURL(f.a, "/inbox?class=not_interested"), &filtered)
	if len(filtered.Replies) != 1 || filtered.Replies[0].Lead != "Lakeside Bakery" || filtered.Total != 2 {
		t.Errorf("class filter = %+v, want only Lakeside Bakery's reply, total still 2", filtered)
	}
}

func TestInboxStaysInItsAgent(t *testing.T) {
	f := newLeadsFixture(t)
	f.seedHarbour(f.a)
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/inbox", f.a, f.b, "Harbour Dental Studio")
}
