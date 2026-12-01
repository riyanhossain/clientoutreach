package experiment

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const endReasonAnglesChanged = "angles_changed"

type armSummary struct {
	VariantID int64 `json:"variant_id"`
	Counted   int   `json:"counted"`
	Positive  int   `json:"positive"`
	Stops     int   `json:"stops"`
}

// HandleWatch is the jobs.Handler for experiment.watch. It aligns each
// campaign's running experiment with its active angles regardless of campaign
// status (architecture-fleet §17.6).
func (s *Service) HandleWatch(ctx context.Context, _ json.RawMessage) error {
	now := s.clock.Now()
	campaigns, err := s.campaignIDs(ctx)
	if err != nil {
		return err
	}
	for _, cid := range campaigns {
		if err := s.watchCampaign(ctx, cid, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) watchCampaign(ctx context.Context, campaignID int64, now time.Time) error {
	active, err := s.activeVariants(ctx, campaignID)
	if err != nil {
		return err
	}
	running, hasRunning, err := s.FindRunning(ctx, campaignID)
	if err != nil {
		return err
	}
	if hasRunning && slices.Equal(running.VariantIDs, active) {
		return nil
	}
	if hasRunning {
		if err := s.end(ctx, running, now); err != nil {
			return err
		}
	}
	if len(active) >= 2 {
		return s.start(ctx, campaignID, active, now)
	}
	return nil
}

func (s *Service) start(ctx context.Context, campaignID int64, variantIDs []int64, now time.Time) error {
	rawIDs, err := json.Marshal(variantIDs)
	if err != nil {
		return fmt.Errorf("encoding variant ids for campaign %d: %w", campaignID, err)
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO experiments (campaign_id, variant_ids_json, started_at, end_reason)
			VALUES (?, ?, ?, '')`, campaignID, string(rawIDs), store.Ms(now))
		if err != nil {
			return fmt.Errorf("starting experiment for campaign %d: %w", campaignID, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("reading new experiment id for campaign %d: %w", campaignID, err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:       actionlog.ExperimentStarted,
			CampaignID: campaignID,
			Detail: map[string]any{
				"experiment_id": id,
				"variant_ids":   variantIDs,
			},
		})
		return err
	})
}

func (s *Service) end(ctx context.Context, running Experiment, now time.Time) error {
	// Measure before InTx: the database pool has one connection, so calling
	// s.results.Arms inside a transaction would deadlock.
	arms, err := s.results.Arms(ctx, running.CampaignID, running.VariantIDs, running.StartedAt, now)
	if err != nil {
		return fmt.Errorf("measuring ending experiment %d: %w", running.ID, err)
	}
	summary := make([]armSummary, len(arms))
	for i, a := range arms {
		summary[i] = armSummary{VariantID: a.VariantID, Counted: a.Counted, Positive: a.Positive, Stops: a.Stops}
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE experiments SET ended_at = ?, end_reason = ? WHERE id = ?`,
			store.Ms(now), endReasonAnglesChanged, running.ID); err != nil {
			return fmt.Errorf("ending experiment %d: %w", running.ID, err)
		}
		_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:       actionlog.ExperimentEnded,
			CampaignID: running.CampaignID,
			Reason:     endReasonAnglesChanged,
			Detail: map[string]any{
				"experiment_id": running.ID,
				"reason":        endReasonAnglesChanged,
				"arms":          summary,
			},
		})
		return err
	})
}

func (s *Service) campaignIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM campaigns ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listing campaigns for experiment watch: %w", err)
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
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing campaigns for experiment watch: %w", err)
	}
	return ids, nil
}

func (s *Service) activeVariants(ctx context.Context, campaignID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM variants WHERE campaign_id = ? AND active = 1 ORDER BY id`,
		campaignID)
	if err != nil {
		return nil, fmt.Errorf("listing active angles for campaign %d: %w", campaignID, err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning angle id for campaign %d: %w", campaignID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing active angles for campaign %d: %w", campaignID, err)
	}
	return ids, nil
}
