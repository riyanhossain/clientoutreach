package web_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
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
	srv := httptest.NewServer(web.Gate("", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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

// ownerKey stands in for a service's owner key.
const ownerKey = "test-owner-key-for-the-gate"

// gated serves a screen behind web.Gate with key.
func gated(t *testing.T, key string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(web.Gate(key, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "the screen")
	})))
	t.Cleanup(srv.Close)
	return srv
}

func newRequest(t *testing.T, srv *httptest.Server, method, path string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("building %s %s: %v", method, path, err)
	}
	return req
}

// do sends req without following a redirect and returns the answer and its body.
func do(t *testing.T, srv *httptest.Server, req *http.Request) (*http.Response, string) {
	t.Helper()
	client := *srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s %s: %v", req.Method, req.URL, err)
	}
	return resp, string(body)
}

// A standalone instance, as in version 1, has no key: the gate keeps only its
// loopback and same-origin rules, and a key in the address means nothing.
func TestGateWithoutKeyBehavesAsBefore(t *testing.T) {
	srv := gated(t, "")
	port := mustURL(t, srv.URL).Port()
	tests := []struct {
		name, method, path, host, origin string
		want                             int
	}{
		{"a screen", http.MethodGet, "/system", "", "", http.StatusOK},
		{"a screen with a key in its address", http.MethodGet, "/system?key=" + ownerKey, "", "", http.StatusOK},
		{"a non-loopback Host", http.MethodGet, "/system", "rebind.example:" + port, "", http.StatusForbidden},
		{"health for any Host", http.MethodGet, "/healthz", "bot-1:7878", "", http.StatusOK},
		{"a change from this dashboard", http.MethodPost, "/pause", "", srv.URL, http.StatusOK},
		{"a change from another site", http.MethodPost, "/pause", "", "http://evil.example", http.StatusForbidden},
		{"a change from nowhere", http.MethodPost, "/pause", "", "", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newRequest(t, srv, tt.method, tt.path)
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			resp, _ := do(t, srv, req)
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			if c := resp.Header.Values("Set-Cookie"); len(c) > 0 {
				t.Errorf("the gate set cookies %q with no key", c)
			}
		})
	}
}

func TestGateRefusesARequestWithoutTheKey(t *testing.T) {
	srv := gated(t, ownerKey)
	port := mustURL(t, srv.URL).Port()
	owner := web.OwnerCookie + "=" + ownerKey
	tests := []struct {
		name, method, path, host, origin, cookie string
		want                                     int
	}{
		{"no cookie", http.MethodGet, "/", "", "", "", http.StatusForbidden},
		{"a wrong key", http.MethodGet, "/", "", "", web.OwnerCookie + "=" + strings.Repeat("0", 64), http.StatusForbidden},
		{"the key's first half", http.MethodGet, "/", "", "", web.OwnerCookie + "=" + ownerKey[:len(ownerKey)/2], http.StatusForbidden},
		{"the key under another name", http.MethodGet, "/", "", "", "other=" + ownerKey, http.StatusForbidden},
		{"a change from this dashboard without the key", http.MethodPost, "/pause", "", srv.URL, "", http.StatusForbidden},
		{"the key with a non-loopback Host", http.MethodGet, "/", "rebind.example:" + port, "", owner, http.StatusForbidden},
		{"the key on a change from another site", http.MethodPost, "/pause", "", "http://evil.example", owner, http.StatusForbidden},
		{"the key", http.MethodGet, "/", "", "", owner, http.StatusOK},
		{"the key on a change from this dashboard", http.MethodPost, "/pause", "", srv.URL, owner, http.StatusOK},
		{"the key beside a planted cookie of the same name", http.MethodGet, "/", "", "", web.OwnerCookie + "=planted; " + owner, http.StatusOK},
		{"health without the key", http.MethodGet, "/healthz", "", "", "", http.StatusOK},
		{"the fleet API without the key", http.MethodGet, "/fleet/v1/summary", "", "", "", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newRequest(t, srv, tt.method, tt.path)
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.cookie != "" {
				req.Header.Set("Cookie", tt.cookie)
			}
			resp, body := do(t, srv, req)
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d; body %q", resp.StatusCode, tt.want, body)
			}
			if strings.Contains(body, ownerKey) {
				t.Errorf("the answer shows the key: %q", body)
			}
		})
	}
}

// Without the key the page says, in plain words, how to open the screens
// again: no container names, file paths or commands.
func TestPageWithoutTheKeySaysHowToOpenItAgain(t *testing.T) {
	srv := gated(t, ownerKey)
	resp, body := do(t, srv, newRequest(t, srv, http.MethodGet, "/"))
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
	if !strings.Contains(body, "link") || !strings.Contains(body, "install guide") {
		t.Errorf("body = %q, want the way back through the owner's link and the install guide", body)
	}
	for _, word := range []string{"bot-", "fleet-", "docker", "container", "/", ".sh", ".env", "sh "} {
		if strings.Contains(strings.ToLower(body), word) {
			t.Errorf("body = %q, which mentions %q", body, word)
		}
	}
}

