package web_test

import (
	"net/http"
	"strings"
	"testing"

	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// withKey is the owner cookie written by hand, so it reaches whatever host a
// test names: the host rule must hold even for the owner's own browser.
var withKey = http.Header{"Cookie": {dashboard.OwnerCookie + "=" + fleetKey}}

func TestPublisherAnswersOnlyOnLocalhost(t *testing.T) {
	p := newPublishing(t, true)
	b := machine{fleet: p.fleet}.browser(t)
	b.Jar = nil
	for _, url := range []string{
		"http://127.0.0.1:7809/launches",
		"http://[::1]:7809/launches",
		"http://localhost.:7809/launches",
		"http://outreach.example:7809/launches",
		"http://127.0.0.1:7809/owner-handoff?t=example-token",
	} {
		code, body := open(t, b, http.MethodGet, url, "", withKey)
		if code != http.StatusForbidden || !strings.Contains(body, "the publisher opens only at localhost:7809") {
			t.Errorf("GET %s: status %d, body %q, want the publisher's host refusal", url, code, body)
		}
	}
	if _, _, _, reqs := p.postiz.seen(); len(reqs) > 0 {
		t.Fatalf("Postiz received %v on another host", reqs)
	}

	if code, body := open(t, b, http.MethodGet, "http://localhost:7809/launches", "", withKey); code != http.StatusOK || body != "postiz screen" {
		t.Errorf("GET on localhost:7809: status %d, body %q, want Postiz's screen", code, body)
	}
}

func TestBotPortsRefuseLocalhost(t *testing.T) {
	m := newMachine(t, 1)
	b := m.browser(t)
	b.Jar = nil
	for _, port := range []string{"7878", "7801", "7802", "7803", "7804", "7805"} {
		code, body := open(t, b, http.MethodGet, "http://localhost:"+port+"/", "", withKey)
		if code != http.StatusForbidden || !strings.Contains(body, "open only at 127.0.0.1") {
			t.Errorf("GET localhost:%s: status %d, body %q, want the localhost refusal", port, code, body)
		}
	}
	if _, hosts, _ := m.bots[1].seen(); len(hosts) > 0 {
		t.Fatalf("bot 1 received requests for %v", hosts)
	}

	if code, body := open(t, b, http.MethodGet, "http://127.0.0.1:7801/", "", withKey); code != http.StatusOK || body != "bot 1's dashboard" {
		t.Errorf("GET 127.0.0.1:7801: status %d, body %q, want bot 1's dashboard", code, body)
	}
}
