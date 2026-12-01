package improve

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ErrStale is returned by Apply when the suggestion's campaign changed since
// the suggestion was made, or a strategy approval is about to change it; the
// suggestion is then marked stale (R7-6).
var ErrStale = errors.New("the campaign changed since the suggestion was made")

// Apply makes open suggestion id's one change the way the owner would by
// hand, then marks it applied with suggestion.applied (architecture-fleet
// §17.6). Only the owner's Apply button calls it (R7-1). It returns
// ErrNotOpen for a decided suggestion, and ErrStale, having marked the
// suggestion stale, when its campaign is out of date.
func (s *Service) Apply(ctx context.Context, id int64) error {
	s.applying.Lock()
	defer s.applying.Unlock()
	sg, err := s.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("applying: %w", err)
	}
	if sg.Status != "open" {
		return ErrNotOpen
	}
	through, err := s.change(ctx, sg)
	if errors.Is(err, ErrStale) {
		if err := s.decide(ctx, sg, "stale", actionlog.SuggestionStale, ""); err != nil {
			return err
		}
		return ErrStale
	}
	if err != nil {
		return fmt.Errorf("applying suggestion %d: %w", id, err)
	}
	// A stop before this mark leaves the change made and the suggestion open;
	// the next Apply then finds the campaign changed and marks it stale.
	return s.decide(ctx, sg, "applied", actionlog.SuggestionApplied, through)
}

// change makes sg's one change and returns what it went through: "strategy"
// for a campaign that is exactly what the approved strategy section makes,
// "campaign" for any other. No transaction is held across it, because the
// instance database has one connection and Save and the strategy hold their
// own.
func (s *Service) change(ctx context.Context, sg Suggestion) (string, error) {
	c, steps, variants, err := s.campaigns.Get(ctx, sg.CampaignID)
	if err != nil {
		return "", err
	}
	newSteps, newVariants, err := withChange(sg, steps, variants)
	if err != nil {
		return "", err
	}
	if c.StrategyID != 0 {
		v, ok, err := s.strategy.Approved(ctx)
		if err != nil {
			return "", err
		}
		if !ok || v.ID != c.StrategyID {
			return "", ErrStale // an approval waits for strategy.apply, or the section is gone
		}
		made, err := s.sectionMakes(ctx, v, c, steps, variants)
		if err != nil {
			return "", err
		}
		if made {
			return "strategy", s.changeSection(ctx, sg, v, variants)
		}
	}
	if _, err := s.campaigns.Save(ctx, c, newSteps, newVariants); err != nil {
		return "", err
	}
	return "campaign", nil
}

// withChange returns the campaign's steps and variants with sg's one change
// made, or ErrStale when what sg's kind changes differs from sg.Before: the
// active angles for the angle kinds, the step's brief for rewrite_step.
func withChange(sg Suggestion, steps []campaign.Step, variants []campaign.Variant) ([]campaign.Step, []campaign.Variant, error) {
	steps, variants = slices.Clone(steps), slices.Clone(variants)
	switch sg.Kind {
	case KindRetireVariant, KindTryVariant:
		var active []campaign.Variant
		for _, v := range variants {
			if v.Active {
				active = append(active, v)
			}
		}
		if !slices.EqualFunc(active, sg.Before.Variants, func(a, b campaign.Variant) bool {
			return a.Name == b.Name && a.Brief == b.Brief
		}) {
			return nil, nil, ErrStale
		}
	case KindRewriteStep:
		i := slices.IndexFunc(steps, func(st campaign.Step) bool { return st.StepNo == sg.StepNo })
		j := slices.IndexFunc(sg.Before.Steps, func(st campaign.Step) bool { return st.StepNo == sg.StepNo })
		if i < 0 || j < 0 || steps[i].Brief != sg.Before.Steps[j].Brief {
			return nil, nil, ErrStale
		}
		steps[i].Brief = sg.NewBrief
		return steps, variants, nil
	default:
		return nil, nil, fmt.Errorf("unknown kind %q", sg.Kind)
	}

	if sg.Kind == KindRetireVariant {
		for i := range variants {
			if variants[i].ID == sg.VariantID {
				variants[i].Active = false
			}
		}
		return steps, variants, nil
	}
	// A strategy angle is its variant's name and brief, so the new brief must
	// be free as a name too.
	for _, v := range variants {
		if sameName(v.Name, sg.NewName) || sameName(v.Name, sg.NewBrief) {
			return nil, nil, ErrStale
		}
	}
	return steps, append(variants, campaign.Variant{Name: sg.NewName, Brief: sg.NewBrief, Active: true}), nil
}

func sameName(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// decide marks open suggestion sg with status and records typ, in one
// transaction. It returns ErrNotOpen when sg was decided meanwhile, so two
// clicks never both apply.
func (s *Service) decide(ctx context.Context, sg Suggestion, status, typ, through string) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE suggestions SET status = ?, decided_at = ? WHERE id = ? AND status = 'open'`,
			status, store.Ms(s.clock.Now()), sg.ID)
		if err != nil {
			return fmt.Errorf("marking suggestion %d %s: %w", sg.ID, status, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("marking suggestion %d %s: %w", sg.ID, status, err)
		}
		if n == 0 {
			return ErrNotOpen
		}
		detail := map[string]any{"suggestion_id": sg.ID, "kind": sg.Kind}
		if through != "" {
			detail["through"] = through
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: typ, CampaignID: sg.CampaignID, VariantID: sg.VariantID,
			Detail: detail})
		return err
	})
}
