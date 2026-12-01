package web_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// noRedirects is c showing each answer as it comes, without following it.
func noRedirects(c *http.Client) *http.Client {
	n := *c
	n.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &n
}

// send sends method to rawURL from origin and returns the answer, body read.
func send(t *testing.T, c *http.Client, method, rawURL, origin string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, rawURL, nil)
	if err != nil {
		t.Fatalf("building %s %s: %v", method, rawURL, err)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s %s: %v", method, rawURL, err)
	}
	return resp, string(body)
}

const fleetPage = "http://127.0.0.1:7878"

// clickOpen clicks "Open the publisher" in the owner's browser and returns
// the handoff address the fleet sends it to.
func clickOpen(t *testing.T, owner *http.Client) string {
	t.Helper()
	resp, body := send(t, owner, http.MethodPost, fleetPage+"/publishing/open", fleetPage)
	to := resp.Header.Get("Location")
	u, err := url.Parse(to)
	if resp.StatusCode != http.StatusSeeOther || err != nil || u.Scheme != "http" || u.Host != "localhost:7809" ||
		u.Path != "/owner-handoff" || len(u.Query().Get("t")) < 26 || strings.Contains(to, fleetKey) {
		t.Fatalf("Open the publisher: status %d, Location %q, body %q, want 303 to a one-time handoff on localhost:7809", resp.StatusCode, to, body)
	}
	return to
}

func TestHandoffTokenSetsTheCookieOnceThenExpires(t *testing.T) {
	p := newPublishing(t, true)
	owner := noRedirects(p.owner(t))
	// A browser that has nothing for localhost yet, as the owner's has not.
	arrive := func(to string) (*http.Response, string) {
		return send(t, noRedirects(machine{fleet: p.fleet}.browser(t)), http.MethodGet, to, "")
	}
	gate, _ := send(t, noRedirects(machine{fleet: p.fleet}.browser(t)), http.MethodGet, fleetPage+"/?key="+fleetKey, "")
	if len(gate.Cookies()) != 1 {
		t.Fatalf("the owner's link set %v, want one cookie", gate.Cookies())
	}
	lifetime := gate.Cookies()[0].MaxAge

	to := clickOpen(t, owner)
	resp, page := arrive(to)
	// Go's cookie jar ignores SameSite, so the answer's shape is the proof.
	cs := resp.Cookies()
	if resp.StatusCode != http.StatusOK || len(cs) != 1 {
		t.Fatalf("the handoff: status %d, cookies %v, want 200 and the owner cookie", resp.StatusCode, cs)
	}
	if c := cs[0]; c.Name != dashboard.OwnerCookie || c.Value != fleetKey || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
		c.Path != "/" || c.Domain != "" || c.MaxAge != lifetime {
		t.Errorf("the handoff set %+v, want the fleet's key, HttpOnly, SameSite=Strict, Path=/, host-only, MaxAge %d", c, lifetime)
	}
	// The page continues from localhost:7809 itself, so the next request is
	// same-site and carries the Strict cookie; no Referer takes the token on.
	if got := continueTarget(t, page); got != "/" || resp.Header.Get("Referrer-Policy") != "no-referrer" ||
		resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("the handoff page continues to %q with headers %v, want / with no-referrer, no-store and DENY", got, resp.Header)
	}
	if token := strings.TrimPrefix(to, "http://localhost:7809/owner-handoff?t="); strings.Contains(page, token) || strings.Contains(page, fleetKey) {
		t.Errorf("the handoff page shows the token or the key:\n%s", page)
	}
	if resp, _ := arrive(to); resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) > 0 {
		t.Errorf("a token used twice: status %d, cookies %v, want 403 and nothing set", resp.StatusCode, resp.Cookies())
	}

	inTime, late := clickOpen(t, owner), clickOpen(t, owner)
	p.clock.Advance(59 * time.Second)
	if resp, _ := arrive(inTime); resp.StatusCode != http.StatusOK {
		t.Errorf("a token used after 59 s: status %d, want 200", resp.StatusCode)
	}
	p.clock.Advance(time.Second)
	for name, to := range map[string]string{
		"after 60 s":    late,
		"unknown":       "http://localhost:7809/owner-handoff?t=not-a-token-the-fleet-made",
		"with no token": "http://localhost:7809/owner-handoff",
	} {
		if resp, _ := arrive(to); resp.StatusCode != http.StatusForbidden || len(resp.Cookies()) > 0 {
			t.Errorf("a token %s: status %d, cookies %v, want 403 and nothing set", name, resp.StatusCode, resp.Cookies())
		}
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Errorf("Postiz received %v during the handoff", reqs)
	}
}

func TestOpenThePublisherNeedsTheKeyAndAPost(t *testing.T) {
	p := newPublishing(t, true)
	b := p.owner(t)
	owner := noRedirects(b)
	stranger := noRedirects(machine{fleet: p.fleet}.browser(t))
	tests := []struct {
		name           string
		c              *http.Client
		method, origin string
		want           int
	}{
		{"no key", stranger, http.MethodPost, fleetPage, http.StatusForbidden},
		{"a GET", owner, http.MethodGet, "", http.StatusMethodNotAllowed},
		{"a bot's page", owner, http.MethodPost, "http://127.0.0.1:7801", http.StatusForbidden},
		{"another site", owner, http.MethodPost, "http://outreach.example", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := send(t, tt.c, tt.method, fleetPage+"/publishing/open", tt.origin)
			if resp.StatusCode != tt.want || resp.Header.Get("Location") != "" {
				t.Errorf("status %d, Location %q, body %q, want %d and no handoff", resp.StatusCode, resp.Header.Get("Location"), body, tt.want)
			}
		})
	}

	clickOpen(t, owner)
	if code, page := submit(t, b, "/publishing/on", nil); code != http.StatusOK ||
		strings.Count(page, `action="/publishing/open"`) != 2 || strings.Contains(page, "127.0.0.1:7809") {
		t.Errorf("the Publishing screen: status %d, want both Open the publisher buttons posting to /publishing/open; page:\n%s", code, page)
	}
}
