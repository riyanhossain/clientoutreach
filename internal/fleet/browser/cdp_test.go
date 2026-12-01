package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/websocket"
)

// fakeChrome speaks just enough of Chromium's automation endpoint for the
// driver: tabs over HTTP, and on each tab's websocket a navigation whose
// top-level requests, redirects included, wait on the Fetch domain.
type fakeChrome struct {
	redirects map[string]string // address → where the server redirects it

	mu      sync.Mutex
	next    int
	open    map[string]bool
	created []string
	hosts   []string // every request's Host header
	keys    []string // every request's path and view keys, as "path: key, key"
	fetched []string // addresses the browser was let fetch
}

func newFakeChrome(t *testing.T, redirects map[string]string) (*fakeChrome, Dialer) {
	t.Helper()
	f := &fakeChrome{redirects: redirects, open: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /json/new", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.next++
		id := fmt.Sprintf("TAB%d", f.next)
		f.open[id] = true
		f.created = append(f.created, id)
		f.mu.Unlock()
		fmt.Fprintf(w, `{"id":%q,"type":"page"}`, id)
	})
	mux.HandleFunc("GET /json/close/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		delete(f.open, r.PathValue("id"))
		f.mu.Unlock()
	})
	mux.Handle("/devtools/page/{id}", websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler:   f.serve,
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hosts = append(f.hosts, r.Host)
		f.keys = append(f.keys, r.URL.Path+": "+strings.Join(r.Header.Values("X-Outreach-View-Key"), ", "))
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	addr := func(int) string { return srv.Listener.Addr().String() }
	return f, newCDPDialer(srv.Client(), addr, func(env int) string { return fmt.Sprintf("view-key-%d", env) })
}

func (f *fakeChrome) serve(ws *websocket.Conn) {
	frame := ws.Request().PathValue("id")
	send := func(v any) { _ = websocket.JSON.Send(ws, v) }
	paused := func(n int, addr string) {
		send(map[string]any{"method": "Fetch.requestPaused", "params": map[string]any{
			"requestId": fmt.Sprint(n), "frameId": frame, "resourceType": "Document", "request": map[string]string{"url": addr},
		}})
	}
	var navID int64 // the Page.navigate waiting for its answer
	var addr string // the request paused now
	requests := 0
	for {
		var m struct {
			ID     int64
			Method string
			Params struct{ URL string }
		}
		if websocket.JSON.Receive(ws, &m) != nil {
			return
		}
		switch m.Method {
		case "Page.navigate":
			navID, addr = m.ID, m.Params.URL
			requests++
			paused(requests, addr)
		case "Fetch.continueRequest":
			if to, ok := f.redirects[addr]; ok {
				addr = to
				requests++
				paused(requests, addr)
				continue
			}
			f.mu.Lock()
			f.fetched = append(f.fetched, addr)
			f.mu.Unlock()
			send(map[string]any{"method": "Page.frameNavigated", "params": map[string]any{"frame": map[string]string{"id": frame, "url": addr}}})
			send(map[string]any{"id": navID, "result": map[string]string{"frameId": frame, "loaderId": "L"}})
			send(map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
		case "Fetch.failRequest":
			send(map[string]any{"id": navID, "result": map[string]string{"frameId": frame, "errorText": "net::ERR_BLOCKED_BY_CLIENT"}})
		default:
			send(map[string]any{"id": m.ID, "result": map[string]any{}})
		}
	}
}

func (f *fakeChrome) wasFetched(addr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.fetched, addr)
}

func openTab(t *testing.T, d Dialer, hosts ...string) Page {
	t.Helper()
	p, closeTab, err := d.Open(context.Background(), 1, hosts)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(closeTab)
	return p
}

func TestGoRefusesAHostOffTheList(t *testing.T) {
	f, d := newFakeChrome(t, nil)
	p := openTab(t, d, "www.example.com")
	for _, addr := range []string{
		"https://evil.example.org/",
		"https://www.example.com.evil.example.org/",
		"https://www.example.com@evil.example.org/",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"about:blank",
	} {
		if err := p.Go(context.Background(), addr); !errors.Is(err, ErrHostRefused) {
			t.Errorf("Go(%q) = %v, want ErrHostRefused", addr, err)
		}
	}
	f.mu.Lock()
	fetched := len(f.fetched)
	f.mu.Unlock()
	if fetched != 0 {
		t.Errorf("fetched %d addresses, want none", fetched)
	}
	if err := p.Go(context.Background(), "https://WWW.example.com/feed?x=1"); err != nil {
		t.Fatalf("Go on the list: %v", err)
	}
	if p.URL() != "https://WWW.example.com/feed?x=1" {
		t.Errorf("URL() = %q", p.URL())
	}
}

