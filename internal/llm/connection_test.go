package llm_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/llm"
)

// storeKey is the key the owner typed on screen, kept in the secrets store.
const storeKey = "sk-or-store-key-9876543210"

var monday = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

func (h *harness) setStoreKey(t *testing.T, key string) {
	t.Helper()
	if err := h.secrets.Set("model_key", key); err != nil {
		t.Fatalf("setting the model key: %v", err)
	}
}

func (h *harness) complete(t *testing.T, c llm.Client) {
	t.Helper()
	if _, err := c.Complete(t.Context(), scoreRequest()); err != nil {
		t.Fatalf("Complete: %v", err)
	}
}

func (h *harness) authHeaders() []string {
	h.server.mu.Lock()
	defer h.server.mu.Unlock()
	return append([]string(nil), h.server.auth...)
}

func TestStoreValueWinsOverSecretsFile(t *testing.T) {
	h := newHarness(t, monday)
	h.setStoreKey(t, storeKey)

	h.complete(t, h.client)

	if got := h.authHeaders(); len(got) != 1 || got[0] != "Bearer "+storeKey {
		t.Errorf("Authorization = %q, want the store's key over the secrets file's", got)
	}
}

func TestFallsBackToSecretsFile(t *testing.T) {
	h := newHarness(t, monday) // the store is empty

	h.complete(t, h.client)

	if got := h.authHeaders(); len(got) != 1 || got[0] != "Bearer "+testAPIKey {
		t.Errorf("Authorization = %q, want the secrets file's key", got)
	}
}

func TestReplacedKeyIsUsedOnNextCallWithoutRestart(t *testing.T) {
	h := newHarness(t, monday)
	h.setStoreKey(t, "sk-or-first-key")
	h.complete(t, h.client)

	h.setStoreKey(t, storeKey)
	h.complete(t, h.client)

	got := h.authHeaders()
	if len(got) != 2 || got[0] != "Bearer sk-or-first-key" || got[1] != "Bearer "+storeKey {
		t.Errorf("Authorization headers = %q, want the first key then the replacement on the same client", got)
	}
}

func TestCustomBaseURLIsCalled(t *testing.T) {
	h := newHarness(t, monday)
	other := &fakeServer{t: t, clock: h.clock, status: http.StatusOK, reply: completion(`{"score":3}`, 10, 5, 0.0001)}
	srv := httptest.NewServer(other)
	t.Cleanup(srv.Close)
	if err := h.settings.Set(t.Context(), "llm_base_url", srv.URL+"/"); err != nil {
		t.Fatalf("setting base url: %v", err)
	}

	h.complete(t, h.client)

	if n := len(other.requests()); n != 1 {
		t.Errorf("the provider at llm_base_url saw %d requests, want 1", n)
	}
	if n := len(h.server.requests()); n != 0 {
		t.Errorf("the old provider saw %d requests, want 0", n)
	}
}

func TestLocalProviderSendsNoAuthorizationHeader(t *testing.T) {
	h := newHarness(t, monday)
	if err := h.settings.Set(t.Context(), "llm_base_url", h.fakeURL); err != nil {
		t.Fatalf("setting base url: %v", err)
	}

	h.complete(t, h.newClient("")) // no key in the file or the store

	if got := h.authHeaders(); len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization = %q, want no header without a key", got)
	}
}

func TestSecretsFileKeyIsSentOnlyToOpenRouter(t *testing.T) {
	h := newHarness(t, monday) // the file holds testAPIKey, an OpenRouter key
	if err := h.settings.Set(t.Context(), "llm_base_url", h.fakeURL); err != nil {
		t.Fatalf("setting base url: %v", err)
	}

	h.complete(t, h.client)

	if got := h.authHeaders(); len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization = %q, want the OpenRouter key kept from another provider", got)
	}
}

func TestStoreKeyNeverAppearsInLogsOrErrors(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	h := newHarness(t, monday)
	h.setStoreKey(t, storeKey)
	h.server.answer(http.StatusUnauthorized, `{"error":{"code":401,"message":"bad key `+storeKey+`"}}`)

	_, err := h.client.Complete(t.Context(), scoreRequest())

	if err == nil || strings.Contains(err.Error(), storeKey) {
		t.Errorf("error = %v, want one without the key", err)
	}
	if strings.Contains(logs.String(), storeKey) {
		t.Errorf("slog output contains the key: %s", logs.String())
	}
	for _, r := range callRows(t, h.db) {
		if strings.Contains(r.Error, storeKey) {
			t.Errorf("llm_calls.error contains the key: %q", r.Error)
		}
	}
	for _, a := range llmActions(t, h.log) {
		if strings.Contains(a.Reason, storeKey) {
			t.Errorf("action reason contains the key: %q", a.Reason)
		}
	}
}

