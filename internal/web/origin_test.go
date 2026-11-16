package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/web"
)

func TestPostWithoutMatchingOriginIsForbidden(t *testing.T) {
	f := newFixture(t)
	port := mustURL(t, f.srv.URL).Port()
	cases := []struct {
		name   string
		header http.Header
		host   string
	}{
		{name: "no Origin or Referer", header: http.Header{}},
		{name: "another site's Origin", header: http.Header{"Origin": {"http://evil.example"}}},
		{name: "same host, other port", header: http.Header{"Origin": {"http://127.0.0.1:1"}}},
		{name: "opaque Origin", header: http.Header{"Origin": {"null"}}},
		{name: "another site's Referer", header: http.Header{"Referer": {"http://evil.example/system"}}},
		{name: "Origin wins over a matching Referer", header: http.Header{"Origin": {"http://evil.example"}, "Referer": {f.srv.URL + "/system"}}},
		{
			name:   "a non-loopback Host, as after DNS rebinding",
			header: http.Header{"Origin": {"http://rebind.example:" + port}},
			host:   "rebind.example:" + port,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := f.post(t, "/pause", c.header, c.host)
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
			}
			if f.paused(t) {
				t.Error("a forbidden POST paused the bot")
			}
		})
	}
}

func TestPostWithMatchingOriginOrRefererIsAllowed(t *testing.T) {
	f := newFixture(t)
	for name, header := range map[string]http.Header{
		"Origin":  {"Origin": {f.srv.URL}},
		"Referer": {"Referer": {f.srv.URL + "/system"}},
	} {
		t.Run(name, func(t *testing.T) {
			resp := f.post(t, "/resume", header, "")
			if resp.StatusCode != http.StatusSeeOther {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusSeeOther)
			}
		})
	}
}

// A page on another domain that re-resolves to 127.0.0.1 (DNS rebinding)
// reaches the server with its own name as Host; it must not read any page.
func TestRequestForNonLoopbackHostIsForbidden(t *testing.T) {
	f := newFixture(t)
	port := mustURL(t, f.srv.URL).Port()
	for _, path := range []string{"/system", "/costs", "/static/app.css"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL+path, nil)
		if err != nil {
			t.Fatalf("building GET %s: %v", path, err)
		}
		req.Host = "rebind.example:" + port
		resp, err := f.srv.Client().Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s with Host rebind.example = %d, want %d", path, resp.StatusCode, http.StatusForbidden)
		}
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parsing %q: %v", raw, err)
	}
	return u
}

// Only /fleet/v1/ and /healthz answer for any Host; a path that merely looks
// like them keeps the loopback-host rule.
func TestHostRuleExemptsOnlyFleetPrefixAndHealth(t *testing.T) {
	f := newFleetFixture(t)
	for _, path := range []string{"/fleet/v1", "/fleet/v2/summary", "/fleetv1/summary", "/settings"} {
		resp := f.fleetCall(t, http.MethodGet, path, "Bearer "+fleetToken, "bot-1:7878", "")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s for Host bot-1:7878: status %d, want 403", path, resp.StatusCode)
		}
	}
	if resp := f.fleetCall(t, http.MethodGet, "/healthz", "", "bot-1:7878", ""); resp.StatusCode != http.StatusOK {
		t.Errorf("GET /healthz for Host bot-1:7878: status %d, want 200", resp.StatusCode)
	}
}

// The fleet's screens sit behind the same gate (architecture-fleet invariant 14).
func TestGateAppliesTheDashboardRuleToAnyHandler(t *testing.T) {
	srv := httptest.NewServer(web.Gate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	t.Cleanup(srv.Close)
	cases := []struct {
		name   string
		origin string
		want   int
	}{
		{name: "same origin", origin: srv.URL, want: http.StatusNoContent},
		{name: "another site", origin: "http://evil.example", want: http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/bots", nil)
			if err != nil {
				t.Fatalf("building POST: %v", err)
			}
			req.Header.Set("Origin", c.origin)
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != c.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, c.want)
			}
		})
	}
}
