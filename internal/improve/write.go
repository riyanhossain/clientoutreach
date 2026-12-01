package improve

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	rewriteWindowDays = 28
	tryWindowDays     = 90
	maxReasons        = 5
	maxOwnerEdits     = 3
)

type writeCandidate struct {
	kind      string
	campaign  campaign.Campaign
	steps     []campaign.Step
	variants  []campaign.Variant
	from      time.Time
	stepNo    int
	stepEdit  results.StepEdit
	stepEdits []results.StepEdit
	arm       results.Arm
}

// writtenSuggestions finds eligible rewrite_step and try_variant candidates
// and asks the drafting model for at most MaxModelCalls suggestions, all
// before the weekly review's write transaction (architecture-fleet §17.6).
func (s *Service) writtenSuggestions(ctx context.Context, campaigns []CampaignWeek,
	exps []experiment.Experiment, now time.Time) ([]pendingSuggestion, []string, error) {
	if s.model == nil || len(campaigns) == 0 {
		return nil, nil, nil
	}
	candidates, err := s.writeCandidates(ctx, campaigns, exps, now)
	if err != nil || len(candidates) == 0 {
		return nil, nil, err
	}
	if len(candidates) > MaxModelCalls {
		candidates = candidates[:MaxModelCalls]
	}
	brief, err := s.settings.BotBrief(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("reading bot brief: %w", err)
	}
	profile, err := s.settings.Profile(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("reading owner profile: %w", err)
	}
	return s.askCandidates(ctx, candidates, brief, profile, now)
}

func (s *Service) writeCandidates(ctx context.Context, campaigns []CampaignWeek,
	exps []experiment.Experiment, now time.Time) ([]writeCandidate, error) {
	var rewrites, tries []writeCandidate
	for _, cw := range campaigns {
		c, steps, variants, err := s.campaigns.Get(ctx, cw.CampaignID)
		if err != nil {
			return nil, fmt.Errorf("reading campaign %d for suggestions: %w", cw.CampaignID, err)
		}
		if rw, ok, err := s.rewriteCandidate(ctx, c, steps, variants, now); err != nil {
			return nil, err
		} else if ok {
			rewrites = append(rewrites, rw)
		}
		if tv, ok, err := s.tryCandidate(ctx, c, steps, variants, exps, now); err != nil {
			return nil, err
		} else if ok {
			tries = append(tries, tv)
		}
	}
	slices.SortFunc(rewrites, func(a, b writeCandidate) int {
		return cmp.Or(
			cmp.Compare(b.stepEdit.Edited*a.stepEdit.Decided, a.stepEdit.Edited*b.stepEdit.Decided),
			cmp.Compare(b.stepEdit.Edited, a.stepEdit.Edited),
			cmp.Compare(a.campaign.ID, b.campaign.ID),
			cmp.Compare(a.stepNo, b.stepNo),
		)
	})
	slices.SortFunc(tries, func(a, b writeCandidate) int {
		return cmp.Or(
			cmp.Compare(b.arm.Counted, a.arm.Counted),
			cmp.Compare(a.campaign.ID, b.campaign.ID),
		)
	})
	return append(rewrites, tries...), nil
}

func (s *Service) rewriteCandidate(ctx context.Context, c campaign.Campaign, steps []campaign.Step,
	variants []campaign.Variant, now time.Time) (writeCandidate, bool, error) {
	from := now.AddDate(0, 0, -rewriteWindowDays)
	stepEdits, err := s.results.StepEdits(ctx, c.ID, from, now)
	if err != nil {
		return writeCandidate{}, false, fmt.Errorf("reading step edits for campaign %d: %w", c.ID, err)
	}
	best, ok := mostEditedStep(steps, stepEdits)
	if !ok {
		return writeCandidate{}, false, nil
	}
	repeat, err := s.isRepeat(ctx, KindRewriteStep, c.ID, best.StepNo, now)
	if err != nil || repeat {
		return writeCandidate{}, false, err
	}
	return writeCandidate{
		kind: KindRewriteStep, campaign: c, steps: steps, variants: variants,
		from: from, stepNo: best.StepNo, stepEdit: best, stepEdits: stepEdits,
	}, true, nil
}

func mostEditedStep(steps []campaign.Step, edits []results.StepEdit) (results.StepEdit, bool) {
	var best results.StepEdit
	found := false
	for _, e := range edits {
		if e.Decided < MinDecided || 3*e.Edited < e.Decided {
			continue
		}
		if !slices.ContainsFunc(steps, func(st campaign.Step) bool { return st.StepNo == e.StepNo }) {
			continue
		}
		if !found || e.Edited*best.Decided > best.Edited*e.Decided ||
			(e.Edited*best.Decided == best.Edited*e.Decided && e.Edited > best.Edited) {
			best, found = e, true
		}
	}
	return best, found
}

