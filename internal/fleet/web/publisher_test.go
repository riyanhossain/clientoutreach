package web_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

const publisherURL = "http://localhost:7809"

func TestPublisherPortNeedsTheOwnerKey(t *testing.T) {
	p := newPublishing(t, true)
	tests := []struct{ name, path, cookie string }{
		{"no key", "/", ""},
		{"a bot's key", "/launches", dashboard.OwnerCookie + "=" + botKey(1)},
		{"a wrong key", "/api/user/self", dashboard.OwnerCookie + "=not-the-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			if tt.cookie != "" {
				header.Set("Cookie", tt.cookie)
			}
			if code, body := open(t, machine{fleet: p.fleet}.browser(t), http.MethodGet, publisherURL+tt.path, "", header); code != http.StatusForbidden {
				t.Errorf("status %d, want %d; body %q", code, http.StatusForbidden, body)
			}
		})
	}
	// /healthz and /fleet/v1/ skip web.Gate, so the fleet answers them itself.
	b := machine{fleet: p.fleet}.browser(t)
	if code, _ := open(t, b, http.MethodGet, publisherURL+"/fleet/v1/summary", "", nil); code != http.StatusNotFound {
		t.Errorf("GET /fleet/v1/summary on the publisher's port: status %d, want %d", code, http.StatusNotFound)
	}
	if code, body := open(t, b, http.MethodGet, publisherURL+"/healthz", "", nil); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Errorf("GET /healthz on the publisher's port: status %d, body %q", code, body)
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Fatalf("Postiz received %v without the owner's key", reqs)
	}

	if code, body := open(t, p.owner(t), http.MethodGet, publisherURL+"/launches", "", nil); code != http.StatusOK || body != "postiz screen" {
		t.Errorf("the owner's browser: status %d, body %q, want Postiz's screen", code, body)
	}
}

func TestOwnerCookieNeverReachesPostiz(t *testing.T) {
	p := newPublishing(t, true)
	b := p.owner(t)

	open(t, b, http.MethodGet, publisherURL+"/", "", nil)
	open(t, b, http.MethodPost, publisherURL+"/api/posts", publisherURL, nil)
	// However the browser orders them, only the owner cookie is removed.
	direct := machine{fleet: p.fleet}.browser(t)
	direct.Jar = nil
	open(t, direct, http.MethodGet, publisherURL+"/launches", "", http.Header{"Cookie": {
		"i18next=en; " + dashboard.OwnerCookie + "=" + fleetKey + ";auth=postiz-session"}})

	cookies, hosts, origins, _ := p.postiz.seen()
	want := []string{"", "auth=postiz-session", "i18next=en; auth=postiz-session"}
	if !slices.Equal(cookies, want) {
		t.Errorf("Postiz received Cookie headers %q, want %q", cookies, want)
	}
	if !slices.Equal(hosts, []string{"localhost:7809", "localhost:7809", "localhost:7809"}) || origins[1] != publisherURL {
		t.Errorf("Postiz saw Host %v and Origin %v, want the browser's own", hosts, origins)
	}

	// Postiz's session lives on its own host, where no bot's page is served.
	held := func(host string) map[string]string {
		m := map[string]string{}
		for _, c := range b.Jar.Cookies(&url.URL{Scheme: "http", Host: host}) {
			m[c.Name] = c.Value
		}
		return m
	}
	if got := held("localhost"); len(got) != 2 || got[dashboard.OwnerCookie] != fleetKey || got["auth"] != "postiz-session" {
		t.Errorf("the browser holds %v on localhost, want the fleet's key and Postiz's own session", got)
	}
	if got := held("127.0.0.1"); len(got) != 1 || got[dashboard.OwnerCookie] != fleetKey {
		t.Errorf("the browser holds %v on 127.0.0.1, want only the fleet's key", got)
	}
}

