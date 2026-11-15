package leads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Stage is where a lead is in the pipeline.
type Stage string

// Stages, in pipeline order, then the three exit stages.
const (
	StageFound        Stage = "found"
	StageQualified    Stage = "qualified"
	StageContacted    Stage = "contacted"
	StageReplied      Stage = "replied"
	StagePositive     Stage = "positive"
	StageCallBooked   Stage = "call_booked"
	StageWon          Stage = "won"
	StageLost         Stage = "lost"
	StageDisqualified Stage = "disqualified"
	StageDoNotContact Stage = "do_not_contact"
)

// ErrIllegalStage is returned by SetStage for a move the pipeline does not
// allow. The lead is left as it was.
var ErrIllegalStage = errors.New("illegal stage change")

// manualPrefix marks a cause as the owner's own decision, which may move a
// lead anywhere except out of do_not_contact.
const manualPrefix = "manual:"

// pipelineRank is a stage's position along found → won, or -1 for an exit
// stage or an unknown one.
func pipelineRank(st Stage) int {
	switch st {
	case StageFound:
		return 0
	case StageQualified:
		return 1
	case StageContacted:
		return 2
	case StageReplied:
		return 3
	case StagePositive:
		return 4
	case StageCallBooked:
		return 5
	case StageWon:
		return 6
	}
	return -1
}

func exitStage(st Stage) bool {
	return st == StageLost || st == StageDisqualified || st == StageDoNotContact
}

func knownStage(st Stage) bool { return pipelineRank(st) >= 0 || exitStage(st) }

// legalMove reports whether a lead may go from one stage to another for the
// given cause. do_not_contact is checked first because it is permanent
// (architecture §9, invariant 3): not even the owner's cause lifts it.
func legalMove(from, to Stage, cause string) bool {
	switch {
	case from == StageDoNotContact:
		return false
	case exitStage(to), strings.HasPrefix(cause, manualPrefix):
		return true
	}
	f := pipelineRank(from)
	return f >= 0 && pipelineRank(to) > f
}

// SetStage moves lead id to stage to and records lead.stage_changed with
// "from", "to" and "cause" in the same transaction. Leads move forward along
// found → won, skipping allowed; any lead may become lost, disqualified or
// do_not_contact; a cause starting "manual:" allows any other move; nothing
// leaves do_not_contact. A disallowed move returns ErrIllegalStage. Moving to
// the current stage changes and records nothing.
func (s *Service) SetStage(ctx context.Context, id int64, to Stage, cause string) error {
	if !knownStage(to) {
		return fmt.Errorf("moving lead %d: unknown stage %q", id, to)
	}
	if strings.TrimSpace(cause) == "" {
		return fmt.Errorf("moving lead %d to %s: cause is empty", id, to)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT stage FROM leads WHERE id = ?`, id).Scan(&current); err != nil {
			return err
		}
		from := Stage(current)
		if from == to {
			return nil
		}
		if !legalMove(from, to, cause) {
			return fmt.Errorf("%w: %s to %s", ErrIllegalStage, from, to)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE leads SET stage = ?, updated_at = ? WHERE id = ?`,
			string(to), store.Ms(s.clock.Now()), id); err != nil {
			return err
		}
		_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:   actionlog.LeadStageChanged,
			LeadID: id,
			Detail: map[string]any{"from": string(from), "to": string(to), "cause": cause},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("moving lead %d to %s: %w", id, to, err)
	}
	return nil
}