func (s *Service) tryCandidate(ctx context.Context, c campaign.Campaign, steps []campaign.Step,
	variants []campaign.Variant, exps []experiment.Experiment, now time.Time) (writeCandidate, bool, error) {
	var active []campaign.Variant
	for _, v := range variants {
		if v.Active {
			active = append(active, v)
		}
	}
	if len(active) != 1 || hasRecentExperiment(exps, c.ID, now) {
		return writeCandidate{}, false, nil
	}
	from := now.AddDate(0, 0, -tryWindowDays)
	arms, err := s.results.Arms(ctx, c.ID, []int64{active[0].ID}, from, now)
	if err != nil {
		return writeCandidate{}, false, fmt.Errorf("reading angle arm for campaign %d: %w", c.ID, err)
	}
	if len(arms) != 1 || arms[0].Counted < results.MinCounted {
		return writeCandidate{}, false, nil
	}
	repeat, err := s.isRepeat(ctx, KindTryVariant, c.ID, 0, now)
	if err != nil || repeat {
		return writeCandidate{}, false, err
	}
	return writeCandidate{
		kind: KindTryVariant, campaign: c, steps: steps, variants: variants,
		from: from, arm: arms[0],
	}, true, nil
}

func hasRecentExperiment(exps []experiment.Experiment, campaignID int64, now time.Time) bool {
	quietFrom := now.AddDate(0, 0, -QuietDays)
	for _, e := range exps {
		if e.CampaignID != campaignID {
			continue
		}
		if e.EndedAt.IsZero() || e.EndedAt.After(quietFrom) {
			return true
		}
	}
	return false
}

// isRepeat checks whether kind on campaignID/stepNo already has an open
// suggestion or one dismissed less than QuietDays ago, so we don't spend a
// model call on a target save would refuse.
func (s *Service) isRepeat(ctx context.Context, kind string, campaignID int64, stepNo int, now time.Time) (bool, error) {
	quietFrom := store.Ms(now.AddDate(0, 0, -QuietDays))
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suggestions
		WHERE kind = ? AND campaign_id = ? AND COALESCE(variant_id, 0) = 0 AND COALESCE(step_no, 0) = ?
		AND (status = 'open' OR (status = 'dismissed' AND decided_at > ?))`,
		kind, campaignID, stepNo, quietFrom).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("checking for repeat suggestion: %w", err)
	}
	return n > 0, nil
}

func (s *Service) askCandidates(ctx context.Context, candidates []writeCandidate, brief string,
	profile settings.OwnerProfile, now time.Time) ([]pendingSuggestion, []string, error) {
	var pending []pendingSuggestion
	var notes []string
	for _, cand := range candidates {
		reasons, err := s.results.Reasons(ctx, cand.campaign.ID, cand.from, now, maxReasons)
		if err != nil {
			return nil, nil, fmt.Errorf("reading rejection reasons for campaign %d: %w", cand.campaign.ID, err)
		}
		var edits []results.Edit
		if cand.kind == KindRewriteStep {
			edits, err = s.results.Edits(ctx, cand.campaign.ID, cand.stepNo, cand.from, now, maxOwnerEdits)
			if err != nil {
				return nil, nil, fmt.Errorf("reading owner edits for campaign %d step %d: %w", cand.campaign.ID, cand.stepNo, err)
			}
		}
		req, err := buildSuggestRequest(cand, brief, profile, reasons, edits)
		if err != nil {
			return nil, nil, err
		}
		resp, err := s.model.Complete(ctx, req)
		if err != nil {
			note, stop := modelErrorNote(cand, err)
			notes = append(notes, note)
			if stop {
				break
			}
			continue
		}
		reply, why := parseAndCheckReply(cand, resp.Text)
		if why != "" {
			notes = append(notes, fmt.Sprintf("%s: no suggestion was made because %s.", cand.label(), why))
			continue
		}
		pending = append(pending, cand.toPending(reply, reasons, now))
	}
	return pending, notes, nil
}

func modelErrorNote(cand writeCandidate, err error) (string, bool) {
	switch {
	case errors.Is(err, llm.ErrBudgetExceeded):
		return "Skipped model-written suggestions: today's model budget was reached.", true
	case errors.Is(err, settings.ErrNoModel):
		return "Skipped model-written suggestions: no model is set for drafting.", true
	case errors.Is(err, llm.ErrBadJSON), errors.Is(err, llm.ErrEmptyReply):
		return fmt.Sprintf("%s: no suggestion was made because the model reply could not be parsed.", cand.label()), false
	default:
		return fmt.Sprintf("%s: no suggestion was made because the model did not answer.", cand.label()), false
	}
}

func (c writeCandidate) label() string {
	if c.kind == KindRewriteStep {
		return fmt.Sprintf("%s (step %d)", c.campaign.Name, c.stepNo)
	}
	return c.campaign.Name
}

func (c writeCandidate) toPending(r suggestReply, reasons []results.Reason, now time.Time) pendingSuggestion {
	sg := Suggestion{
		Kind:       c.kind,
		CampaignID: c.campaign.ID,
		StepNo:     c.stepNo,
		NewName:    r.Name,
		NewBrief:   r.Brief,
		Evidence: Evidence{
			From:    c.from,
			To:      now,
			Reasons: reasons,
		},
	}
	if c.kind == KindRewriteStep {
		sg.Evidence.Steps = c.stepEdits
	} else {
		sg.Evidence.Arms = []results.Arm{c.arm}
	}
	return pendingSuggestion{sg: sg, steps: c.steps, variants: c.variants}
}
