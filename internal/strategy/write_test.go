package strategy_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestInvalidReplyIsAskedOnceMoreNamingTheProblems(t *testing.T) {
	tooMany := emailSection()
	tooMany.DailyVolume = 80
	e := newEnv(t, []string{reply(t, nil, tooMany), reply(t, nil, emailSection())})

	v := e.propose(t)

	reqs := e.model.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d model calls, want 2", len(reqs))
	}
	var retry struct {
		Brief    string   `json:"brief"`
		Problems []string `json:"problems"`
	}
	if err := json.Unmarshal([]byte(reqs[1].User), &retry); err != nil {
		t.Fatalf("decoding the second user message: %v", err)
	}
	if retry.Brief != brief || len(retry.Problems) != 1 || !strings.Contains(retry.Problems[0], "80") {
		t.Errorf("second user message = brief %q, problems %q; want the brief again and the daily volume named",
			retry.Brief, retry.Problems)
	}
	if v.Status != "proposed" || v.Sections[0].DailyVolume != 20 {
		t.Errorf("version = %s with daily volume %d, want proposed with the second reply's 20",
			v.Status, v.Sections[0].DailyVolume)
	}
}

func TestSecondInvalidReplyFailsTheVersion(t *testing.T) {
	tooMany := emailSection()
	tooMany.DailyVolume = 80
	e := newEnv(t, []string{reply(t, nil, tooMany), "not json"})

	v := e.propose(t)

	if v.Status != "failed" || !strings.Contains(v.FailReason, "not the strategy asked for") {
		t.Errorf("version = %s, reason %q; want failed, saying the reply was not a strategy", v.Status, v.FailReason)
	}
	if len(v.Sections) != 0 {
		t.Errorf("a failed version kept %d sections", len(v.Sections))
	}
	failed := e.actions(t, actionlog.StrategyFailed)
	if len(failed) != 1 || failed[0].Reason != "invalid" || failed[0].Detail["problems"] != 1.0 {
		t.Errorf("strategy.failed actions = %+v, want one with reason invalid and 1 problem", failed)
	}
}

func TestModelErrorsFailTheVersion(t *testing.T) {
	for _, tc := range []struct {
		name, want, reason string
		err                error
	}{
		{"no model", "Choose a model for planning", "no_model", fmt.Errorf("task %q: %w", "plan", settings.ErrNoModel)},
		{"budget spent", "budget", "budget", llm.ErrBudgetExceeded},
		{"no answer", "did not answer", "model_error", errors.New("connection refused")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.model.FailNext(tc.err)

			v := e.propose(t)

			if v.Status != "failed" || !strings.Contains(v.FailReason, tc.want) {
				t.Errorf("version = %s, reason %q; want failed, mentioning %q", v.Status, v.FailReason, tc.want)
			}
			if strings.Contains(v.FailReason, "connection refused") {
				t.Errorf("reason %q passes on the error's own words", v.FailReason)
			}
			failed := e.actions(t, actionlog.StrategyFailed)
			if len(failed) != 1 || failed[0].Reason != tc.reason {
				t.Errorf("strategy.failed actions = %+v, want one with reason %s", failed, tc.reason)
			}
		})
	}
}

func TestWriteDoesNothingForAVersionAlreadyWritten(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	v := e.propose(t)

	payload := fmt.Sprintf(`{"strategy_id": %d}`, v.ID)
	if err := e.svc.HandleWrite(t.Context(), json.RawMessage(payload)); err != nil {
		t.Fatalf("HandleWrite again: %v", err)
	}

	if n := len(e.model.Requests()); n != 1 {
		t.Errorf("%d model calls, want only the first", n)
	}
	if got := e.get(t, v.ID); got.Status != "proposed" {
		t.Errorf("status = %s, want proposed", got.Status)
	}
}
