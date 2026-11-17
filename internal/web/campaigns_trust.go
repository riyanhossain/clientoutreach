package web

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// trustAfter is how many sequences in a row, approved without an edit, make
// a campaign trusted (PRD-v2 §10). The approval package keeps the rule; the
// page only says how far along the count is.
const trustAfter = 20

// trustView is a saved campaign's trust panel (architecture-fleet §13.3).
type trustView struct {
	Trusted          bool
	Streak, Left     int
	StreakPct        int
	Since            string // the day the campaign became trusted
	SentAlone        int    // sequences sent without waiting since then
	SpotChecks       int    // spot checks waiting for the owner
	FirstSpotCheckID int64
}

// campaignTrust reads campaign id's trust level and streak and, when it is
// trusted, what that has meant since.
func (s *Server) campaignTrust(ctx context.Context, id int64) (*trustView, error) {
	level, streak, err := s.d.Approvals.Trust(ctx, id)
	if err != nil {
		return nil, err
	}
	v := &trustView{Trusted: level == "trusted", Streak: streak, Left: trustAfter - streak,
		StreakPct: streak * 100 / trustAfter}
	if !v.Trusted {
		return v, nil
	}
	now, err := s.now(ctx)
	if err != nil {
		return nil, err
	}
	var since sql.NullInt64
	if err := s.d.DB.QueryRowContext(ctx, `SELECT trust_since_at FROM campaigns WHERE id = ?`, id).
		Scan(&since); err != nil {
		return nil, fmt.Errorf("reading trust of campaign %d: %w", id, err)
	}
	v.Since = store.FromMs(since.Int64).In(now.Location()).Format("Mon 2 Jan")
	// Counted from the last trust change, as the approval package counts.
	if err := s.d.DB.QueryRowContext(ctx, `SELECT count(*) FROM actions
		WHERE type = ? AND campaign_id = ? AND json_extract(detail_json, '$.cause') = 'trusted'
			AND id > (SELECT coalesce(max(id), 0) FROM actions WHERE type = ? AND campaign_id = ?)`,
		actionlog.ApprovalApproved, id, actionlog.CampaignTrustChanged, id).Scan(&v.SentAlone); err != nil {
		return nil, fmt.Errorf("counting trusted sequences of campaign %d: %w", id, err)
	}
	if err := s.d.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(min(i.id), 0) FROM approval_items i
		JOIN enrollments e ON e.id = i.enrollment_id
		WHERE e.campaign_id = ? AND i.kind = 'spot_check' AND i.status = 'pending'`, id).
		Scan(&v.SpotChecks, &v.FirstSpotCheckID); err != nil {
		return nil, fmt.Errorf("counting spot checks of campaign %d: %w", id, err)
	}
	return v, nil
}

// TrustAfter is trustAfter, for the template.
func (campaignForm) TrustAfter() int { return trustAfter }
