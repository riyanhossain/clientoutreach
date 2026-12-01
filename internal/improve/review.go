package improve

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// trendDays is the length of each window compared in a campaign's trend (§17.2).
const trendDays = 28

// CampaignWeek is one campaign's weekly activity, 28-day trend, and running
// experiment outcome in a Review.
type CampaignWeek struct {
	CampaignID      int64
	Name            string
	Activity        results.Activity
	Recent, Earlier results.Arm         // §17.2: the campaign's trend
	Trend           results.Verdict     // Compare(Recent, Earlier): clear with Better 0 is "improved", Better 1 "declined"
	Experiment      *experiment.Outcome // running experiment's outcome when the review was written, or nil
}

// Review is the bot's weekly summary of campaigns, running experiments, draft
// quality, and plain-language notes.
type Review struct {
	ID        int64
	WeekAt    time.Time
	CreatedAt time.Time
	Campaigns []CampaignWeek
	Quality   []results.QualityRow // decisions made that week
	Notes     []string             // plain words, such as why a suggestion wasn't written
}

type runningExperiment struct {
	exp          experiment.Experiment
	campaignName string
	outcome      experiment.Outcome
}

// pendingSuggestion holds a candidate suggestion together with the campaign's
// steps and variants read before the single write transaction.
type pendingSuggestion struct {
	sg       Suggestion
	steps    []campaign.Step
	variants []campaign.Variant
}

// HandleWeekly returns the jobs.Handler for improve.weekly. It writes at most
// one review for the last full Monday-to-Sunday week in the bot's time zone,
// together with any suggestions supported by evidence (architecture-fleet §17.6).
func (s *Service) HandleWeekly(x *experiment.Service) jobs.Handler {
	return func(ctx context.Context, _ json.RawMessage) error {
		return s.runWeekly(ctx, x)
	}
}

func (s *Service) runWeekly(ctx context.Context, x *experiment.Service) error {
	now := s.clock.Now()
	thisWeek, err := s.results.WeekStart(ctx, now)
	if err != nil {
		return fmt.Errorf("finding week start: %w", err)
	}
	weekAt, weekEnd := thisWeek.AddDate(0, 0, -7), thisWeek
	exists, err := s.reviewExists(ctx, weekAt)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	// Read everything before the transaction: the instance database has one connection.
	rev, exps, running, err := s.buildReview(ctx, x, weekAt, weekEnd)
	if err != nil {
		return err
	}
	pending, notes, err := s.retireSuggestions(ctx, running, now)
	if err != nil {
		return err
	}
	written, writeNotes, err := s.writtenSuggestions(ctx, rev.Campaigns, exps, now)
	if err != nil {
		return err
	}
	pending = append(pending, written...)
	rev.Notes = append(rev.Notes, notes...)
	rev.Notes = append(rev.Notes, writeNotes...)
	if len(rev.Campaigns) == 0 && len(rev.Notes) == 0 {
		rev.Notes = append(rev.Notes, "Nothing to compare yet.")
	}
	return s.writeReview(ctx, rev, pending, now)
}

