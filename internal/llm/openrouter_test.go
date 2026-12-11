package llm_test

import (
	"bytes"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestCompleteSendsModelFromSettings(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))

	resp, err := h.client.Complete(t.Context(), scoreRequest())
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	reqs := h.server.requests()
	if len(reqs) != 1 {
		t.Fatalf("server saw %d requests, want 1", len(reqs))
	}
	body := reqs[0]
	if body["model"] != scoreModel {
		t.Errorf("model sent = %v, want %q", body["model"], scoreModel)
	}
	if h.server.auth[0] != "Bearer "+testAPIKey {
		t.Errorf("Authorization header = %q, want the bearer key", h.server.auth[0])
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %v, want a system and a user message", body["messages"])
	}
	for i, want := range []map[string]any{
		{"role": "system", "content": "You score leads."},
		{"role": "user", "content": "Lead: Example Dental, example.com"},
	} {
		got, _ := msgs[i].(map[string]any)
		if got["role"] != want["role"] || got["content"] != want["content"] {
			t.Errorf("message %d = %v, want %v", i, got, want)
		}
	}
	format, _ := body["response_format"].(map[string]any)
	if format["type"] != "json_object" {
		t.Errorf("response_format = %v, want {type: json_object}", body["response_format"])
	}
	if body["max_tokens"] != float64(200) {
		t.Errorf("max_tokens = %v, want 200", body["max_tokens"])
	}
	want := llm.Response{Text: `{"score":7}`, Model: scoreModel, InputTokens: 120, OutputTokens: 30, CostMicros: 420}
	if resp != want {
		t.Errorf("Complete = %+v, want %+v", resp, want)
	}
}

func TestCompleteWithoutJSONAsksForNoFormat(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	h.server.answer(http.StatusOK, completion("Plain text reply.", 10, 5, 0.0001))
	r := scoreRequest()
	r.JSON = false

	resp, err := h.client.Complete(t.Context(), r)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if _, ok := h.server.requests()[0]["response_format"]; ok {
		t.Error("response_format sent for a request that did not ask for JSON")
	}
	if resp.Text != "Plain text reply." {
		t.Errorf("Text = %q, want the plain reply", resp.Text)
	}
}

func TestCompleteWithoutModelMakesNoRequest(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	r := scoreRequest()
	r.Task = "draft"

	_, err := h.client.Complete(t.Context(), r)

	if !errors.Is(err, settings.ErrNoModel) {
		t.Errorf("error = %v, want ErrNoModel", err)
	}
	if n := len(h.server.requests()); n != 0 {
		t.Errorf("server saw %d requests, want none", n)
	}
}

func TestCompleteLogsCallAndAction(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))

	if _, err := h.client.Complete(t.Context(), scoreRequest()); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	rows := callRows(t, h.db)
	wantRow := callRow{
		Task: "score", Model: scoreModel, PromptID: "score.fit", Status: "ok",
		PromptVersion: 3, InputTokens: 120, OutputTokens: 30, CostMicros: 420,
		DurationMs: serverDuration.Milliseconds(), LeadID: sql.NullInt64{Int64: 42, Valid: true},
	}
	if len(rows) != 1 || rows[0] != wantRow {
		t.Errorf("llm_calls = %+v, want one row %+v", rows, wantRow)
	}

	actions := llmActions(t, h.log)
	if len(actions) != 1 {
		t.Fatalf("got %d llm.call actions, want 1", len(actions))
	}
	a := actions[0]
	if a.PromptID != "score.fit" || a.PromptVersion != 3 || a.Model != scoreModel || a.LeadID != 42 ||
		a.CostMicros != 420 || a.Duration != serverDuration || a.Result != actionlog.ResultSuccess {
		t.Errorf("action = %+v, want prompt score.fit v3, model, lead 42, cost 420, duration 1.5s, success", a)
	}
	if a.Detail["task"] != "score" || a.Detail["input_tokens"] != float64(120) || a.Detail["output_tokens"] != float64(30) {
		t.Errorf("action detail = %v, want task and token counts", a.Detail)
	}
	if _, ok := a.Detail["cost_unknown"]; ok {
		t.Errorf("action detail = %v, cost_unknown set although the reply carried a cost", a.Detail)
	}
}

func TestCompleteMarksMissingCostUnknown(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	h.server.answer(http.StatusOK, `{"model":"`+scoreModel+`","choices":[{"message":{"role":"assistant","content":"{\"score\":7}"}}],`+
		`"usage":{"prompt_tokens":120,"completion_tokens":30}}`)

	resp, err := h.client.Complete(t.Context(), scoreRequest())
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	if resp.CostMicros != 0 {
		t.Errorf("CostMicros = %d, want 0 when the reply has no cost", resp.CostMicros)
	}
	if rows := callRows(t, h.db); len(rows) != 1 || rows[0].CostMicros != 0 {
		t.Errorf("llm_calls = %+v, want one row with cost 0", rows)
	}
	if a := llmActions(t, h.log); len(a) != 1 || a[0].Detail["cost_unknown"] != true {
		t.Errorf("actions = %+v, want one with cost_unknown true", a)
	}
}

