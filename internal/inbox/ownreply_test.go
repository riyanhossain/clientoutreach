package inbox_test

import (
	"errors"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

func TestWriteReplyQueuesTheOwnersAnswerForApproval(t *testing.T) {
	e := newEnv(t)
	s, reply := e.received(t, "acme", "What would it cost?")

	item, err := e.inbox.WriteReply(t.Context(), s.lead, "Re: Quick idea", "About 2,000 dollars. Owner")
	if err != nil {
		t.Fatalf("WriteReply: %v", err)
	}

	drafts, _ := e.replyDrafts(t, s.lead)
	if len(drafts) != 1 {
		t.Fatalf("%d reply drafts, want 1", len(drafts))
	}
	d := drafts[0]
	if d.Status != message.StatusDraft || d.Direction != message.DirectionOut || d.To != s.address ||
		d.From != "outreach@example.com" || d.MailboxID != 1 || d.InReplyTo != reply.ExternalID ||
		d.Subject != "Re: Quick idea" || d.Body != "About 2,000 dollars. Owner" || d.PromptID != "" {
		t.Errorf("draft = %+v, want the owner's words as a draft answering %s", d, reply.ExternalID)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM approval_items WHERE id = ? AND status = 'pending' AND kind = 'reply'`,
		item); n != 1 {
		t.Errorf("item %d is not a pending reply", item)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'draft.created'
		AND json_extract(detail_json, '$.written_by') = 'owner'`); n != 1 {
		t.Errorf("%d draft.created actions marked as the owner's, want 1", n)
	}
	if sent := e.srv.Sent(); len(sent) != 0 {
		t.Errorf("%d emails sent before approval, want none", len(sent))
	}
	if reqs := e.model.Requests(); len(reqs) != 0 {
		t.Errorf("%d model calls, want none", len(reqs))
	}
}

func TestWriteReplyReplacesTheDraftWaiting(t *testing.T) {
	e := newEnv(t, classReply("question"), draftReply("It depends on the pages."))
	s, reply := e.received(t, "acme", "What would it cost?")
	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	before, _ := e.replyDrafts(t, s.lead)

	if _, err := e.inbox.WriteReply(t.Context(), s.lead, "Pricing", "About 2,000 dollars."); err != nil {
		t.Fatalf("WriteReply: %v", err)
	}

	after, _ := e.replyDrafts(t, s.lead)
	if len(after) != 1 {
		t.Fatalf("%d reply drafts, want the one that was waiting", len(after))
	}
	d := after[0]
	if d.ID != before[0].ID || d.Subject != "Pricing" || d.Body != "About 2,000 dollars." ||
		d.OriginalBody != before[0].Body || d.Status != message.StatusDraft {
		t.Errorf("draft = %+v, want draft %d rewritten, keeping %q as the original", d, before[0].ID, before[0].Body)
	}
	if sent := e.srv.Sent(); len(sent) != 0 {
		t.Errorf("%d emails sent before approval, want none", len(sent))
	}
}

func TestWriteReplyNeedsAMessageToAnswer(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")

	if _, err := e.inbox.WriteReply(t.Context(), s.lead, "Hello", "Hi."); !errors.Is(err, inbox.ErrNothingToAnswer) {
		t.Fatalf("WriteReply = %v, want ErrNothingToAnswer", err)
	}
	if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 0 {
		t.Errorf("%d reply drafts, want none", len(drafts))
	}
}
