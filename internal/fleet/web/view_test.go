package web_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
)

const (
	viewPage   = "/environments/1/view"
	viewAsset  = "/environments/1/view/core/rfb.js"
	viewSocket = "/environments/1/view/websockify"
)

func TestViewNeedsTheOwnerKey(t *testing.T) {
	m := newViewMachine(t)
	stranger := &http.Client{}
	for _, path := range []string{viewPage, viewAsset} {
		if code, body := open(t, stranger, http.MethodGet, m.fleet.URL+path, "", nil); code != http.StatusForbidden ||
			!strings.Contains(body, "This page opens only in the browser of the person who set up Outreach") {
			t.Errorf("GET %s without the key: status %d, body %q; want 403 saying how to get the link", path, code, body)
		}
	}
	if resp := m.websocket(t, stranger, viewSocket, m.fleet.URL); resp.StatusCode != http.StatusForbidden {
		t.Errorf("the websocket without the key: status %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
	if reqs, _ := m.view.seen(); len(reqs) != 0 {
		t.Errorf("browser-1's view got %d requests without the owner's key, want none", len(reqs))
	}
	if _, err := m.app.leases.Acquire(1, 3); err != nil {
		t.Errorf("a bot's lease after refused requests: %v, want no hold taken", err)
	}

	owner := m.owner(t)
	for _, path := range []string{viewPage, viewAsset} {
		if code, _ := open(t, owner, http.MethodGet, m.fleet.URL+path, "", nil); code != http.StatusOK {
			t.Errorf("GET %s with the key: status %d, want 200", path, code)
		}
	}
}

// The fleet refuses a websocket from another page the owner has open, as it
// refuses a POST: the browser would send the owner's cookie with it.
func TestCrossOriginWebsocketIsRefused(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	for _, origin := range []string{"http://evil.example", "http://127.0.0.1:7801", ""} {
		if resp := m.websocket(t, owner, viewSocket, origin); resp.StatusCode != http.StatusForbidden {
			t.Errorf("a websocket from Origin %q: status %d, want %d", origin, resp.StatusCode, http.StatusForbidden)
		}
	}
	if reqs, _ := m.view.seen(); len(reqs) != 0 {
		t.Errorf("browser-1's view got %d cross-origin websockets, want none", len(reqs))
	}
	if resp := m.websocket(t, owner, viewSocket, m.fleet.URL); resp.StatusCode != http.StatusSwitchingProtocols {
		t.Errorf("a websocket from the fleet's page: status %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
	}
}

func TestOwnerKeyNeverReachesTheBrowser(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	open(t, owner, http.MethodGet, m.fleet.URL+viewAsset, "", nil)
	open(t, owner, http.MethodGet, m.fleet.URL+viewAsset+"?key="+fleetKey, "", nil)
	resp := m.websocket(t, owner, viewSocket, m.fleet.URL)
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the websocket: status %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
	}
	if got := say(t, resp.Body.(io.ReadWriter), "hello"); got != "hello" {
		t.Errorf("the view answered %q, want the stream passed through", got)
	}

	reqs, paths := m.view.seen()
	if want := []string{"/core/rfb.js", "/core/rfb.js", "/websockify"}; !slices.Equal(paths, want) {
		t.Errorf("browser-1's view was asked for %q, want %q", paths, want)
	}
	for i, h := range reqs {
		if got := h.Values(viewKeyHeader); len(got) != 1 || got[0] != browserKey(1) {
			t.Errorf("request %d carried view keys %q, want browser-1's only", i, got)
		}
		if c := h.Values("Cookie"); len(c) != 0 {
			t.Errorf("request %d carried cookies %q, want none", i, c)
		}
		for name, values := range h {
			if v := strings.Join(values, " "); strings.Contains(v, fleetKey) || strings.Contains(v, botKey(1)) {
				t.Errorf("request %d's %s header %q carries an owner key", i, name, v)
			}
		}
	}
}

// Page, headers and redirects: nothing the owner's browser gets or keeps
// holds browser-1's view key.
func TestViewKeyNeverReachesTheOwnersBrowser(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	var answers []*http.Response
	owner.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		answers = append(answers, req.Response)
		return nil
	}
	for _, path := range []string{viewPage + "?key=" + fleetKey, viewAsset, "/environments/1/view/redirect", "/environments/2/view/core/rfb.js"} {
		resp, err := owner.Get(m.fleet.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body := readBody(t, resp)
		resp.Body.Close()
		if strings.Contains(body, browserKey(1)) || strings.Contains(body, browserKey(2)) {
			t.Errorf("GET %s: the page holds a view key", path)
		}
		answers = append(answers, resp)
	}
	if len(answers) < 6 {
		t.Errorf("got %d answers, want the owner link's and browser-1's redirects among them", len(answers))
	}
	for _, resp := range answers {
		for name, values := range resp.Header {
			if v := strings.Join(values, " "); strings.Contains(v, "view-key") {
				t.Errorf("%s %s: header %s %q holds a view key", resp.Request.Method, resp.Request.URL.Path, name, v)
			}
		}
	}
	u, err := url.Parse(m.fleet.URL + viewPage)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range owner.Jar.Cookies(u) {
		if strings.Contains(c.Value, "view-key") {
			t.Errorf("the owner's browser keeps cookie %s holding a view key", c.Name)
		}
	}
}

func TestBotsWaitWhileTheViewIsOpen(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	open(t, owner, http.MethodGet, m.fleet.URL+viewPage, "", nil)
	open(t, owner, http.MethodGet, m.fleet.URL+viewAsset, "", nil)
	l, err := m.app.leases.Acquire(1, 3)
	if err != nil {
		t.Fatalf("a bot's lease before the view's websocket: %v, want the page and its files to take no hold", err)
	}

	resp := m.websocket(t, owner, viewSocket, m.fleet.URL)
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the websocket: status %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
	}
	if err := m.app.leases.Do(t.Context(), l.ID, 3, func(context.Context) error { return nil }); !errors.Is(err, lease.ErrLost) {
		t.Errorf("bot 3's operation under its earlier lease: %v, want %v", err, lease.ErrLost)
	}
	var held *lease.HeldError
	if _, err := m.app.leases.Acquire(1, 3); !errors.As(err, &held) || held.Holder != 0 {
		t.Errorf("a bot's lease while the view is open: %v, want the owner holding", err)
	}
	if got := say(t, resp.Body.(io.ReadWriter), "still here"); got != "still here" {
		t.Errorf("the view answered %q, want the stream passed through", got)
	}
}

func TestClosingTheViewReleasesTheEnvironment(t *testing.T) {
	for name, closeView := range map[string]func(io.ReadWriteCloser){
		"the owner closes it":   func(c io.ReadWriteCloser) { c.Close() },
		// The owner's browser closes its side once the browser has closed.
		"the browser closes it": func(c io.ReadWriteCloser) {
			io.WriteString(c, "close\n")
			io.Copy(io.Discard, c)
			c.Close()
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newViewMachine(t)
			resp := m.websocket(t, m.owner(t), viewSocket, m.fleet.URL)
			if resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("the websocket: status %d, want %d", resp.StatusCode, http.StatusSwitchingProtocols)
			}
			closeView(resp.Body.(io.ReadWriteCloser))
			m.waitReleased(t, 1)
			if _, err := m.app.leases.Acquire(1, 3); err != nil {
				t.Errorf("a bot's lease after the view closed: %v, want it granted", err)
			}
		})
	}
}