func TestBudgetExceededMakesNoRequest(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	if err := h.settings.Set(t.Context(), "llm_daily_budget_micros", 420); err != nil {
		t.Fatalf("setting budget: %v", err)
	}
	if _, err := h.client.Complete(t.Context(), scoreRequest()); err != nil {
		t.Fatalf("first Complete: %v", err)
	}

	_, err := h.client.Complete(t.Context(), scoreRequest())

	if !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Errorf("error = %v, want ErrBudgetExceeded", err)
	}
	if n := len(h.server.requests()); n != 1 {
		t.Errorf("server saw %d requests, want only the first call's", n)
	}
	rows := callRows(t, h.db)
	if len(rows) != 2 || rows[1].Status != "budget" || rows[1].CostMicros != 0 || rows[1].Model != scoreModel {
		t.Errorf("llm_calls = %+v, want a second row with status budget and no cost", rows)
	}
	if a := llmActions(t, h.log); len(a) != 2 || a[0].Result != actionlog.ResultSkipped {
		t.Errorf("actions = %+v, want the newest llm.call skipped", a)
	}
}

func TestBudgetResetsNextLocalDay(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("loading zone: %v", err)
	}
	// 23:30 in New York is 04:30 UTC, so one hour later is a new local day
	// but still the same UTC day: a UTC-based budget would stay blocked.
	h := newHarness(t, time.Date(2026, 11, 16, 23, 30, 0, 0, ny))
	wh := settings.WorkingHours{Timezone: "America/New_York", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}}
	if err := h.settings.Set(t.Context(), "working_hours", wh); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := h.settings.Set(t.Context(), "llm_daily_budget_micros", 420); err != nil {
		t.Fatalf("setting budget: %v", err)
	}
	if _, err := h.client.Complete(t.Context(), scoreRequest()); err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if _, err := h.client.Complete(t.Context(), scoreRequest()); !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("same-day Complete error = %v, want ErrBudgetExceeded", err)
	}

	h.clock.Advance(time.Hour)

	if _, err := h.client.Complete(t.Context(), scoreRequest()); err != nil {
		t.Errorf("Complete after local midnight: %v, want success", err)
	}
	if n := len(h.server.requests()); n != 2 {
		t.Errorf("server saw %d requests, want 2", n)
	}
}

func TestEmptyReplyIsAnError(t *testing.T) {
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	h.server.answer(http.StatusOK, completion("", 120, 0, 0.0001))

	_, err := h.client.Complete(t.Context(), scoreRequest())

	if !errors.Is(err, llm.ErrEmptyReply) {
		t.Errorf("error = %v, want ErrEmptyReply", err)
	}
	assertLoggedAsError(t, h, 100)
}

func TestBadJSONIsAnError(t *testing.T) {
	for _, reply := range []string{"I can't help with that", "[1,2]", "null"} {
		t.Run(reply, func(t *testing.T) {
			h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
			h.server.answer(http.StatusOK, completion(reply, 120, 8, 0.0001))

			_, err := h.client.Complete(t.Context(), scoreRequest())

			if !errors.Is(err, llm.ErrBadJSON) {
				t.Errorf("error = %v, want ErrBadJSON", err)
			}
			assertLoggedAsError(t, h, 100)
		})
	}
}

func TestServerErrorIsReturnedAndLogged(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
			h.server.answer(status, `{"error":{"code":`+jsonInt(status)+`,"message":"upstream trouble"}}`)

			_, err := h.client.Complete(t.Context(), scoreRequest())

			if err == nil || !strings.Contains(err.Error(), jsonInt(status)) || !strings.Contains(err.Error(), "upstream trouble") {
				t.Errorf("error = %v, want one naming status %d and the server's message", err, status)
			}
			assertLoggedAsError(t, h, 0)
		})
	}
}

func TestAPIKeyNeverAppearsInLogsOrErrors(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	h := newHarness(t, time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC))
	// A server that echoes the key back must not leak it through the error.
	h.server.answer(http.StatusUnauthorized, `{"error":{"code":401,"message":"bad key `+testAPIKey+`"}}`)

	_, err := h.client.Complete(t.Context(), scoreRequest())

	if err == nil {
		t.Fatal("Complete succeeded, want an error")
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error contains the API key: %v", err)
	}
	if strings.Contains(logs.String(), testAPIKey) {
		t.Errorf("slog output contains the API key: %s", logs.String())
	}
	for _, r := range callRows(t, h.db) {
		if strings.Contains(r.Error, testAPIKey) {
			t.Errorf("llm_calls.error contains the API key: %q", r.Error)
		}
	}
	for _, a := range llmActions(t, h.log) {
		if strings.Contains(a.Reason, testAPIKey) {
			t.Errorf("action reason contains the API key: %q", a.Reason)
		}
	}
}

func TestBudgetErrorStillIsErrBudgetExceeded(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("loading zone: %v", err)
	}
	h := newHarness(t, time.Date(2026, 11, 16, 23, 30, 0, 0, ny))
	wh := settings.WorkingHours{Timezone: "America/New_York", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday}}
	if err := h.settings.Set(t.Context(), "working_hours", wh); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	if err := h.settings.Set(t.Context(), "llm_daily_budget_micros", 0); err != nil {
		t.Fatalf("setting budget: %v", err)
	}

	_, err = h.client.Complete(t.Context(), scoreRequest())

	if !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Errorf("error = %v, want ErrBudgetExceeded", err)
	}
	var wait interface{ RetryAt() time.Time }
	if !errors.As(err, &wait) {
		t.Fatalf("error %v has no RetryAt", err)
	}
	if want := time.Date(2026, 11, 17, 0, 0, 0, 0, ny); !wait.RetryAt().Equal(want) {
		t.Errorf("RetryAt = %v, want %v: the next local day, when the budget resets", wait.RetryAt(), want)
	}
}
