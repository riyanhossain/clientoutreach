package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

type messagePayload struct {
	MessageID int64 `json:"message_id"`
}

type leadPayload struct {
	LeadID int64 `json:"lead_id"`
}

// HandlePoll runs inbox.poll: it is Refresh on a schedule.
func (s *Service) HandlePoll(ctx context.Context, _ json.RawMessage) error {
	return s.Refresh(ctx)
}

// HandleClassify runs inbox.classify: it classifies a received reply, acts
// on the class, then stores the class and records reply.classified. The
// class is stored last, so a job that fails part way is retried in full,
// and a reply already classified is left alone.
func (s *Service) HandleClassify(ctx context.Context, payload json.RawMessage) error {
	var p messagePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding inbox.classify payload: %w", err))
	}
	m, err := s.messages.Get(ctx, p.MessageID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if m.Direction != message.DirectionIn || m.Classification != "" {
		return nil
	}
	v, err := s.classify(ctx, m)
	if err != nil {
		return err
	}
	if err := s.act(ctx, m, v); err != nil {
		return err
	}
	m.Classification = v.class
	if err := s.messages.Update(ctx, m); err != nil {
		return err
	}
	_, err = s.log.Record(ctx, actionlog.Entry{Type: actionlog.ReplyClassified, Channel: m.Channel, LeadID: m.LeadID,
		PromptID: v.promptID, PromptVersion: v.promptVersion, Model: v.model, Result: actionlog.ResultSuccess,
		Reason: v.class, Detail: map[string]any{"message_id": m.ID, "class": v.class, "summary": v.summary}})
	return err
}

// HandleFollowUp runs inbox.followup: it reminds the owner of a lead who
// asked to hear back later. It sends nothing.
func (s *Service) HandleFollowUp(ctx context.Context, payload json.RawMessage) error {
	var p leadPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding inbox.followup payload: %w", err))
	}
	lead, err := s.leads.Get(ctx, p.LeadID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	return s.notify.Alert(ctx, notify.KindNeedsReview, "Time to follow up with "+lead.Name,
		"They asked to hear back later. Nothing is sent automatically.", lead.ID)
}
