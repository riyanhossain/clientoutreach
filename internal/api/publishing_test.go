package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

type publishingApp struct{ service *publish.Service }

func (a publishingApp) Publisher() *publish.Service { return a.service }

type publishingDocker struct {
	containers []docker.Container
	states     map[string]string
}

func (d *publishingDocker) List(context.Context) ([]docker.Container, error) {
	out := make([]docker.Container, len(d.containers))
	copy(out, d.containers)
	for i := range out {
		if state := d.states[out[i].Name]; state != "" {
			out[i].State = state
		}
	}
	return out, nil
}

func (d *publishingDocker) Start(_ context.Context, name string) error {
	d.states[name] = "running"
	return nil
}

func (d *publishingDocker) Stop(_ context.Context, name string) error {
	d.states[name] = "exited"
	return nil
}

func (d *publishingDocker) Restart(context.Context, string) error { return nil }

func TestPublishingOnOffAsToday(t *testing.T) {
	f := newFixture(t)
	agent := f.create("Example publishing agent")
	if err := f.svc(agent.ID).Settings.SetPublishNetworks(t.Context(), []string{"bluesky"}); err != nil {
		t.Fatalf("setting agent networks: %v", err)
	}
	dockerClient := &publishingDocker{
		containers: []docker.Container{{
			Name: "postiz", State: "exited",
			Labels: map[string]string{"outreach.group": "publishing", "com.docker.compose.service": "postiz"},
		}},
		states: map[string]string{},
	}
	service := publish.New(dockerClient, filepath.Join(t.TempDir(), "publishing"), "http://postiz:5000", "http://localhost:7809", nil, f.reg, f.clk)
	h := New(Deps{
		Agents: f.host, Host: f.host, Publishing: publishingApp{service}, Registry: f.reg,
		Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: f.clk,
	})

	rec := serveRequest(t, h, http.MethodGet, "/api/publishing", nil)
	var initial publishingJSON
	apitest.JSON(t, rec, &initial)
	if rec.Code != http.StatusOK || !initial.Installed || initial.On || len(initial.Containers) != 1 ||
		initial.AgentsPublishing != 1 || initial.AgentCount != 1 {
		t.Fatalf("GET /api/publishing = %d %+v, want installed and off with one service", rec.Code, initial)
	}

	rec = serveRequest(t, h, http.MethodPost, "/api/publishing/on", nil)
	var on publishingJSON
	apitest.JSON(t, rec, &on)
	if rec.Code != http.StatusOK || !on.On || on.Containers[0].State != "running" {
		t.Fatalf("POST /api/publishing/on = %d %+v, want running", rec.Code, on)
	}

	rec = serveRequest(t, h, http.MethodPost, "/api/publishing/off", nil)
	var off publishingJSON
	apitest.JSON(t, rec, &off)
	if rec.Code != http.StatusOK || off.On || off.Containers[0].State != "exited" {
		t.Fatalf("POST /api/publishing/off = %d %+v, want stopped", rec.Code, off)
	}
}

func TestPublishingNetworkCredentialsAreWriteOnly(t *testing.T) {
	f := newFixture(t)
	dockerClient := &publishingDocker{states: map[string]string{}}
	service := publish.New(dockerClient, filepath.Join(t.TempDir(), "publishing"), "http://postiz:5000", "http://localhost:7809", nil, f.reg, f.clk)
	h := New(Deps{
		Agents: f.host, Publishing: publishingApp{service}, Registry: f.reg,
		Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: f.clk,
	})
	input := map[string]string{"client_id": "example-client-id", "client_secret": "example-client-secret"}
	rec := serveRequest(t, h, http.MethodPost, "/api/publishing/networks/linkedin", input)
	if rec.Code != http.StatusNoContent || strings.Contains(rec.Body.String(), input["client_id"]) ||
		strings.Contains(rec.Body.String(), input["client_secret"]) {
		t.Fatalf("POST network settings = %d %q, want 204 without credentials", rec.Code, rec.Body)
	}
	rec = serveRequest(t, h, http.MethodGet, "/api/publishing", nil)
	if strings.Contains(rec.Body.String(), input["client_id"]) || strings.Contains(rec.Body.String(), input["client_secret"]) {
		t.Fatalf("GET publishing returned stored credentials: %s", rec.Body)
	}
	var got publishingJSON
	apitest.JSON(t, rec, &got)
	if len(got.Networks) != 2 || !got.Networks[1].Set {
		t.Errorf("GET networks = %+v, want LinkedIn marked as configured", got.Networks)
	}
}

func serveRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
