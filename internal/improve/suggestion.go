package improve

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Evidence is what a suggestion stands on: the window counted, the campaigns
// or angles with their counts, and for each kind what made it.
type Evidence struct {
	From, To time.Time          // the leads enrolled, or the decisions made, that were counted
	Arms     []results.Arm      // which campaigns or angles, with their counts
	Verdict  results.Verdict    // retire_variant: the experiment's verdict
	Steps    []results.StepEdit // rewrite_step
	Reasons  []results.Reason   // the owner's commonest rejection reasons
}

// Before is the campaign's active angles and its steps when the suggestion
// was made, so Apply can tell whether the campaign changed since (R7-6).
type Before struct {
	Variants []campaign.Variant
	Steps    []campaign.Step
}

// Suggestion is one row of the register.
type Suggestion struct {
	ID, ReviewID, CampaignID, VariantID int64 // VariantID: the angle to retire; ReviewID 0: none
	Kind                                string
	StepNo                              int    // rewrite_step
	NewName, NewBrief                   string // try_variant's new angle; rewrite_step's new brief
	Before                              Before
	Evidence                            Evidence
	Status                              string // "open" | "applied" | "dismissed" | "stale"
	CreatedAt, DecidedAt                time.Time
}

const suggestionColumns = `id, COALESCE(review_id, 0), kind, campaign_id, COALESCE(variant_id, 0),
	COALESCE(step_no, 0), new_name, new_brief, before_json, evidence_json, status, created_at,
	COALESCE(decided_at, 0)`

// Save stores sg as an open suggestion with the campaign's current angles and
// steps as its Before, and records suggestion.made. It refuses with
// ErrNoEvidence or ErrRepeat (R7-3).
func (s *Service) Save(ctx context.Context, sg Suggestion) (int64, error) {
	// Read before the transaction: the instance database has one connection.
	_, steps, variants, err := s.campaigns.Get(ctx, sg.CampaignID)
	if err != nil {
		return 0, fmt.Errorf("saving suggestion: %w", err)
	}
	var id int64
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		id, err = s.save(ctx, tx, sg, steps, variants)
		return err
	})
	return id, err
}

