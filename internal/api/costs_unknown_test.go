package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/llm"
)

// replyWithCost is a chat-completions reply; a nil cost leaves the field out,
// as a provider that does not report one does.
func replyWithCost(cost *float64) string {
	usage := map[string]any{"prompt_tokens": 120, "completion_tokens": 30}
	if cost != nil {
		usage["cost"] = *cost
	}
	b, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"score":7}`}}},
		"usage":   usage,
	})
	return string(b)
}

func TestCostsMarksCallsWithNoCost(t *testing.T) {
	a := buildCostsTestAgent(t, costsTestAgentA)
	svc := a.Services()
	cost := 0.00042
	replies := []string{replyWithCost(&cost), replyWithCost(nil)}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, replies[0])
		replies = replies[1:]
	}))
	t.Cleanup(provider.Close)
	for key, value := range map[string]any{"llm_base_url": provider.URL, "llm_models": map[string]string{"score": "example/score-model"}} {
		if err := svc.Settings.Set(t.Context(), key, value); err != nil {
			t.Fatalf("setting %s: %v", key, err)
		}
	}
	for i := range 2 {
		if _, err := svc.Model.Complete(t.Context(), llm.Request{Task: "score", PromptID: "score.fit", User: "Lead", JSON: true}); err != nil {
			t.Fatalf("model call %d: %v", i, err)
		}
	}

	rec := costsTestRequest(costsTestHandler(apitest.Agents{costsTestAgentA: a}), http.MethodGet,
		"/api/agents/"+costsTestAgentA+"/costs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET costs = %d: %s", rec.Code, rec.Body)
	}
	type row struct {
		Name             string `json:"name"`
		Calls            int    `json:"calls"`
		CostMicros       int64  `json:"cost_micros"`
		CostUnknownCalls int    `json:"cost_unknown_calls"`
	}
	var got struct {
		CostUnknownCalls int   `json:"cost_unknown_calls"`
		Tasks            []row `json:"tasks"`
		Models           []row `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding costs: %v", err)
	}

	want := row{Calls: 2, CostMicros: 420, CostUnknownCalls: 1}
	if got.CostUnknownCalls != 1 || len(got.Tasks) != 1 || len(got.Models) != 1 {
		t.Fatalf("costs = %+v, want 1 call of unknown cost in one task and one model", got)
	}
	for _, r := range []row{got.Tasks[0], got.Models[0]} {
		if r.Calls != want.Calls || r.CostMicros != want.CostMicros || r.CostUnknownCalls != want.CostUnknownCalls {
			t.Errorf("%s = %+v, want 2 calls costing 420 micros, 1 of unknown cost", r.Name, r)
		}
	}
}