func TestRedirectOffTheListIsRefused(t *testing.T) {
	f, d := newFakeChrome(t, map[string]string{
		"https://www.example.com/out":  "https://www.example.com/hop",
		"https://www.example.com/hop":  "https://evil.example.org/",
		"https://www.example.com/move": "https://example.com/here",
	})
	p := openTab(t, d, "www.example.com", "example.com")

	if err := p.Go(context.Background(), "https://www.example.com/out"); !errors.Is(err, ErrHostRefused) {
		t.Fatalf("Go through redirects off the list = %v, want ErrHostRefused", err)
	}
	if f.wasFetched("https://evil.example.org/") {
		t.Error("the redirect's target was fetched")
	}

	if err := p.Go(context.Background(), "https://www.example.com/move"); err != nil {
		t.Fatalf("Go through a redirect on the list: %v", err)
	}
	if p.URL() != "https://example.com/here" {
		t.Errorf("URL() = %q, want where the redirect ended", p.URL())
	}
}

func TestEveryOpenIsAFreshTabAndIsClosed(t *testing.T) {
	f, d := newFakeChrome(t, nil)
	for range 2 {
		p, closeTab, err := d.Open(context.Background(), 1, []string{"www.example.com"})
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if err := p.Go(context.Background(), "https://www.example.com/"); err != nil {
			t.Fatalf("Go: %v", err)
		}
		closeTab()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.created) != 2 || f.created[0] == f.created[1] {
		t.Errorf("created tabs %q, want two different ones", f.created)
	}
	if len(f.open) != 0 {
		t.Errorf("tabs still open: %v", f.open)
	}
	for _, h := range f.hosts {
		if h != cdpHost {
			t.Errorf("a request named Host %q, want %q", h, cdpHost)
		}
	}
}

func TestOpenFollowsNoRedirectFromTheBrowser(t *testing.T) {
	var followed bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer elsewhere.Close()
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/internal", http.StatusTemporaryRedirect)
	}))
	defer endpoint.Close()

	d := NewDialer(endpoint.Client(), func(int) string { return "view-key" }).(*cdpDialer)
	d.addr = func(int) string { return endpoint.Listener.Addr().String() }
	if _, _, err := d.Open(context.Background(), 1, []string{"www.example.com"}); err == nil {
		t.Fatal("Open succeeded on a redirect")
	}
	if followed {
		t.Error("the dialer followed the browser's redirect")
	}
}

func TestDialerSendsTheBrowserKey(t *testing.T) {
	f, d := newFakeChrome(t, nil)
	p, closeTab, err := d.Open(context.Background(), 2, []string{"www.example.com"})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := p.Go(context.Background(), "https://www.example.com/"); err != nil {
		t.Fatalf("Go: %v", err)
	}
	closeTab()
	f.mu.Lock()
	defer f.mu.Unlock()
	want := []string{"/json/new: view-key-2", "/devtools/page/TAB1: view-key-2", "/json/close/TAB1: view-key-2"}
	if !slices.Equal(f.keys, want) {
		t.Errorf("requests and their keys = %q, want %q", f.keys, want)
	}
}

func TestDialerErrorsNeverCarryTheKey(t *testing.T) {
	const key = "view-key-secret"
	for name, refuse := range map[string]string{"http": "/json/new", "websocket": "/devtools/page/"} {
		endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, refuse) {
				http.Error(w, "refused "+r.Header.Get("X-Outreach-View-Key"), http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `{"id":"TAB1"}`)
		}))
		addr := func(int) string { return endpoint.Listener.Addr().String() }
		_, _, err := newCDPDialer(endpoint.Client(), addr, func(int) string { return key }).Open(context.Background(), 1, nil)
		endpoint.Close()
		if err == nil {
			t.Fatalf("%s: Open succeeded against a refusing endpoint", name)
		}
		if strings.Contains(err.Error(), key) {
			t.Errorf("%s: the error %q carries the key", name, err)
		}
	}
}
