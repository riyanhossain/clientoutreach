package experiment

import (
	"context"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// paceDays is the trailing window used to estimate each arm's enrolment pace.
const paceDays = 14

// Outcome measures e's arms on leads enrolled while e ran, compares them, and
// estimates DaysToGo until every arm reaches results.MinCounted.
func (s *Service) Outcome(ctx context.Context, e Experiment) (Outcome, error) {
	arms, err := s.results.Arms(ctx, e.CampaignID, e.VariantIDs, e.StartedAt, e.EndedAt)
	if err != nil {
		return Outcome{}, fmt.Errorf("measuring experiment %d: %w", e.ID, err)
	}
	days, err := s.daysToGo(ctx, e, arms)
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{
		Arms:     arms,
		Verdict:  results.Compare(arms),
		DaysToGo: days,
	}, nil
}

func (s *Service) daysToGo(ctx context.Context, e Experiment, arms []results.Arm) (int, error) {
	if !e.EndedAt.IsZero() {
		return 0, nil
	}
	reached := true
	for _, a := range arms {
		if a.Counted < results.MinCounted {
			reached = false
			break
		}
	}
	if reached {
		return 0, nil
	}

	now := s.clock.Now()
	since := now.AddDate(0, 0, -paceDays)
	if e.StartedAt.After(since) {
		since = e.StartedAt
	}
	recent, err := s.recentEnrolments(ctx, e.CampaignID, since, now)
	if err != nil {
		return 0, err
	}

	worst := 0
	for _, a := range arms {
		if a.Counted >= results.MinCounted {
			continue
		}
		need := max(0, results.MinCounted-a.Contacted)
		if need == 0 {
			worst = max(worst, results.SettleDays)
			continue
		}
		r := recent[a.VariantID]
		if r == 0 {
			return -1, nil
		}
		// Ceiling of need / (r / paceDays), plus SettleDays for the last lead to settle.
		days := (need*paceDays+r-1)/r + results.SettleDays
		worst = max(worst, days)
	}
	return worst, nil
}

func (s *Service) recentEnrolments(ctx context.Context, campaignID int64, from, to time.Time) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT variant_id, COUNT(*) FROM enrollments
		WHERE campaign_id = ? AND created_at >= ? AND created_at < ?
		GROUP BY variant_id`, campaignID, store.Ms(from), store.Ms(to))
	if err != nil {
		return nil, fmt.Errorf("counting recent enrolments for campaign %d: %w", campaignID, err)
	}
	defer rows.Close()

	counts := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scanning recent enrolments for campaign %d: %w", campaignID, err)
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting recent enrolments for campaign %d: %w", campaignID, err)
	}
	return counts, nil
}
