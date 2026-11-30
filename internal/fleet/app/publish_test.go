package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

func TestAppPublisherNotInstalledWithoutConfig(t *testing.T) {
	w := newWorld(t)
	a := w.newApp()

	st, err := a.Publisher().State(t.Context())
	if err != nil {
		t.Fatalf("Publisher().State: %v", err)
	}
	if st.Installed {
		t.Error("Installed = true when PostizUI and PublishingDir are unset, want false")
	}
	if got := a.Publisher().UIURL(); got != "" {
		t.Errorf("UIURL = %q, want empty", got)
	}
}

func TestAppPublisherControlsPublishingThroughDockerProxy(t *testing.T) {
	w := newWorld(t)
	// Serve the five publishing containers beside fleet and bots on the fake Docker engine.
	for _, name := range []string{
		"outreach-postiz-postgres",
		"outreach-postiz-redis",
		"outreach-temporal-postgresql",
		"outreach-temporal",
		"outreach-postiz",
	} {
		w.engine.set(name, "exited")
	}
	w.addrs["docker-proxy:2375"] = w.serve(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			w.engine.ServeHTTP(rw, r)
			return
		}
		w.engine.mu.Lock()
		type summary struct {
			Names  []string
			State  string
			Labels map[string]string
		}
		var out []summary
		for name, state := range w.engine.states {
			labels := map[string]string{"outreach.role": "fleet"}
			switch {
			case strings.HasPrefix(name, "bot-"):
				labels = map[string]string{"outreach.role": "bot", "outreach.slot": strings.TrimPrefix(name, "bot-")}
			case strings.HasPrefix(name, "outreach-"):
				labels = map[string]string{"outreach.role": "service", "outreach.group": "publishing"}
			}
			out = append(out, summary{Names: []string{"/" + name}, State: state, Labels: labels})
		}
		w.engine.mu.Unlock()
		_ = json.NewEncoder(rw).Encode(out)
	}))

	cfg := w.config()
	cfg.PostizUI = "http://postiz:5000"
	cfg.PublishingDir = t.TempDir()
	a, err := app.New(context.Background(), cfg, w.clk, w.client())
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })

	if got := a.Publisher().UIURL(); got != "http://postiz:5000" {
		t.Fatalf("UIURL = %q, want http://postiz:5000", got)
	}
	if err := a.Publisher().On(t.Context()); err != nil {
		t.Fatalf("Publisher().On: %v", err)
	}
	if err := a.Publisher().SetNetwork(t.Context(), publish.Network{
		Name:         "linkedin",
		ClientID:     "li-app-id",
		ClientSecret: "li-app-secret",
	}); err != nil {
		t.Fatalf("Publisher().SetNetwork: %v", err)
	}
	if err := a.Publisher().Off(t.Context()); err != nil {
		t.Fatalf("Publisher().Off: %v", err)
	}

	gotCalls := w.engine.controlCalls()
	wantCalls := []string{
		"start outreach-postiz-postgres",
		"start outreach-postiz-redis",
		"start outreach-temporal-postgresql",
		"start outreach-temporal",
		"start outreach-postiz",
		"restart outreach-postiz",
		"stop outreach-postiz",
		"stop outreach-temporal",
		"stop outreach-temporal-postgresql",
		"stop outreach-postiz-redis",
		"stop outreach-postiz-postgres",
	}
	if !slices.Equal(gotCalls, wantCalls) {
		t.Errorf("Docker calls =\n%v\nwant\n%v", gotCalls, wantCalls)
	}

	evs := w.events()
	wantEvs := []string{"publishing.started 0", "publishing.network_set 0", "publishing.stopped 0"}
	if !slices.Equal(evs, wantEvs) {
		t.Errorf("events = %v, want %v", evs, wantEvs)
	}
}
