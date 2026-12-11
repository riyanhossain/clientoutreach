package inbox

import (
	"context"
	"errors"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

// ErrNothingToAnswer is returned by WriteReply for a lead that has sent no
// email to answer.
var ErrNothingToAnswer = errors.New("the lead has sent no email to answer")

// WriteReply queues the owner's own answer to lead leadID for approval and
// returns its approval item's id. When a drafted answer is waiting it takes
// that draft's place, keeping the drafted body as an edit does; otherwise it
// answers the lead's latest email as a new draft. Either way nothing goes
// out until the owner approves it and the guard allows it.
func (s *Service) WriteReply(ctx context.Context, leadID int64, subject, body string) (int64, error) {
	lead, err := s.leads.Get(ctx, leadID)
	if err != nil {
		return 0, err
	}
	item, draftID, err := s.waitingDraft(ctx, leadID)
	if err != nil {
		return 0, err
	}
	if item != 0 {
		return item, s.approvals.EditMessage(ctx, draftID, subject, body)
	}
	in, ok, err := s.latestEmail(ctx, leadID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrNothingToAnswer
	}
	return s.submitDraft(ctx, in, lead, message.Message{LeadID: lead.ID, MailboxID: in.MailboxID,
		Channel: in.Channel, Direction: message.DirectionOut, To: in.From, From: in.To, Subject: subject,
		Body: body, Status: message.StatusDraft, InReplyTo: in.ExternalID}, false)
}

// waitingDraft returns the approval item and message of the lead's drafted
// answer waiting for approval, or zeros when none is.
func (s *Service) waitingDraft(ctx context.Context, leadID int64) (item, messageID int64, err error) {
	items, err := s.approvals.Pending(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, it := range items {
		if it.LeadID != leadID || it.Kind != "reply" {
			continue
		}
		_, ms, err := s.approvals.Get(ctx, it.ID)
		if err != nil || len(ms) == 0 {
			return 0, 0, err
		}
		return it.ID, ms[0].ID, nil
	}
	return 0, 0, nil
}

// latestEmail is the last email the lead sent.
func (s *Service) latestEmail(ctx context.Context, leadID int64) (message.Message, bool, error) {
	msgs, err := s.messages.ListByLead(ctx, leadID)
	if err != nil {
		return message.Message{}, false, err
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if m := msgs[i]; m.Status == message.StatusReceived && m.Channel == "email" {
			return m, true, nil
		}
	}
	return message.Message{}, false, nil
}
