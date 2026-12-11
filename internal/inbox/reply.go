package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// What a reply draft must do, per class.
const (
	purposeInterested = "The lead is interested. Thank them briefly and propose a short call, giving the owner profile's BookingURL exactly as written so they can pick a time."
	purposeQuestion   = "Answer the lead's latest question using only the owner profile and the conversation."
	purposeNotNow     = "The lead is not ready now. Write a short, polite acknowledgement that the owner will check back later. No pitch."
)

const maxAlertTextChars = 500

// turn is one message of the conversation shown to the model.
type turn struct {
	From    string `json:"from"` // "owner" or "lead"
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// replyInput is the reply-draft user message.
type replyInput struct {
	Task         string                         `json:"task"`
	Owner        settings.OwnerProfile          `json:"owner_profile"`
	Lead         struct{ Name, Website string } `json:"lead"`
	Conversation []turn                         `json:"conversation"`
	Problems     []string                       `json:"problems_with_your_previous_reply,omitempty"`
}

// draftReply asks the model for an answer to reply m and submits it for
// approval. A draft that needs facts the owner has not given, or still
// breaks the body rules after one retry, is escalated to the owner instead
// and nothing is submitted. A model failure is returned so the job retries.
func (s *Service) draftReply(ctx context.Context, m message.Message, lead leads.Lead, purpose string, urgent bool) error {
	p, err := s.settings.Profile(ctx)
	if err != nil {
		return err
	}
	in := replyInput{Task: purpose, Owner: p}
	in.Lead.Name, in.Lead.Website = lead.Name, lead.Website
	if in.Conversation, err = s.conversation(ctx, lead.ID); err != nil {
		return err
	}
	resp, out, problems, err := s.askDraft(ctx, in, p, lead)
	if err == nil && len(out.MissingFacts) == 0 && len(problems) > 0 {
		in.Problems = problems
		resp, out, problems, err = s.askDraft(ctx, in, p, lead)
	}
	switch {
	case err != nil:
		return err
	case len(out.MissingFacts) > 0:
		return s.escalate(ctx, m, lead, "missing facts: "+strings.Join(out.MissingFacts, "; "))
	case len(problems) > 0:
		return s.escalate(ctx, m, lead, "the draft broke the rules twice: "+strings.Join(problems, "; "))
	}
	_, err = s.submitDraft(ctx, m, lead, message.Message{LeadID: lead.ID, MailboxID: m.MailboxID, Channel: m.Channel,
		Direction: message.DirectionOut, To: m.From, From: m.To, Subject: replySubject(m.Subject),
		Body: out.Body + signature(p), Status: message.StatusDraft, InReplyTo: m.ExternalID,
		PromptID: replyPromptID, PromptVersion: replyPromptVersion, Model: resp.Model}, urgent)
	return err
}

// askDraft makes one reply-draft call and lists what is wrong with the
// answer. A reply that cannot be decoded counts as a problem, not an error,
// so it gets the same single retry.
func (s *Service) askDraft(ctx context.Context, in replyInput, p settings.OwnerProfile, lead leads.Lead) (llm.Response, draftOutput, []string, error) {
	user, err := json.Marshal(in)
	if err != nil {
		return llm.Response{}, draftOutput{}, nil, fmt.Errorf("encoding the reply prompt: %w", err)
	}
	resp, err := s.model.Complete(ctx, llm.Request{Task: "reply", PromptID: replyPromptID,
		PromptVersion: replyPromptVersion, System: replySystem, User: string(user), JSON: true,
		MaxTokens: maxReplyTokens, LeadID: lead.ID})
	if err != nil {
		return llm.Response{}, draftOutput{}, nil, fmt.Errorf("drafting a reply to lead %d: %w", lead.ID, err)
	}
	out, err := parseDraft(resp.Text)
	if err != nil {
		return resp, out, []string{err.Error()}, nil
	}
	if len(out.MissingFacts) > 0 {
		return resp, out, nil, nil
	}
	return resp, out, message.Validate(out.Body, p, lead.Website), nil
}

// conversation is what the lead and the bot have said so far: sent and
// received text, with quoted originals left out.
func (s *Service) conversation(ctx context.Context, leadID int64) ([]turn, error) {
	msgs, err := s.messages.ListByLead(ctx, leadID)
	if err != nil {
		return nil, err
	}
	var turns []turn
	for _, msg := range msgs {
		from := "owner"
		switch {
		case msg.Body == "":
			continue
		case msg.Status == message.StatusReceived:
			from = "lead"
		case msg.Status != message.StatusSent:
			continue
		}
		turns = append(turns, turn{From: from, Subject: msg.Subject, Text: ownText(msg.Body)})
	}
	return turns, nil
}

// submitDraft stores the draft and queues it for the owner's approval in
// one transaction, so a draft never exists outside the queue, and returns
// the approval item's id.
func (s *Service) submitDraft(ctx context.Context, m message.Message, lead leads.Lead, d message.Message,
	urgent bool) (int64, error) {
	var item int64
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		id, err := s.messages.InsertTx(ctx, tx, d)
		if err != nil {
			return err
		}
		detail := map[string]any{"message_id": id, "in_reply_to": m.ID}
		if d.PromptID == "" { // only the owner's own answer has no prompt
			detail["written_by"] = "owner"
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.DraftCreated, Channel: d.Channel,
			LeadID: lead.ID, PromptID: d.PromptID, PromptVersion: d.PromptVersion, Model: d.Model,
			Result: actionlog.ResultSuccess, Detail: detail})
		if err != nil {
			return err
		}
		item, err = s.approvals.SubmitTx(ctx, tx, approval.Item{Kind: "reply", LeadID: lead.ID, Urgent: urgent},
			[]int64{id})
		return err
	})
	return item, err
}

// escalate records why no draft was submitted and asks the owner to answer
// reply m themselves.
func (s *Service) escalate(ctx context.Context, m message.Message, lead leads.Lead, reason string) error {
	_, err := s.log.Record(ctx, actionlog.Entry{Type: actionlog.DraftEscalated, Channel: m.Channel, LeadID: lead.ID,
		PromptID: replyPromptID, PromptVersion: replyPromptVersion, Result: actionlog.ResultSkipped, Reason: reason,
		Detail: map[string]any{"message_id": m.ID}})
	if err != nil {
		return err
	}
	body := "They wrote: " + cut(ownText(m.Body), maxAlertTextChars) + "\n\nNo draft was made: " + reason
	return s.notify.Alert(ctx, notify.KindNeedsReview, "Reply to "+lead.Name+" needs you", body, lead.ID)
}

// signature ends a reply with the owner's name and business name. A reply
// inside a conversation does not repeat the address or the opt-out line.
func signature(p settings.OwnerProfile) string {
	var lines []string
	for _, l := range []string{p.Name, p.BusinessName} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(lines, "\n")
}

func replySubject(subject string) string {
	if strings.HasPrefix(strings.ToLower(subject), "re:") {
		return subject
	}
	return "Re: " + subject
}
