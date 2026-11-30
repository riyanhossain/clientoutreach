package strategy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Propose asks the bot to propose a strategy from the brief and identity. It
// stores a writing version and queues strategy.write in one transaction, and
// returns the version's id.
func (s *Service) Propose(ctx context.Context) (int64, error) {
	return s.startWriting(ctx, Version{Status: "writing", Origin: "bot"})
}

// Dictate asks the bot to file text, the owner's own words, into sections,
// as Propose does.
func (s *Service) Dictate(ctx context.Context, text string) (int64, error) {
	if strings.TrimSpace(text) == "" {
		return 0, errors.New("write the strategy in your own words first")
	}
	return s.startWriting(ctx, Version{Status: "writing", Origin: "dictated", DictatedText: text})
}

// startWriting stores v and queues strategy.write for it. A strategy needs a
// brief, so it refuses while the bot has none.
func (s *Service) startWriting(ctx context.Context, v Version) (int64, error) {
	brief, err := s.settings.BotBrief(ctx)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(brief) == "" {
		return 0, errors.New("a strategy needs the bot's brief: write the brief first")
	}
	var id int64
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if id, _, err = s.insert(ctx, tx, v); err != nil {
			return err
		}
		_, err = s.jobs.EnqueueTx(ctx, tx, "strategy.write", jobPayload{StrategyID: id})
		return err
	})
	return id, err
}

// Edit stores the owner's sections as a new proposed version based on
// version basedOn, 0 for none, and returns its id. Sections with problems
// are refused, and nothing is stored.
func (s *Service) Edit(ctx context.Context, basedOn int64, sections []Section) (int64, error) {
	problems, err := s.Validate(ctx, sections)
	if err != nil {
		return 0, err
	}
	if len(problems) > 0 {
		return 0, fmt.Errorf("the strategy can't be saved: %s", strings.Join(problems, " "))
	}
	var id int64
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var number int
		id, number, err = s.insert(ctx, tx, Version{Status: "proposed", Origin: "owner", BasedOn: basedOn,
			Sections: sections})
		if err != nil {
			return err
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.StrategyEdited, Result: actionlog.ResultSuccess,
			Detail: map[string]any{"strategy_id": id, "version": number, "based_on": basedOn}})
		return err
	})
	return id, err
}

// Approve makes proposed version id the approved one, supersedes the version
// approved before it and queues strategy.apply, in one transaction. Only the
// owner's approval runs a strategy.
func (s *Service) Approve(ctx context.Context, id int64) error {
	now := store.Ms(s.clock.Now())
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		number, err := proposedVersion(ctx, tx, id)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE strategies SET status = 'superseded', decided_at = ?
			WHERE status = 'approved'`, now)
		if err != nil {
			return fmt.Errorf("superseding the approved strategy: %w", err)
		}
		superseded, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategies SET status = 'approved', decided_at = ? WHERE id = ?`,
			now, id); err != nil {
			return fmt.Errorf("approving strategy %d: %w", id, err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.StrategyApproved, Result: actionlog.ResultSuccess,
			Detail: map[string]any{"strategy_id": id, "version": number, "superseded": superseded}})
		if err != nil {
			return err
		}
		_, err = s.jobs.EnqueueTx(ctx, tx, "strategy.apply", jobPayload{StrategyID: id})
		return err
	})
}

// Discard sets proposed version id aside without running it.
func (s *Service) Discard(ctx context.Context, id int64) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		number, err := proposedVersion(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategies SET status = 'discarded', decided_at = ? WHERE id = ?`,
			store.Ms(s.clock.Now()), id); err != nil {
			return fmt.Errorf("discarding strategy %d: %w", id, err)
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.StrategyDiscarded,
			Result: actionlog.ResultSuccess, Detail: map[string]any{"strategy_id": id, "version": number}})
		return err
	})
}

// proposedVersion returns version id's number, or an error unless it is
// proposed: only a proposal waits for the owner's decision.
func proposedVersion(ctx context.Context, tx *sql.Tx, id int64) (int, error) {
	var number int
	var status string
	err := tx.QueryRowContext(ctx, `SELECT version, status FROM strategies WHERE id = ?`, id).Scan(&number, &status)
	if err != nil {
		return 0, fmt.Errorf("reading strategy %d: %w", id, err)
	}
	if status != "proposed" {
		return 0, fmt.Errorf("version %d is %s; only a proposed version can be approved or discarded", number, status)
	}
	return number, nil
}
