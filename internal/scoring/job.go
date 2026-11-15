package scoring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

type leadPayload struct {
	LeadID int64 `json:"lead_id"`
}

// HandleScore runs lead.score. A lead no longer at found is left alone. One
// that fails a rule is disqualified without a model call; otherwise the model
// scores it once and it becomes qualified or disqualified. Any model failure,
// including a spent budget or an unset model, is returned so the job retries
// and the lead stays at found.
func (s *Scorer) HandleScore(ctx context.Context, payload json.RawMessage) error {
	var p leadPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding lead.score payload: %w", err))
	}
	lead, err := s.leads.Get(ctx, p.LeadID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if lead.Stage != leads.StageFound {
		return nil
	}

	ids, err := s.leads.Identities(ctx, lead.ID)
	if err != nil {
		return err
	}
	check, checked, err := sitecheck.Latest(ctx, s.db, lead.ID)
	if err != nil {
		return err
	}
	if cause := ruleCause(ids, check, checked); cause != "" {
		return s.leads.SetStage(ctx, lead.ID, leads.StageDisqualified, cause)
	}

	score, reason, err := s.ask(ctx, lead, check.Findings)
	if err != nil {
		return err
	}
	if err := s.leads.SetScore(ctx, lead.ID, score, reason); err != nil {
		return err
	}
	if score >= QualifiedThreshold {
		return s.leads.SetStage(ctx, lead.ID, leads.StageQualified, "score")
	}
	return s.leads.SetStage(ctx, lead.ID, leads.StageDisqualified, "low_score")
}

// ask makes the one model call for lead and returns its validated score and
// reason.
func (s *Scorer) ask(ctx context.Context, lead leads.Lead, findings []sitecheck.Finding) (int, string, error) {
	user, err := userMessage(lead, findings)
	if err != nil {
		return 0, "", err
	}
	resp, err := s.model.Complete(ctx, llm.Request{
		Task: "score", PromptID: promptID, PromptVersion: PromptVersion,
		System: systemPrompt, User: user, JSON: true, MaxTokens: maxReplyTokens, LeadID: lead.ID,
	})
	if err != nil {
		return 0, "", fmt.Errorf("scoring lead %d: %w", lead.ID, err)
	}
	score, reason, err := parseReply(resp.Text)
	if err != nil {
		return 0, "", fmt.Errorf("scoring lead %d: %w", lead.ID, err)
	}
	return score, reason, nil
}
