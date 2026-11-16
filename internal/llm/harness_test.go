package llm_test

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

const (
	testAPIKey     = "sk-or-test-key-0123456789"
	scoreModel     = "example/score-model"
	serverDuration = 1500 * time.Millisecond
)

// fakeServer stands in for OpenRouter. It records each request and answers
// with the status and body set on it, advancing the fake clock so the client
// measures a known duration.
type fakeServer struct {
	t      *testing.T
	clock  *clock.Fake
	mu     sync.Mutex
	bodies []map[string]any
	auth   []string
	status int
	reply  string
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("reading request body: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		f.t.Errorf("request body is not JSON: %v", err)
	}
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	status, reply := f.status, f.reply
	f.mu.Unlock()

	f.clock.Advance(serverDuration)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply)
}

func (f *fakeServer) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies
}

func (f *fakeServer) answer(status int, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.reply = status, reply
}

// completion is an OpenRouter chat-completions reply with the given text,
// token counts and cost in US dollars.
func completion(text string, in, out int, costUSD float64) string {
	b, _ := json.Marshal(map[string]any{
		"id": "gen-1", "object": "chat.completion", "model": scoreModel,
		"choices": []any{map[string]any{
			"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": text},
		}},
		"usage": map[string]any{
			"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out, "cost": costUSD,
		},
	})
	return string(b)
}

type harness struct {
	db       *sql.DB
	clock    *clock.Fake
	settings *settings.Store
	log      *actionlog.Log
	secrets  *secrets.Store // empty: the key comes from the secrets file
	server   *fakeServer
	fakeURL  string       // the fake's own address, for a provider other than OpenRouter
	http     *http.Client // carries OpenRouter's address to the fake
	client   llm.Client   // built with testAPIKey as the secrets file's key
}

// toFake sends requests for OpenRouter to the fake server, so the default
// llm_base_url can be tested without reaching the network. Every other
// address is called as it is.
type toFake struct{ fake *url.URL }

func (t toFake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "openrouter.ai" {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = t.fake.Scheme, t.fake.Host
	}
	return http.DefaultTransport.RoundTrip(r)
}

func newHarness(t *testing.T, start time.Time) *harness {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(start)
	s := settings.New(db)
	if err := s.Set(t.Context(), "llm_models", map[string]string{"score": scoreModel}); err != nil {
		t.Fatalf("setting models: %v", err)
	}
	fs := &fakeServer{t: t, clock: clk, status: http.StatusOK, reply: completion(`{"score":7}`, 120, 30, 0.00042)}
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)
	fake, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parsing the fake's address: %v", err)
	}
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	h := &harness{db: db, clock: clk, settings: s, log: actionlog.New(db, clk), secrets: sec, server: fs,
		fakeURL: srv.URL, http: &http.Client{Transport: toFake{fake: fake}}}
	h.client = h.newClient(testAPIKey)
	return h
}

// newClient returns a client whose secrets file holds fileKey, which may be
// empty, and whose store is the harness's.
func (h *harness) newClient(fileKey string) llm.Client {
	return llm.NewOpenRouter(fileKey, h.db, h.settings, h.clock, h.log, llm.WithSecrets(h.secrets), llm.WithHTTPClient(h.http))
}

func scoreRequest() llm.Request {
	return llm.Request{
		Task: "score", PromptID: "score.fit", PromptVersion: 3,
		System: "You score leads.", User: "Lead: Example Dental, example.com",
		JSON: true, MaxTokens: 200, LeadID: 42,
	}
}

type callRow struct {
	Task, Model, PromptID, Status, Error string
	PromptVersion, InputTokens           int
	OutputTokens                         int
	CostMicros, DurationMs               int64
	LeadID                               sql.NullInt64
}

func callRows(t *testing.T, db *sql.DB) []callRow {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT task, model, prompt_id, prompt_version, input_tokens,
		output_tokens, cost_micros, duration_ms, lead_id, status, error FROM llm_calls ORDER BY id`)
	if err != nil {
		t.Fatalf("reading llm_calls: %v", err)
	}
	defer rows.Close()
	var out []callRow
	for rows.Next() {
		var r callRow
		if err := rows.Scan(&r.Task, &r.Model, &r.PromptID, &r.PromptVersion, &r.InputTokens,
			&r.OutputTokens, &r.CostMicros, &r.DurationMs, &r.LeadID, &r.Status, &r.Error); err != nil {
			t.Fatalf("scanning llm_calls: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading llm_calls: %v", err)
	}
	return out
}

func llmActions(t *testing.T, l *actionlog.Log) []actionlog.Entry {
	t.Helper()
	entries, err := l.List(t.Context(), actionlog.Filter{Types: []string{actionlog.LLMCall}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return entries
}

// assertLoggedAsError checks that the one call made was logged with status
// error and the given cost, and as a failed llm.call action.
func assertLoggedAsError(t *testing.T, h *harness, wantCostMicros int64) {
	t.Helper()
	rows := callRows(t, h.db)
	if len(rows) != 1 || rows[0].Status != "error" || rows[0].Error == "" || rows[0].CostMicros != wantCostMicros {
		t.Errorf("llm_calls = %+v, want one error row with a message and cost %d", rows, wantCostMicros)
	}
	if a := llmActions(t, h.log); len(a) != 1 || a[0].Result != actionlog.ResultFailed || a[0].Reason == "" {
		t.Errorf("actions = %+v, want one failed llm.call with a reason", a)
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