func TestProbeAsksOneTinyQuestionAndLogsNothing(t *testing.T) {
	h := newHarness(t, monday)

	status, err := llm.Probe(t.Context(), h.fakeURL, storeKey, "example/draft-model")

	if err != nil || status != http.StatusOK {
		t.Fatalf("Probe = %d, %v; want 200, nil", status, err)
	}
	reqs := h.server.requests()
	if len(reqs) != 1 || reqs[0]["model"] != "example/draft-model" {
		t.Fatalf("requests = %v, want one for the probed model", reqs)
	}
	if limit, _ := reqs[0]["max_tokens"].(float64); limit <= 0 || limit > 16 {
		t.Errorf("max_tokens = %v, want a tiny positive limit", reqs[0]["max_tokens"])
	}
	if got := h.authHeaders(); got[0] != "Bearer "+storeKey {
		t.Errorf("Authorization = %q, want the probed key", got[0])
	}
	if rows := callRows(t, h.db); len(rows) != 0 {
		t.Errorf("llm_calls = %+v, want none: a test is not a task", rows)
	}
}

func TestProbeWithoutKeySendsNoAuthorizationHeader(t *testing.T) {
	h := newHarness(t, monday)

	if _, err := llm.Probe(t.Context(), h.fakeURL, "", "example/local-model"); err != nil {
		t.Fatalf("Probe: %v", err)
	}

	if got := h.authHeaders(); len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization = %q, want no header without a key", got)
	}
}

func TestProbeReturnsTheProvidersRefusal(t *testing.T) {
	h := newHarness(t, monday)
	h.server.answer(http.StatusUnauthorized, `{"error":{"code":401,"message":"No auth credentials found"}}`)

	status, err := llm.Probe(t.Context(), h.fakeURL, storeKey, scoreModel)

	if err != nil || status != http.StatusUnauthorized {
		t.Errorf("Probe = %d, %v; want 401, nil", status, err)
	}
}

func TestProbeFollowsNoRedirect(t *testing.T) {
	h := newHarness(t, monday)
	redirect := httptest.NewServer(http.RedirectHandler(h.fakeURL+"/chat/completions", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)

	status, err := llm.Probe(t.Context(), redirect.URL, storeKey, scoreModel)

	if err != nil || status != http.StatusTemporaryRedirect {
		t.Errorf("Probe = %d, %v; want the redirect itself, not followed", status, err)
	}
	if n := len(h.server.requests()); n != 0 {
		t.Errorf("the redirect's target saw %d requests, want 0", n)
	}
}

func TestProbeOfAnUnreachableProviderIsAnErrorWithoutTheKey(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()

	_, err := llm.Probe(t.Context(), base, storeKey, scoreModel)

	if err == nil {
		t.Fatal("Probe of a closed server succeeded, want an error")
	}
	if strings.Contains(err.Error(), storeKey) {
		t.Errorf("error %q carries the key", err)
	}
}

// keptProber is the client's test with the key it keeps.
type keptProber interface {
	ProbeKept(ctx context.Context, baseURL, model string) (status int, err error)
}

func (h *harness) probeKept(t *testing.T, baseURL string) {
	t.Helper()
	p, ok := h.client.(keptProber)
	if !ok {
		t.Fatal("the client has no ProbeKept")
	}
	if status, err := p.ProbeKept(t.Context(), baseURL, scoreModel); err != nil || status != http.StatusOK {
		t.Fatalf("ProbeKept = %d, %v; want 200, nil", status, err)
	}
}

func TestProbeKeptSendsTheStoreKeyToTheSavedAddress(t *testing.T) {
	h := newHarness(t, monday)
	h.setStoreKey(t, storeKey)
	if err := h.settings.Set(t.Context(), "llm_base_url", h.fakeURL); err != nil {
		t.Fatalf("setting base url: %v", err)
	}

	h.probeKept(t, h.fakeURL)

	if got := h.authHeaders(); len(got) != 1 || got[0] != "Bearer "+storeKey {
		t.Errorf("Authorization = %q, want the key kept for the saved address", got)
	}
	if rows := callRows(t, h.db); len(rows) != 0 {
		t.Errorf("llm_calls = %+v, want none: a test is not a task", rows)
	}
}

func TestProbeKeptSendsTheFileKeyOnlyToOpenRouter(t *testing.T) {
	h := newHarness(t, monday) // the store is empty; the file holds testAPIKey

	h.probeKept(t, "https://openrouter.ai/api/v1")

	if got := h.authHeaders(); len(got) != 1 || got[0] != "Bearer "+testAPIKey {
		t.Errorf("Authorization = %q, want the secrets file's OpenRouter key", got)
	}
}

func TestProbeKeptSendsNoKeyToAnyOtherAddress(t *testing.T) {
	h := newHarness(t, monday) // OpenRouter is saved; the file holds testAPIKey
	h.setStoreKey(t, storeKey)

	h.probeKept(t, h.fakeURL)

	if got := h.authHeaders(); len(got) != 1 || got[0] != "" {
		t.Errorf("Authorization = %q, want no kept key sent to an address it was not saved for", got)
	}
}

func TestProbeKeptFollowsNoRedirect(t *testing.T) {
	h := newHarness(t, monday)
	redirect := httptest.NewServer(http.RedirectHandler(h.fakeURL+"/chat/completions", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)

	status, err := h.client.(keptProber).ProbeKept(t.Context(), redirect.URL, scoreModel)

	if err != nil || status != http.StatusTemporaryRedirect || len(h.server.requests()) != 0 {
		t.Errorf("ProbeKept = %d, %v with %d requests at the target; want the redirect itself, not followed",
			status, err, len(h.server.requests()))
	}
}
