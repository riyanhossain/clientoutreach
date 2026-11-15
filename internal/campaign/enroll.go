package campaign

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// rowQuerier is a *sql.DB or a *sql.Tx.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// draftKey is the dedupe key of an enrolment's draft.sequence job.
func draftKey(enrollmentID int64) string { return "draft:" + strconv.FormatInt(enrollmentID, 10) }

// Enroll puts leadID in campaignID with one of the campaign's active variants
// chosen at random, and in the same transaction records enrollment.created
// and enqueues draft.sequence. A lead is enrolled in at most one campaign,
// ever, so a lead with any enrolment is refused.
func (s *Service) Enroll(ctx context.Context, leadID, campaignID int64) (Enrollment, error) {
	en := Enrollment{LeadID: leadID, CampaignID: campaignID, Status: "drafting"}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var enrolled bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM enrollments WHERE lead_id = ?)`, leadID).Scan(&enrolled)
		if err != nil {
			return err
		}
		if enrolled {
			return fmt.Errorf("lead is already enrolled in a campaign")
		}
		var channel string
		if err := tx.QueryRowContext(ctx, `SELECT channel FROM campaigns WHERE id = ?`, campaignID).Scan(&channel); err != nil {
			return err
		}
		ids, err := activeVariantIDs(ctx, tx, campaignID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return fmt.Errorf("campaign has no active variant")
		}
		en.VariantID = ids[s.intn(len(ids))]

		now := store.Ms(s.clock.Now())
		res, err := tx.ExecContext(ctx, `INSERT INTO enrollments
			(lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at)
			VALUES (?, ?, ?, 'drafting', '', ?, ?)`, leadID, campaignID, en.VariantID, now, now)
		if err != nil {
			return err
		}
		if en.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.EnrollmentCreated, Channel: channel,
			CampaignID: campaignID, LeadID: leadID, VariantID: en.VariantID, Result: actionlog.ResultSuccess})
		if err != nil {
			return err
		}
		_, err = s.jobs.EnqueueTx(ctx, tx, "draft.sequence", map[string]int64{"enrollment_id": en.ID},
			jobs.DedupeKey(draftKey(en.ID)))
		return err
	})
	if err != nil {
		return Enrollment{}, fmt.Errorf("enrolling lead %d in campaign %d: %w", leadID, campaignID, err)
	}
	return en, nil
}

func activeVariantIDs(ctx context.Context, tx *sql.Tx, campaignID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM variants WHERE campaign_id = ? AND active = 1 ORDER BY id`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Enrollment returns enrolment id.
func (s *Service) Enrollment(ctx context.Context, id int64) (Enrollment, error) {
	en, err := getEnrollment(ctx, s.db, id)
	if err != nil {
		return Enrollment{}, fmt.Errorf("getting enrolment %d: %w", id, err)
	}
	return en, nil
}

func getEnrollment(ctx context.Context, q rowQuerier, id int64) (Enrollment, error) {
	var en Enrollment
	err := q.QueryRowContext(ctx, `SELECT id, lead_id, campaign_id, variant_id, status, stop_reason
		FROM enrollments WHERE id = ?`, id).
		Scan(&en.ID, &en.LeadID, &en.CampaignID, &en.VariantID, &en.Status, &en.StopReason)
	return en, err
}

// Stop ends enrolment id for reason (replied, owner_handled, bounced,
// rejected, suppressed, country_mode, draft_invalid, send_failed or manual):
// its unsent messages are cancelled and enrollment.stopped is recorded. An
// enrolment already stopped or completed is left as it is.
func (s *Service) Stop(ctx context.Context, enrollmentID int64, reason string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.stopTx(ctx, tx, enrollmentID, reason)
	})
	if err != nil {
		return fmt.Errorf("stopping enrolment %d: %w", enrollmentID, err)
	}
	return nil
}

// StopForLead stops every enrolment of leadID as Stop does. A lead with no
// enrolment is not an error.
func (s *Service) StopForLead(ctx context.Context, leadID int64, reason string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM enrollments WHERE lead_id = ?`, leadID)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.stopTx(ctx, tx, id, reason); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("stopping enrolments of lead %d: %w", leadID, err)
	}
	return nil
}

func (s *Service) stopTx(ctx context.Context, tx *sql.Tx, id int64, reason string) error {
	en, err := getEnrollment(ctx, tx, id)
	if err != nil {
		return err
	}
	if en.Status == "stopped" || en.Status == "completed" {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE enrollments SET status = 'stopped', stop_reason = ?, updated_at = ? WHERE id = ?`,
		reason, store.Ms(s.clock.Now()), id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE messages SET status = 'cancelled'
		WHERE enrollment_id = ? AND status IN ('draft', 'approved', 'scheduled')`, id)
	if err != nil {
		return err
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.EnrollmentStopped, CampaignID: en.CampaignID,
		LeadID: en.LeadID, VariantID: en.VariantID, Result: actionlog.ResultSuccess, Reason: reason})
	return err
}