// save is Save inside the caller's tx, given the campaign's steps and every
// variant it has, so the weekly run can write a review and its suggestions
// together.
func (s *Service) save(ctx context.Context, tx *sql.Tx, sg Suggestion, steps []campaign.Step,
	variants []campaign.Variant) (int64, error) {
	sg, err := withEvidence(sg, steps, variants)
	if err != nil {
		return 0, err
	}
	if err := s.refuseRepeat(ctx, tx, sg); err != nil {
		return 0, err
	}
	before, err := json.Marshal(sg.Before)
	if err != nil {
		return 0, fmt.Errorf("saving suggestion: encoding before: %w", err)
	}
	evidence, err := json.Marshal(sg.Evidence)
	if err != nil {
		return 0, fmt.Errorf("saving suggestion: encoding evidence: %w", err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO suggestions (review_id, kind, campaign_id, variant_id, step_no,
		new_name, new_brief, before_json, evidence_json, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)`,
		nullable(sg.ReviewID), sg.Kind, sg.CampaignID, nullable(sg.VariantID), nullable(int64(sg.StepNo)),
		sg.NewName, sg.NewBrief, string(before), string(evidence), store.Ms(s.clock.Now()))
	if err != nil {
		return 0, fmt.Errorf("saving suggestion: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("saving suggestion: %w", err)
	}
	if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SuggestionMade,
		CampaignID: sg.CampaignID, VariantID: sg.VariantID,
		Detail: map[string]any{"suggestion_id": id, "kind": sg.Kind}}); err != nil {
		return 0, err
	}
	return id, nil
}

// refuseRepeat returns ErrRepeat when sg's kind and target has an open
// suggestion or one dismissed less than QuietDays ago.
func (s *Service) refuseRepeat(ctx context.Context, tx *sql.Tx, sg Suggestion) error {
	quietFrom := store.Ms(s.clock.Now().AddDate(0, 0, -QuietDays))
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM suggestions
		WHERE kind = ? AND campaign_id = ? AND COALESCE(variant_id, 0) = ? AND COALESCE(step_no, 0) = ?
		AND (status = 'open' OR (status = 'dismissed' AND decided_at > ?))`,
		sg.Kind, sg.CampaignID, sg.VariantID, sg.StepNo, quietFrom).Scan(&n)
	if err != nil {
		return fmt.Errorf("checking for a repeat suggestion: %w", err)
	}
	if n > 0 {
		return ErrRepeat
	}
	return nil
}

// Get returns suggestion id, or an error when there is none.
func (s *Service) Get(ctx context.Context, id int64) (Suggestion, error) {
	sg, err := scanSuggestion(s.db.QueryRowContext(ctx, `SELECT `+suggestionColumns+` FROM suggestions
		WHERE id = ?`, id).Scan)
	if err != nil {
		return Suggestion{}, fmt.Errorf("getting suggestion %d: %w", id, err)
	}
	return sg, nil
}

// List returns the suggestions with status, or every one when status is "",
// newest first.
func (s *Service) List(ctx context.Context, status string) ([]Suggestion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+suggestionColumns+` FROM suggestions
		WHERE ? = '' OR status = ? ORDER BY created_at DESC, id DESC`, status, status)
	if err != nil {
		return nil, fmt.Errorf("listing suggestions: %w", err)
	}
	defer rows.Close()
	out := []Suggestion{}
	for rows.Next() {
		sg, err := scanSuggestion(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing suggestions: %w", err)
		}
		out = append(out, sg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing suggestions: %w", err)
	}
	return out, nil
}

// CountOpen returns how many suggestions wait for the owner.
func (s *Service) CountOpen(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suggestions WHERE status = 'open'`).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting open suggestions: %w", err)
	}
	return n, nil
}

// Dismiss marks open suggestion id dismissed and records
// suggestion.dismissed; the same kind and target is then quiet for
// QuietDays. It returns ErrNotOpen for a decided suggestion.
func (s *Service) Dismiss(ctx context.Context, id int64) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var campaignID, variantID int64
		var kind, status string
		err := tx.QueryRowContext(ctx, `SELECT campaign_id, COALESCE(variant_id, 0), kind, status
			FROM suggestions WHERE id = ?`, id).Scan(&campaignID, &variantID, &kind, &status)
		if err != nil {
			return fmt.Errorf("dismissing suggestion %d: %w", id, err)
		}
		if status != "open" {
			return ErrNotOpen
		}
		if _, err := tx.ExecContext(ctx, `UPDATE suggestions SET status = 'dismissed', decided_at = ? WHERE id = ?`,
			store.Ms(s.clock.Now()), id); err != nil {
			return fmt.Errorf("dismissing suggestion %d: %w", id, err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SuggestionDismissed,
			CampaignID: campaignID, VariantID: variantID,
			Detail: map[string]any{"suggestion_id": id, "kind": kind}})
		return err
	})
}

func scanSuggestion(scan func(dest ...any) error) (Suggestion, error) {
	var sg Suggestion
	var before, evidence string
	var createdMs, decidedMs int64
	if err := scan(&sg.ID, &sg.ReviewID, &sg.Kind, &sg.CampaignID, &sg.VariantID, &sg.StepNo, &sg.NewName,
		&sg.NewBrief, &before, &evidence, &sg.Status, &createdMs, &decidedMs); err != nil {
		return Suggestion{}, err
	}
	if err := json.Unmarshal([]byte(before), &sg.Before); err != nil {
		return Suggestion{}, fmt.Errorf("decoding before: %w", err)
	}
	if err := json.Unmarshal([]byte(evidence), &sg.Evidence); err != nil {
		return Suggestion{}, fmt.Errorf("decoding evidence: %w", err)
	}
	sg.CreatedAt, sg.DecidedAt = store.FromMs(createdMs), store.FromMs(decidedMs)
	return sg, nil
}

// nullable stores a zero id as NULL.
func nullable(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
