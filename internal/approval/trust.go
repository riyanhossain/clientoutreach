package approval

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// A campaign's trust (PRD-v2 §10, architecture-fleet §13.3). Every campaign
// starts at review all.
const (
	levelReviewAll = "review_all"
	levelTrusted   = "trusted"

	// trustAfter is how many owner-decided sequences in a row, approved
	// without an edit, make a campaign trusted.
	trustAfter = 20
	// spotCheckEvery is how often a trusted sequence is also queued for the
	// owner to look at.
	spotCheckEvery = 10

	causeStreak          = "streak"
	causeSpotCheckEdited = "spot_check_edited"
	// causeSpotCheckRejected is also the enrolment's stop reason.
	causeSpotCheckRejected = "spot_check_rejected"
)

// Trust returns campaignID's level, "review_all" or "trusted", and its
// streak: how many of its newest owner-decided sequences since the level was
// last set were approved without an edit, at most 20. A missing campaign is
// an error wrapping sql.ErrNoRows.
func (s *Service) Trust(ctx context.Context, campaignID int64) (level string, streak int, err error) {
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		if level, err = trustLevel(ctx, tx, campaignID); err != nil {
			return err
		}
		streak, err = trustStreak(ctx, tx, campaignID)
		return err
	})
	if err != nil {
		return "", 0, fmt.Errorf("reading trust of campaign %d: %w", campaignID, err)
	}
	return level, streak, nil
}

// SetTrust sets campaignID to level, "review_all" or "trusted", for cause,
// as the owner's "Back to review all" does. Setting a level always starts
// its count again, even when the campaign already has it.
func (s *Service) SetTrust(ctx context.Context, campaignID int64, level, cause string) error {
	if level != levelReviewAll && level != levelTrusted {
		return fmt.Errorf("setting trust of campaign %d: unknown level %q", campaignID, level)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.setTrust(ctx, tx, campaignID, level, cause)
	})
	if err != nil {
		return fmt.Errorf("setting trust of campaign %d: %w", campaignID, err)
	}
	return nil
}

// ReviewAll returns every campaign to review all for cause, as a mailbox
// paused for stop requests does.
func (s *Service) ReviewAll(ctx context.Context, cause string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		ids, err := campaignIDs(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.setTrust(ctx, tx, id, levelReviewAll, cause); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("returning campaigns to review all: %w", err)
	}
	return nil
}

// setTrust writes level, trust_since_at and the campaign.trust_changed
// action together; the action's id is where the new level's counts start.
func (s *Service) setTrust(ctx context.Context, tx *sql.Tx, campaignID int64, level, cause string) error {
	from, err := trustLevel(ctx, tx, campaignID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET trust = ?, trust_since_at = ? WHERE id = ?`,
		level, store.Ms(s.clock.Now()), campaignID); err != nil {
		return fmt.Errorf("updating trust of campaign %d: %w", campaignID, err)
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.CampaignTrustChanged, CampaignID: campaignID,
		Detail: map[string]any{"from": from, "to": level, "cause": cause}})
	return err
}

// promote makes campaignID trusted once its streak reaches trustAfter. It
// runs after each of the owner's approvals of a sequence.
func (s *Service) promote(ctx context.Context, tx *sql.Tx, campaignID int64) error {
	level, err := trustLevel(ctx, tx, campaignID)
	if err != nil {
		return err
	}
	if level == levelTrusted {
		return nil
	}
	streak, err := trustStreak(ctx, tx, campaignID)
	if err != nil {
		return err
	}
	if streak < trustAfter {
		return nil
	}
	return s.setTrust(ctx, tx, campaignID, levelTrusted, causeStreak)
}

// approveTrusted approves sequence item itemID, whose facts all matched,
// when the owner turned send_without_review on and its campaign is trusted
// (invariants 18, R9-6); trust alone approves nothing. Every tenth sequence
// approved this way since the campaign became trusted is also queued as a
// spot check on the same messages, which the owner sees after they have
// gone out.
func (s *Service) approveTrusted(ctx context.Context, tx *sql.Tx, itemID int64, it Item, messageIDs []int64) error {
	on, err := s.settings.WithTx(tx).SendWithoutReview(ctx)
	if err != nil || !on {
		return err
	}
	campaignID, err := campaignOf(ctx, tx, it.EnrollmentID)
	if err != nil {
		return err
	}
	level, err := trustLevel(ctx, tx, campaignID)
	if err != nil {
		return err
	}
	if level != levelTrusted {
		return nil
	}
	if err := s.approve(ctx, tx, itemID, causeTrusted); err != nil {
		return err
	}
	since, err := lastTrustChange(ctx, tx, campaignID)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM actions
		WHERE type = ? AND campaign_id = ? AND id > ? AND json_extract(detail_json, '$.cause') = ?`,
		actionlog.ApprovalApproved, campaignID, since, causeTrusted).Scan(&n); err != nil {
		return fmt.Errorf("counting trusted sequences: %w", err)
	}
	if n%spotCheckEvery != 0 {
		return nil
	}
	_, err = s.insert(ctx, tx, Item{Kind: kindSpotCheck, EnrollmentID: it.EnrollmentID, LeadID: it.LeadID},
		messageIDs)
	return err
}

