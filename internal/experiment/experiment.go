// Package experiment tracks angle comparisons per campaign (architecture-fleet
// §17). It reads campaigns and variants and writes only experiments and their
// actions, never changing who is contacted or how (R7-5).
package experiment

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Experiment is one comparison of a campaign's active angles while all of them
// were in use together. EndedAt is zero while the experiment is running.
type Experiment struct {
	ID, CampaignID     int64
	VariantIDs         []int64
	StartedAt, EndedAt time.Time
	EndReason          string
}

// Outcome is an experiment's measured arms, comparison verdict, and estimated
// days until every arm has results.MinCounted counted contacts.
type Outcome struct {
	Arms     []results.Arm
	Verdict  results.Verdict
	DaysToGo int
}

// Service manages the experiments table and computes experiment outcomes.
type Service struct {
	db      *sql.DB
	results *results.Service
	log     *actionlog.Log
	clock   clock.Clock
}

// New returns a Service over the instance's database.
func New(db *sql.DB, r *results.Service, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, results: r, log: l, clock: c}
}

// List returns every experiment, running first and then ended, newest first.
func (s *Service) List(ctx context.Context) ([]Experiment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, campaign_id, variant_ids_json, started_at, ended_at, end_reason
		FROM experiments
		ORDER BY ended_at IS NOT NULL, COALESCE(ended_at, started_at) DESC, started_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing experiments: %w", err)
	}
	defer rows.Close()

	var out []Experiment
	for rows.Next() {
		e, err := scanExperiment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing experiments: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing experiments: %w", err)
	}
	return out, nil
}

// FindRunning returns campaignID's running experiment, if one exists.
func (s *Service) FindRunning(ctx context.Context, campaignID int64) (Experiment, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, campaign_id, variant_ids_json, started_at, ended_at, end_reason
		FROM experiments WHERE campaign_id = ? AND ended_at IS NULL`, campaignID)
	e, err := scanExperiment(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Experiment{}, false, nil
	}
	if err != nil {
		return Experiment{}, false, fmt.Errorf("reading running experiment for campaign %d: %w", campaignID, err)
	}
	return e, true, nil
}

func scanExperiment(scan func(dest ...any) error) (Experiment, error) {
	var e Experiment
	var rawIDs string
	var startedMs int64
	var endedMs sql.NullInt64
	if err := scan(&e.ID, &e.CampaignID, &rawIDs, &startedMs, &endedMs, &e.EndReason); err != nil {
		return Experiment{}, err
	}
	if err := json.Unmarshal([]byte(rawIDs), &e.VariantIDs); err != nil {
		return Experiment{}, fmt.Errorf("decoding experiment %d variant ids: %w", e.ID, err)
	}
	e.StartedAt = store.FromMs(startedMs)
	if endedMs.Valid {
		e.EndedAt = store.FromMs(endedMs.Int64)
	}
	return e, nil
}