func (s *Service) reviewExists(ctx context.Context, weekAt time.Time) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM reviews WHERE week_at = ?)`,
		store.Ms(weekAt)).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("checking weekly review: %w", err)
	}
	return exists, nil
}

func (s *Service) buildReview(ctx context.Context, x *experiment.Service, weekAt, weekEnd time.Time) (Review, []experiment.Experiment, []runningExperiment, error) {
	activities, err := s.results.Activity(ctx, weekAt, weekEnd)
	if err != nil {
		return Review{}, nil, nil, fmt.Errorf("reading weekly activity: %w", err)
	}
	recentTo := weekEnd.AddDate(0, 0, -results.SettleDays)
	recentFrom := recentTo.AddDate(0, 0, -trendDays)
	earlierFrom := recentFrom.AddDate(0, 0, -trendDays)
	recentArms, err := s.results.Campaigns(ctx, recentFrom, recentTo)
	if err != nil {
		return Review{}, nil, nil, fmt.Errorf("reading recent campaign results: %w", err)
	}
	earlierArms, err := s.results.Campaigns(ctx, earlierFrom, recentFrom)
	if err != nil {
		return Review{}, nil, nil, fmt.Errorf("reading earlier campaign results: %w", err)
	}
	quality, err := s.results.Quality(ctx, weekAt, weekEnd)
	if err != nil {
		return Review{}, nil, nil, fmt.Errorf("reading weekly draft quality: %w", err)
	}
	exps, running, outcomes, err := loadExperiments(ctx, x)
	if err != nil {
		return Review{}, nil, nil, err
	}

	actByID := make(map[int64]results.Activity, len(activities))
	for _, a := range activities {
		actByID[a.CampaignID] = a
	}
	earlierByID := make(map[int64]results.Arm, len(earlierArms))
	for _, e := range earlierArms {
		earlierByID[e.CampaignID] = e
	}
	names := make(map[int64]string, len(recentArms))
	campaigns := make([]CampaignWeek, 0, len(recentArms))
	for _, recent := range recentArms {
		names[recent.CampaignID] = recent.Name
		act := actByID[recent.CampaignID]
		act.CampaignID = recent.CampaignID
		earlier := earlierByID[recent.CampaignID]
		campaigns = append(campaigns, CampaignWeek{
			CampaignID: recent.CampaignID,
			Name:       recent.Name,
			Activity:   act,
			Recent:     recent,
			Earlier:    earlier,
			Trend:      compareTrend(recent, earlier),
			Experiment: outcomes[recent.CampaignID],
		})
	}
	for i := range running {
		running[i].campaignName = names[running[i].exp.CampaignID]
	}
	return Review{WeekAt: weekAt, Campaigns: campaigns, Quality: quality}, exps, running, nil
}

func loadExperiments(ctx context.Context, x *experiment.Service) ([]experiment.Experiment, []runningExperiment, map[int64]*experiment.Outcome, error) {
	outcomes := map[int64]*experiment.Outcome{}
	if x == nil {
		return nil, nil, outcomes, nil
	}
	exps, err := x.List(ctx)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("listing experiments: %w", err)
	}
	var running []runningExperiment
	for _, e := range exps {
		if !e.EndedAt.IsZero() {
			continue
		}
		out, err := x.Outcome(ctx, e)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("measuring experiment %d: %w", e.ID, err)
		}
		copyOut := out
		outcomes[e.CampaignID] = &copyOut
		running = append(running, runningExperiment{exp: e, outcome: out})
	}
	return exps, running, outcomes, nil
}

// compareTrend compares recent with earlier through results.Compare and uses
// "Improved" or "Declined" only when the verdict is clear (R7-4).
func compareTrend(recent, earlier results.Arm) results.Verdict {
	r, e := recent, earlier
	r.Name, e.Name = "Recent 28 days", "Earlier 28 days"
	v := results.Compare([]results.Arm{r, e})
	if v.State != "clear" {
		return v
	}
	if v.Better == 0 {
		v.Words = fmt.Sprintf("Improved: %s positive replies in the recent 28 days (%d counted), up from %s in the earlier 28 days (%d counted).",
			recent.PositiveRate().Words(), recent.Counted, earlier.PositiveRate().Words(), earlier.Counted)
	} else {
		v.Words = fmt.Sprintf("Declined: %s positive replies in the recent 28 days (%d counted), down from %s in the earlier 28 days (%d counted).",
			recent.PositiveRate().Words(), recent.Counted, earlier.PositiveRate().Words(), earlier.Counted)
	}
	return v
}

// retireSuggestions turns each clear running experiment into a retire_variant
// candidate for its worse angle, and notes mixed experiments.
func (s *Service) retireSuggestions(ctx context.Context, running []runningExperiment, now time.Time) ([]pendingSuggestion, []string, error) {
	var pending []pendingSuggestion
	var notes []string
	for _, r := range running {
		if r.outcome.Verdict.State == "mixed" {
			notes = append(notes, fmt.Sprintf("%s: %s No angle was retired.", r.campaignName, r.outcome.Verdict.Words))
			continue
		}
		if r.outcome.Verdict.State != "clear" {
			continue
		}
		_, steps, variants, err := s.campaigns.Get(ctx, r.exp.CampaignID)
		if err != nil {
			return nil, nil, fmt.Errorf("reading campaign %d for suggestion: %w", r.exp.CampaignID, err)
		}
		worse := r.outcome.Arms[r.outcome.Verdict.Worse]
		pending = append(pending, pendingSuggestion{
			sg: Suggestion{
				Kind:       KindRetireVariant,
				CampaignID: r.exp.CampaignID,
				VariantID:  worse.VariantID,
				Evidence: Evidence{
					From:    r.exp.StartedAt,
					To:      now,
					Arms:    r.outcome.Arms,
					Verdict: r.outcome.Verdict,
				},
			},
			steps:    steps,
			variants: variants,
		})
	}
	return pending, notes, nil
}

func (s *Service) writeReview(ctx context.Context, rev Review, pending []pendingSuggestion, now time.Time) error {
	rev.CreatedAt = now
	body, err := json.Marshal(rev)
	if err != nil {
		return fmt.Errorf("encoding weekly review: %w", err)
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO reviews (week_at, body_json, created_at) VALUES (?, ?, ?)`,
			store.Ms(rev.WeekAt), string(body), store.Ms(now))
		if err != nil {
			return fmt.Errorf("writing weekly review: %w", err)
		}
		reviewID, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("reading review id: %w", err)
		}
		saved := 0
		for _, p := range pending {
			p.sg.ReviewID = reviewID
			if _, err := s.save(ctx, tx, p.sg, p.steps, p.variants); err != nil {
				if errors.Is(err, ErrRepeat) || errors.Is(err, ErrNoEvidence) {
					continue
				}
				return err
			}
			saved++
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.ReviewWritten,
			Detail: map[string]any{
				"review_id":   reviewID,
				"week_at":     store.Ms(rev.WeekAt),
				"suggestions": saved,
			},
		})
		return err
	})
}

// FindLatestReview returns the most recent weekly review, or false when none
// has been written yet.
func (s *Service) FindLatestReview(ctx context.Context) (Review, bool, error) {
	var id, weekMs, createdMs int64
	var body string
	err := s.db.QueryRowContext(ctx, `SELECT id, week_at, body_json, created_at FROM reviews
		ORDER BY week_at DESC, id DESC LIMIT 1`).Scan(&id, &weekMs, &body, &createdMs)
	if errors.Is(err, sql.ErrNoRows) {
		return Review{}, false, nil
	}
	if err != nil {
		return Review{}, false, fmt.Errorf("reading latest review: %w", err)
	}
	var rev Review
	if err := json.Unmarshal([]byte(body), &rev); err != nil {
		return Review{}, false, fmt.Errorf("decoding review %d: %w", id, err)
	}
	rev.ID = id
	rev.WeekAt = store.FromMs(weekMs)
	rev.CreatedAt = store.FromMs(createdMs)
	return rev, true, nil
}