// trustStreak counts campaignID's newest owner-decided sequences since its
// last trust change that were approved without an edit, up to trustAfter. It
// reads the action log because only the log says who approved an item.
func trustStreak(ctx context.Context, tx *sql.Tx, campaignID int64) (int, error) {
	since, err := lastTrustChange(ctx, tx, campaignID)
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT type = ? AND NOT json_extract(detail_json, '$.edited') FROM actions
		WHERE campaign_id = ? AND id > ? AND type IN (?, ?) AND json_extract(detail_json, '$.kind') = ?
			AND (type = ? OR json_extract(detail_json, '$.cause') = ?)
		ORDER BY id DESC LIMIT ?`,
		actionlog.ApprovalApproved, campaignID, since, actionlog.ApprovalApproved, actionlog.ApprovalRejected,
		kindSequence, actionlog.ApprovalRejected, causeOwner, trustAfter)
	if err != nil {
		return 0, fmt.Errorf("reading decisions: %w", err)
	}
	defer rows.Close()
	streak := 0
	for rows.Next() {
		var unedited bool
		if err := rows.Scan(&unedited); err != nil {
			return 0, fmt.Errorf("scanning decision: %w", err)
		}
		if !unedited {
			break
		}
		streak++
	}
	return streak, rows.Err()
}

// lastTrustChange returns the id of campaignID's newest campaign.trust_changed
// action, or 0. Counts start after it rather than at trust_since_at, which is
// written with it: ids also order decisions made in the same millisecond.
func lastTrustChange(ctx context.Context, tx *sql.Tx, campaignID int64) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM actions WHERE type = ? AND campaign_id = ?`,
		actionlog.CampaignTrustChanged, campaignID).Scan(&id); err != nil {
		return 0, fmt.Errorf("finding the last trust change: %w", err)
	}
	return id, nil
}

func trustLevel(ctx context.Context, tx *sql.Tx, campaignID int64) (string, error) {
	var level string
	if err := tx.QueryRowContext(ctx, `SELECT trust FROM campaigns WHERE id = ?`, campaignID).Scan(&level); err != nil {
		return "", fmt.Errorf("reading campaign: %w", err)
	}
	return level, nil
}

// campaignIDs reads every campaign id before any is changed, because tx's one
// connection is busy while rows are open.
func campaignIDs(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM campaigns ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning campaign id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// campaignOf returns the campaign of enrollmentID, or 0 when there is no
// enrolment, as for a reply.
func campaignOf(ctx context.Context, tx *sql.Tx, enrollmentID int64) (int64, error) {
	if enrollmentID == 0 {
		return 0, nil
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT campaign_id FROM enrollments WHERE id = ?`,
		enrollmentID).Scan(&id); err != nil {
		return 0, fmt.Errorf("reading enrollment %d: %w", enrollmentID, err)
	}
	return id, nil
}
