package strategy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// written is how a writing version ends: its sections, or a failure.
type written struct {
	sections             []Section
	missing              []string
	promptID, model      string
	promptVersion        int
	failCode, failReason string // set when the version fails
	problems             int    // in the last reply, when it fails as invalid
}

// HandleWrite is the strategy.write job handler. It asks the model for a
// writing version's sections, from the brief and identity for origin bot or
// from the owner's words for origin dictated, and asks once more naming the
// problems of an invalid reply. The version ends proposed, or failed with a
// plain reason, so none is left writing; only a database error is returned.
func (s *Service) HandleWrite(ctx context.Context, payload json.RawMessage) error {
	var p jobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding strategy.write payload: %w", err))
	}
	v, err := s.Get(ctx, p.StrategyID)
	if err != nil {
		return err
	}
	if v.Status != "writing" {
		return nil // written by an earlier run: the queue runs a job at least once
	}
	w, err := s.write(ctx, v)
	if err != nil {
		return err
	}
	return s.finish(ctx, v, w)
}

// write asks the model for v's sections, at most twice.
func (s *Service) write(ctx context.Context, v Version) (written, error) {
	var w written
	var problems []string
	for range 2 {
		req, err := s.request(ctx, v, problems)
		if err != nil {
			return written{}, err
		}
		resp, err := s.model.Complete(ctx, req)
		w.promptID, w.promptVersion, w.model = req.PromptID, req.PromptVersion, resp.Model
		if err != nil {
			w.failCode, w.failReason = modelFailure(err)
			slog.WarnContext(ctx, "strategy model call failed", "strategy_id", v.ID, "err", err)
			return w, nil
		}
		w.sections, w.missing, err = parseReply(resp.Text)
		if err != nil {
			problems = []string{"The reply was not the JSON object asked for."}
		} else if problems, err = s.Validate(ctx, w.sections); err != nil {
			return written{}, err
		}
		if len(problems) == 0 {
			return w, nil
		}
	}
	w.failCode, w.problems = "invalid", len(problems)
	w.failReason = "The model's reply was not the strategy asked for, even when asked again: " +
		strings.Join(problems, " ")
	return w, nil
}

// modelFailure returns an action reason and the owner's plain words for a
// failed model call.
func modelFailure(err error) (string, string) {
	switch {
	case errors.Is(err, settings.ErrNoModel):
		return "no_model", "Choose a model for planning in Settings, then ask again."
	case errors.Is(err, llm.ErrBudgetExceeded):
		return "budget", "Today's model budget is spent. Ask again tomorrow, or raise the budget in Settings."
	default:
		return "model_error", "The model did not answer. Ask again in a moment."
	}
}

// request is the model call for v: strategy.propose for origin bot,
// strategy.file for dictated, with the last reply's problems if any.
func (s *Service) request(ctx context.Context, v Version, problems []string) (llm.Request, error) {
	countries, err := s.emailCountries(ctx)
	if err != nil {
		return llm.Request{}, err
	}
	r := llm.Request{Task: "plan", JSON: true, MaxTokens: maxReplyTokens}
	var input any
	if v.Origin == "bot" {
		in, err := s.proposeInput(ctx)
		if err != nil {
			return llm.Request{}, err
		}
		in.Countries, in.WebSearch, in.Problems = countries, s.webSearch, problems
		input = in
		r.PromptID, r.PromptVersion, r.System = proposePromptID, proposePromptVersion, withOverture(proposeSystem)
	} else {
		input = fileInput{DictatedText: v.DictatedText, Countries: countries, WebSearch: s.webSearch, Problems: problems}
		r.PromptID, r.PromptVersion, r.System = filePromptID, filePromptVersion, withOverture(fileSystem)
	}
	b, err := json.Marshal(input)
	if err != nil {
		return llm.Request{}, fmt.Errorf("encoding strategy request: %w", err)
	}
	r.User = string(b)
	return r, nil
}

// proposeInput reads the brief, the identity, the goal and the starting
// point: the only settings a proposal is written from.
func (s *Service) proposeInput(ctx context.Context) (proposeInput, error) {
	var in proposeInput
	var err error
	if in.Brief, err = s.settings.BotBrief(ctx); err != nil {
		return proposeInput{}, err
	}
	if in.Identity, err = s.settings.Profile(ctx); err != nil {
		return proposeInput{}, err
	}
	if in.Goal, err = s.settings.BotGoal(ctx); err != nil {
		return proposeInput{}, err
	}
	in.StartingPoint, err = s.settings.BotStartHint(ctx)
	return in, err
}

// finish ends writing version v as w says, with its action, in one
// transaction. The action carries counts only, never the brief or the text.
func (s *Service) finish(ctx context.Context, v Version, w written) error {
	status := "proposed"
	entry := actionlog.Entry{Type: actionlog.StrategyProposed, Result: actionlog.ResultSuccess, PromptID: w.promptID,
		PromptVersion: w.promptVersion, Model: w.model, Detail: map[string]any{"strategy_id": v.ID,
			"version": v.Version, "sections": len(w.sections), "missing": len(w.missing)}}
	if w.failCode != "" {
		status, w.sections, w.missing = "failed", nil, nil
		entry.Type, entry.Result, entry.Reason = actionlog.StrategyFailed, actionlog.ResultFailed, w.failCode
		entry.Detail = map[string]any{"strategy_id": v.ID, "version": v.Version, "problems": w.problems}
	}
	sections, err := json.Marshal(w.sections)
	if err != nil {
		return fmt.Errorf("encoding sections: %w", err)
	}
	missing, err := json.Marshal(w.missing)
	if err != nil {
		return fmt.Errorf("encoding missing: %w", err)
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE strategies SET status = ?, sections_json = ?, missing_json = ?,
			fail_reason = ? WHERE id = ? AND status = 'writing'`, status, string(sections), string(missing),
			w.failReason, v.ID)
		if err != nil {
			return fmt.Errorf("finishing strategy %d: %w", v.ID, err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err // another run finished it first
		}
		_, err = s.log.RecordTx(ctx, tx, entry)
		return err
	})
}
