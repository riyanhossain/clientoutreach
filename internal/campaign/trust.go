package campaign

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// saveSequence replaces campaign id's steps and variants. When a campaign
// that existed gets different ones, its drafts are no longer the ones the
// owner came to trust, so it returns to review all (architecture-fleet §13.3).
func (s *Service) saveSequence(ctx context.Context, tx *sql.Tx, id int64, existed bool, steps []Step, variants []Variant) error {
	if !existed {
		return saveStepsAndVariants(ctx, tx, id, steps, variants)
	}
	oldSteps, oldVariants, err := sequenceOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := saveStepsAndVariants(ctx, tx, id, steps, variants); err != nil {
		return err
	}
	newSteps, newVariants, err := sequenceOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if slices.EqualFunc(oldSteps, newSteps, sameStep) && slices.Equal(oldVariants, newVariants) {
		return nil
	}
	return s.returnToReviewAll(ctx, tx, id)
}

// sameStep ignores the ids, which are new each time the steps are saved.
func sameStep(a, b Step) bool {
	return a.StepNo == b.StepNo && a.OffsetDays == b.OffsetDays && a.Brief == b.Brief
}

// returnToReviewAll makes approval.SetTrust's change in Save's transaction:
// campaign comes before approval in architecture §3, so it cannot call it.
func (s *Service) returnToReviewAll(ctx context.Context, tx *sql.Tx, id int64) error {
	var from string
	if err := tx.QueryRowContext(ctx, `SELECT trust FROM campaigns WHERE id = ?`, id).Scan(&from); err != nil {
		return fmt.Errorf("reading trust: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET trust = 'review_all', trust_since_at = ? WHERE id = ?`,
		store.Ms(s.clock.Now()), id); err != nil {
		return fmt.Errorf("returning to review all: %w", err)
	}
	_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.CampaignTrustChanged, CampaignID: id,
		Detail: map[string]any{"from": from, "to": "review_all", "cause": "steps_changed"}})
	return err
}