func TestBotAddressRefusedOnPublisherPort(t *testing.T) {
	p := newPublishing(t, true)
	p.app.bot = netip.MustParseAddr("172.21.0.3")
	h := web.New(p.app, clock.NewFake(now), web.Keys{Fleet: fleetKey}, nil)
	for _, path := range []string{"/", "/healthz", "/fleet/v1/summary", "/integrations/social/mastodon?code=c&state=s"} {
		req := httptest.NewRequest(http.MethodGet, publisherURL+path, nil)
		req.RemoteAddr = "172.21.0.3:40000"
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.AddCookie(&http.Cookie{Name: dashboard.OwnerCookie, Value: fleetKey})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s on the publisher's port from a bot: status %d, want %d", path, rec.Code, http.StatusForbidden)
		}
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Errorf("Postiz received %v from a bot", reqs)
	}
}

func TestPublishingOffPage(t *testing.T) {
	const off = "Publishing is off. Turn it on from the fleet."
	notInstalled := newPublishing(t, false)
	if code, body := open(t, notInstalled.owner(t), http.MethodGet, publisherURL+"/", "", nil); code != http.StatusServiceUnavailable || strings.TrimSpace(body) != off {
		t.Errorf("publishing not installed: status %d, body %q", code, body)
	}

	stopped := newPublishing(t, true)
	stopped.postiz.srv.Close()
	if code, body := open(t, stopped.owner(t), http.MethodGet, publisherURL+"/launches", "", nil); code != http.StatusServiceUnavailable || strings.TrimSpace(body) != off {
		t.Errorf("Postiz not answering: status %d, body %q", code, body)
	}
}

// returnFrom is the network's redirect back to Postiz: a top-level, cross-site
// GET, which carries no SameSite=Strict cookie, so no owner key.
func returnFrom(t *testing.T, p publishing, path string) (int, string) {
	t.Helper()
	b := machine{fleet: p.fleet}.browser(t)
	return open(t, b, http.MethodGet, publisherURL+path, "", http.Header{"Sec-Fetch-Site": {"cross-site"}})
}

var continueLink = regexp.MustCompile(`<a href="([^"]*)">`)

// continueTarget is where the bounce page's Continue link goes.
func continueTarget(t *testing.T, page string) string {
	t.Helper()
	m := continueLink.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("the page has no Continue link:\n%s", page)
	}
	return html.UnescapeString(m[1])
}

// The network sends the owner back to the publisher's own host, where the
// bounce works as it did on 127.0.0.1:7809.
func TestOAuthReturnBounceOnLocalhost(t *testing.T) {
	for _, network := range []string{"mastodon", "linkedin"} {
		t.Run(network, func(t *testing.T) {
			p := newPublishing(t, true)
			back := "/integrations/social/" + network + "?code=example-code&state=example-state"

			code, page := returnFrom(t, p, back)
			if code != http.StatusOK || continueTarget(t, page) != back {
				t.Fatalf("the network's return: status %d, want a page continuing to %s:\n%s", code, back, page)
			}
			if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
				t.Fatalf("the bounce reached Postiz: %v", reqs)
			}

			// The page continues from localhost:7809 itself, so the browser sends the owner cookie.
			code, body := open(t, p.owner(t), http.MethodGet, publisherURL+continueTarget(t, page), "", http.Header{"Sec-Fetch-Site": {"same-origin"}})
			cookies, _, _, reqs := p.postiz.seen()
			if code != http.StatusOK || body != "postiz screen" || !slices.Equal(reqs, []string{"GET " + back}) || cookies[0] != "" {
				t.Errorf("the owner's continuation: status %d, body %q; Postiz saw %v with cookies %q", code, body, reqs, cookies)
			}
		})
	}
}