func TestViewIsNeverFramed(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	for _, path := range []string{viewPage, viewAsset, "/environments/2/view", "/environments/2/view/core/rfb.js"} {
		resp, err := owner.Get(m.fleet.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if got := resp.Header.Values("X-Frame-Options"); !slices.Equal(got, []string{"DENY"}) ||
			resp.Header.Get("Content-Security-Policy") != "frame-ancestors 'none'" {
			t.Errorf("GET %s: X-Frame-Options %q, Content-Security-Policy %q; want DENY and frame-ancestors 'none'",
				path, got, resp.Header.Get("Content-Security-Policy"))
		}
	}
}

func TestStoppedBrowserSaysSoInPlainWords(t *testing.T) {
	m := newViewMachine(t)
	owner := m.owner(t)
	for path, want := range map[string]int{"/environments/2/view": http.StatusOK, "/environments/2/view/core/rfb.js": http.StatusServiceUnavailable} {
		code, body := open(t, owner, http.MethodGet, m.fleet.URL+path, "", nil)
		if code != want || !strings.Contains(body, "This browser is stopped.") || strings.Contains(body, "browser-2") {
			t.Errorf("GET %s: status %d, body %q; want %d saying the browser is stopped, naming no container", path, code, body, want)
		}
	}
	if _, body := open(t, owner, http.MethodGet, m.fleet.URL+viewPage, "", nil); strings.Contains(body, "This browser is stopped.") {
		t.Error("a running browser's view says it is stopped")
	}
}
