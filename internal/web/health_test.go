package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/web"
)

func TestHealthzAnswersForAnyHost(t *testing.T) {
	srv := httptest.NewServer(web.New(web.Deps{Version: "v1.2.3"}).Handler())
	t.Cleanup(srv.Close)
	for _, host := range []string{"", "bot-1:7878", "bot-1", "rebind.example:7801"} {
		t.Run("Host="+host, func(t *testing.T) {
			resp := getWithHost(t, srv, "/healthz", host)
			defer resp.Body.Close()
			var body struct {
				OK      bool   `json:"ok"`
				Version string `json:"version"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("decoding /healthz: %v", err)
			}
			if resp.StatusCode != http.StatusOK || !body.OK || body.Version != "v1.2.3" {
				t.Errorf("GET /healthz = %d %+v, want 200 {ok:true version:v1.2.3}", resp.StatusCode, body)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
		})
	}
}

func TestOnlyHealthzSkipsTheLoopbackHostRule(t *testing.T) {
	srv := httptest.NewServer(web.New(web.Deps{}).Handler())
	t.Cleanup(srv.Close)
	for _, path := range []string{"/", "/healthz/", "/healthzx", "/static/app.css"} {
		resp := getWithHost(t, srv, path, "bot-1:7878")
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s with Host bot-1 = %d, want %d", path, resp.StatusCode, http.StatusForbidden)
		}
	}
}

// getWithHost fetches path from srv; a non-empty host replaces the Host header.
func getWithHost(t *testing.T, srv *httptest.Server, path, host string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("building GET %s: %v", path, err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}