func TestOAuthReturnBouncesOnceThenNeedsTheKey(t *testing.T) {
	p := newPublishing(t, true)
	back := "/integrations/social/mastodon?code=example-code&state=example-state"
	_, page := returnFrom(t, p, back)

	// Without the key, the same-origin reload meets web.Gate, never the page again.
	stranger := machine{fleet: p.fleet}.browser(t)
	code, body := open(t, stranger, http.MethodGet, publisherURL+continueTarget(t, page), "", http.Header{"Sec-Fetch-Site": {"same-origin"}})
	if code != http.StatusForbidden || continueLink.MatchString(body) {
		t.Errorf("the reload without the key: status %d, body %q, want web.Gate's refusal", code, body)
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Fatalf("Postiz received %v without the key", reqs)
	}

	if code, body := open(t, p.owner(t), http.MethodGet, publisherURL+back, "", http.Header{"Sec-Fetch-Site": {"same-origin"}}); code != http.StatusOK || body != "postiz screen" {
		t.Errorf("the reload with the key: status %d, body %q, want Postiz's screen", code, body)
	}
}

func TestBounceOnlyForTheTwoReturnPaths(t *testing.T) {
	p := newPublishing(t, true)
	tests := []struct{ name, method, url, site string }{
		{"another network", http.MethodGet, publisherURL + "/integrations/social/bluesky?code=c&state=s", "cross-site"},
		{"a longer path", http.MethodGet, publisherURL + "/integrations/social/mastodon/x?code=c&state=s", "cross-site"},
		{"a POST", http.MethodPost, publisherURL + "/integrations/social/mastodon?code=c&state=s", "cross-site"},
		{"same-origin", http.MethodGet, publisherURL + "/integrations/social/mastodon?code=c&state=s", "same-origin"},
		{"same-site", http.MethodGet, publisherURL + "/integrations/social/linkedin?code=c&state=s", "same-site"},
		{"no header", http.MethodGet, publisherURL + "/integrations/social/linkedin?code=c&state=s", ""},
		{"the main screen's port", http.MethodGet, "http://127.0.0.1:7878/integrations/social/mastodon?code=c&state=s", "cross-site"},
		{"a host that is not this machine", http.MethodGet, "http://outreach.example:7809/integrations/social/mastodon?code=c&state=s", "cross-site"},
		{"the publisher's old address", http.MethodGet, "http://127.0.0.1:7809/integrations/social/mastodon?code=c&state=s", "cross-site"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			if tt.site != "" {
				header.Set("Sec-Fetch-Site", tt.site)
			}
			code, body := open(t, machine{fleet: p.fleet}.browser(t), tt.method, tt.url, "", header)
			if code != http.StatusForbidden || continueLink.MatchString(body) {
				t.Errorf("status %d, body %q, want web.Gate's refusal", code, body)
			}
		})
	}
}

func TestBouncePageIsFixedAndEscaped(t *testing.T) {
	p := newPublishing(t, true)
	h := web.New(p.app, clock.NewFake(now), web.Keys{Fleet: fleetKey}, nil)
	req := httptest.NewRequest(http.MethodGet, publisherURL+"/integrations/social/linkedin", nil)
	req.URL.RawQuery = `code="><script>alert(1)</script>&state=x&next=http://evil.example/`
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	page := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(page, "<script") {
		t.Fatalf("status %d, want the page with the query escaped:\n%s", rec.Code, page)
	}
	refresh := regexp.MustCompile(`<meta http-equiv="refresh" content="0; url=([^"]*)">`).FindStringSubmatch(page)
	if refresh == nil {
		t.Fatalf("the page has no refresh:\n%s", page)
	}
	for _, target := range []string{html.UnescapeString(refresh[1]), continueTarget(t, page)} {
		u, err := url.Parse(target)
		if err != nil || u.Scheme != "" || u.Host != "" || u.Path != "/integrations/social/linkedin" {
			t.Errorf("the page continues to %q, want the same path on this server", target)
		}
	}
	want := map[string]string{
		"X-Frame-Options":         "DENY",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s: %q, want %q", k, got, v)
		}
	}
	if sc := rec.Header().Values("Set-Cookie"); len(sc) > 0 {
		t.Errorf("the page sets cookies %v", sc)
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Errorf("the page reached Postiz: %v", reqs)
	}
}
