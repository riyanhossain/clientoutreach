package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSocialItemShowsTheSignalBesideTheDraft(t *testing.T) {
	f := newApprovalsFixture(t)
	campaignID := f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES ('Austin clinic owners on LinkedIn', 'B', 'posts',
		'{"phrases":["patients calling to book"]}', 'linkedin', '["US"]', 10, 0, 'active', ?)`, store.Ms(approvalsT0))
	lead := f.addLead(leads.NewLead{Kind: "person", Name: "Maya Lin", City: "Austin", Country: "US"})
	sigID, _, err := f.svc.Signals.Record(t.Context(), signals.Signal{LeadID: lead.ID, CampaignID: campaignID,
		Channel: "linkedin", Kind: "intent_post", URL: "https://www.linkedin.com/feed/update/urn:li:activity:1",
		Text: "Our patients calling to book keep getting voicemail.", ExternalID: "urn:li:activity:1", At: approvalsT0})
	if err != nil {
		t.Fatalf("recording the signal: %v", err)
	}
	msgID := f.addMessage(message.Message{LeadID: lead.ID, Channel: "linkedin", Direction: message.DirectionOut,
		Action: "comment", To: "https://www.linkedin.com/feed/update/urn:li:activity:1",
		Body: "Online booking beside the number helps.", Status: message.StatusDraft})
	if _, err := f.svc.Log.Record(t.Context(), actionlog.Entry{Type: actionlog.DraftCreated, Channel: "linkedin",
		LeadID: lead.ID, Result: actionlog.ResultSuccess,
		Detail: map[string]any{"message_id": msgID, "signal_id": sigID, "action": "comment"}}); err != nil {
		t.Fatalf("recording the draft: %v", err)
	}
	itemID, err := f.svc.Approvals.Submit(t.Context(), approval.Item{Kind: "social", LeadID: lead.ID}, []int64{msgID})
	if err != nil {
		t.Fatalf("submitting: %v", err)
	}

	var q approvalQueue
	f.ok(f.do(http.MethodGet, agentA, "/approvals?kind=social", nil), &q)
	if len(q.Groups) != 1 || q.Groups[0].Items[0].Line != "LinkedIn comment on post: matching post" {
		t.Errorf("social queue = %+v", q.Groups)
	}

	var it approvalItem
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/approvals/%d", itemID), nil), &it)
	if it.Kind != "social" || it.Social == nil || it.Social.ActionBadge != "LinkedIn · Comment on post" {
		t.Fatalf("social item = %q %+v", it.Kind, it.Social)
	}
	sg := it.Social.Signal
	if sg == nil || sg.Label != "Matching post" || sg.When != "Today, 11:42" ||
		sg.Context != `Matched campaign phrase "patients calling to book" in Austin clinic owners on LinkedIn` ||
		sg.ShortURL != "www.linkedin.com/feed/update/urn:li:activity:1" {
		t.Errorf("signal = %+v", sg)
	}
	if m := it.Messages[0]; m.Heading != "Drafted comment" || m.Body != "Online booking beside the number helps." ||
		m.Rule != "6 words (39 characters) · plain text, no links" {
		t.Errorf("draft = %+v", m)
	}
}
