package web

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

// The branch that hands version 1's key to OpenRouter cannot be reached
// through a test request without calling OpenRouter itself, so the rule is
// tested here, where it is decided.
func TestKeptModelKeyGoesOnlyWhereItWasSavedFor(t *testing.T) {
	const local = "http://localhost:11434/v1"
	file := config.Secrets{OpenRouterAPIKey: "sk-or-file-key"}
	kept, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	if err := kept.Set("model_key", "sk-kept-key"); err != nil {
		t.Fatalf("setting the key: %v", err)
	}
	empty, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	cases := []struct {
		name, baseURL, saved string
		store                *secrets.Store
		want                 string
	}{
		{"kept key, saved address", local, local, kept, "sk-kept-key"},
		{"kept key, another address", "http://localhost:1234/v1", local, kept, ""},
		{"kept key for another address, OpenRouter typed", openRouterURL, local, kept, "sk-or-file-key"},
		{"no kept key, OpenRouter saved", openRouterURL, openRouterURL, empty, "sk-or-file-key"},
		{"no kept key, another provider saved", local, local, empty, ""},
		{"no store", openRouterURL, openRouterURL, nil, "sk-or-file-key"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := keptModelKey(c.baseURL, c.saved, c.store, file); got != c.want {
				t.Errorf("keptModelKey = %q, want %q", got, c.want)
			}
		})
	}
}