func TestGateExchangesTheLinkKeyAndRedirectsWithoutIt(t *testing.T) {
	srv := gated(t, ownerKey)

	resp, body := do(t, srv, newRequest(t, srv, http.MethodGet, "/bots/2?range=week&key="+ownerKey))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusSeeOther)
	}
	if got := resp.Header.Get("Location"); got != "/bots/2?range=week" {
		t.Errorf("Location = %q, want the same page without the key", got)
	}
	if strings.Contains(body, ownerKey) {
		t.Errorf("the redirect's body shows the key: %q", body)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v, want the owner's one", cookies)
	}
	c := cookies[0]
	if c.Name != web.OwnerCookie || c.Value != ownerKey || c.Path != "/" || !c.HttpOnly ||
		c.SameSite != http.SameSiteStrictMode || c.MaxAge <= 0 {
		t.Errorf("cookie = %+v, want %s holding the key, Path=/, HttpOnly, SameSite=Strict and a lifetime", c, web.OwnerCookie)
	}

	// A browser that follows the link lands on the page, with no key in its address.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar}
	page, err := browser.Get(srv.URL + "/system?key=" + ownerKey)
	if err != nil {
		t.Fatalf("opening the link: %v", err)
	}
	page.Body.Close()
	if page.StatusCode != http.StatusOK || page.Request.URL.RawQuery != "" || page.Request.URL.Path != "/system" {
		t.Errorf("the link ended at %s with status %d, want /system with no key and 200", page.Request.URL, page.StatusCode)
	}
}

func TestGateHonoursTheLinkKeyOnlyWhenItIsRightAndOnAGet(t *testing.T) {
	srv := gated(t, ownerKey)
	tests := []struct {
		name, method, path, wantLocation string
		want                             int
	}{
		{"a wrong key is dropped from the address", http.MethodGet, "/?key=wrong", "/", http.StatusSeeOther},
		{"a POST", http.MethodPost, "/pause?key=" + ownerKey, "", http.StatusForbidden},
		{"a path that would leave the server", http.MethodGet, "//evil.example/?key=" + ownerKey, "/evil.example/", http.StatusSeeOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := newRequest(t, srv, tt.method, tt.path)
			req.Header.Set("Origin", srv.URL)
			resp, _ := do(t, srv, req)
			if resp.StatusCode != tt.want || resp.Header.Get("Location") != tt.wantLocation {
				t.Errorf("answer = %d to %q, want %d to %q", resp.StatusCode, resp.Header.Get("Location"), tt.want, tt.wantLocation)
			}
			if tt.name != "a path that would leave the server" && len(resp.Cookies()) > 0 {
				t.Errorf("the gate set %v", resp.Cookies())
			}
		})
	}
}

// No screen is ever framed: a bot's page is same-site with the fleet's, so
// framing is the one way left to trick the owner into a click.
func TestGateForbidsFramingEveryScreen(t *testing.T) {
	for _, key := range []string{"", ownerKey} {
		srv := gated(t, key)
		for _, path := range []string{"/", "/?key=" + ownerKey} {
			resp, _ := do(t, srv, newRequest(t, srv, http.MethodGet, path))
			if resp.Header.Get("X-Frame-Options") != "DENY" ||
				resp.Header.Get("Content-Security-Policy") != "frame-ancestors 'none'" {
				t.Errorf("key set %v, GET %s (status %d): X-Frame-Options %q, Content-Security-Policy %q",
					key != "", path, resp.StatusCode, resp.Header.Get("X-Frame-Options"), resp.Header.Get("Content-Security-Policy"))
			}
		}
	}
}

// An instance given OUTREACH_OWNER_KEY puts every screen behind it.
func TestDashboardNeedsTheOwnerKeyWhenOneIsSet(t *testing.T) {
	srv := httptest.NewServer(web.New(web.Deps{OwnerKey: ownerKey, Version: "test"}).Handler())
	t.Cleanup(srv.Close)
	if resp, _ := do(t, srv, newRequest(t, srv, http.MethodGet, "/system")); resp.StatusCode != http.StatusForbidden {
		t.Errorf("GET /system without the key: status %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
	if resp, _ := do(t, srv, newRequest(t, srv, http.MethodGet, "/healthz")); resp.StatusCode != http.StatusOK {
		t.Errorf("GET /healthz without the key: status %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

// A websocket is a change (architecture-fleet §16.6): any page open in the
// owner's browser can open one, and a same-site page sends the owner's cookie.
func TestCrossOriginWebsocketIsRefused(t *testing.T) {
	srv := httptest.NewServer(web.New(web.Deps{OwnerKey: ownerKey, Version: "test"}).Handler())
	t.Cleanup(srv.Close)
	for _, origin := range []string{"http://evil.example", "http://127.0.0.1:1", ""} {
		req := newRequest(t, srv, http.MethodGet, "/no-such-screen")
		req.AddCookie(&http.Cookie{Name: web.OwnerCookie, Value: ownerKey})
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Origin", origin)
		if resp, _ := do(t, srv, req); resp.StatusCode != http.StatusForbidden {
			t.Errorf("a websocket from Origin %q: status %d, want %d", origin, resp.StatusCode, http.StatusForbidden)
		}
		req.Header.Set("Origin", srv.URL)
		if resp, _ := do(t, srv, req); resp.StatusCode != http.StatusNotFound {
			t.Errorf("a websocket from the dashboard: status %d, want the screen's own %d", resp.StatusCode, http.StatusNotFound)
		}
	}
}
