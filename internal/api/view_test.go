package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/websocket"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

// sessionGate lets a request through only with the session cookie, as
// auth.Gate does.
func sessionGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("outreach_session"); err != nil || c.Value != "owner-session" {
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// upgrade is a websocket handshake for path, as the owner's browser sends it.
func upgrade(path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	return r
}

// refused asks the fake view to refuse the handshake, so the answer comes back
// as an ordinary response the test can read.
const refused = "/websockify?refuse=1"

func TestViewNeedsSessionAndAddsViewKeyServerSide(t *testing.T) {
	f := newEnvFixture(t)
	f.environment("Studio browser")
	slot := f.environment("Founder browser")
	d := f.deps
	d.Gate = sessionGate
	h := New(d)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, upgrade("/api/environments/2/view"+refused))
	if rec.Code != http.StatusUnauthorized || f.view.count() != 0 {
		t.Fatalf("the view without a session = %d and reached the browser %d times, want 401 and never",
			rec.Code, f.view.count())
	}

	req := upgrade("/api/environments/2/view" + refused)
	req.AddCookie(&http.Cookie{Name: "outreach_session", Value: "owner-session"})
	req.Header.Set("Referer", "http://127.0.0.1:7878/browsers/2/view")
	h.ServeHTTP(httptest.NewRecorder(), req)
	got, addr := f.view.last(t)
	if addr != "browser-2:6080" || got.URL.Path != "/websockify" {
		t.Errorf("the service asked %s for %s, want browser-%d:6080 for /websockify", addr, got.URL, slot)
	}
	if keys := got.Header.Values(viewKeyHeader); !slices.Equal(keys, []string{testViewKeys[1]}) {
		t.Errorf("the browser received view keys %q, want only browser-2's", keys)
	}
	if got.Header.Get("Cookie") != "" || got.Header.Get("Referer") != "" {
		t.Errorf("the browser received the owner's Cookie %q or Referer %q", got.Header.Get("Cookie"), got.Header.Get("Referer"))
	}
}

func TestViewKeyNeverReachesTheBrowser(t *testing.T) {
	f := newEnvFixture(t)
	f.environment("Studio browser")

	// A key the owner's browser sends is replaced, never passed on.
	req := upgrade("/api/environments/1/view" + refused)
	req.Header.Set(viewKeyHeader, "a-forged-key")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if got, _ := f.view.last(t); !slices.Equal(got.Header.Values(viewKeyHeader), []string{testViewKeys[0]}) {
		t.Errorf("the browser received view keys %q, want only its own", got.Header.Values(viewKeyHeader))
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("a refused handshake = %d, want the browser's 403 passed back", rec.Code)
	}
	if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
		t.Errorf("the browser set a cookie in the owner's browser: %q", c)
	}
	answers := map[string]*httptest.ResponseRecorder{"a refused handshake": rec}
	for _, path := range []string{"/api/environments", "/api/environments/1"} {
		answers["GET "+path] = get(f.h, path)
	}
	f.view.srv.Close()
	stopped := httptest.NewRecorder()
	f.h.ServeHTTP(stopped, upgrade("/api/environments/1/view/websockify"))
	answers["a stopped browser's view"] = stopped
	var body errorBody
	apitest.JSON(t, stopped, &body)
	if stopped.Code != http.StatusServiceUnavailable || body.Error.Code != "browser_stopped" {
		t.Errorf("a stopped browser's view = %d %+v, want 503 browser_stopped", stopped.Code, body.Error)
	}
	for what, rec := range answers {
		for _, key := range testViewKeys {
			if strings.Contains(rec.Body.String(), key) || strings.Contains(headerText(rec.Header()), key) {
				t.Errorf("%s carries a browser's view key", what)
			}
		}
	}
}

// The view's client is bundled in the app, so nothing the browser container
// serves ever runs on the app's origin: only the websocket passes.
func TestViewPassesNothingButTheWebsocket(t *testing.T) {
	f := newEnvFixture(t)
	f.environment("Studio browser")
	for _, path := range []string{"/view", "/view/", "/view/vnc.html", "/view/core/rfb.js", "/view/app/ui.js",
		"/view/websockify", "/view/websockify/x"} {
		if rec := get(f.h, "/api/environments/1"+path); rec.Code != http.StatusNotFound {
			t.Errorf("GET .../1%s = %d, want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, upgrade("/api/environments/1/view/core/rfb.js"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a websocket to .../view/core/rfb.js = %d, want 404", rec.Code)
	}
	if n := f.view.count(); n != 0 {
		t.Errorf("the browser's view received %d requests, want none", n)
	}
}

func TestViewWebsocketHoldsTheBrowserForTheOwner(t *testing.T) {
	f := newEnvFixture(t)
	slot := f.environment("Studio browser")
	// served ends once every request has been answered, the websocket's
	// included: only then is the owner's hold released.
	var served sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		defer served.Done()
		f.h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")

	ws, err := websocket.Dial("ws://"+host+"/api/environments/1/view/websockify", "", srv.URL)
	if err != nil {
		t.Fatalf("opening the view's websocket: %v", err)
	}
	frame := make([]byte, 5)
	if _, err := ws.Read(frame); err != nil || string(frame) != "frame" {
		t.Fatalf("reading the screen = %q %v, want the browser's frame", frame, err)
	}
	if got, _ := f.view.last(t); got.Header.Get(viewKeyHeader) != testViewKeys[0] {
		t.Error("the websocket reached the browser without its view key")
	}
	if turn := f.env(slot).Environment.Turn; turn == nil || !turn.Owner {
		t.Errorf("turn while the view is open = %+v, want the owner's", turn)
	}
	ws.Close()
	served.Wait()
	if turn := f.env(slot).Environment.Turn; turn != nil {
		t.Errorf("turn once the view closed = %+v, want free", turn)
	}
}

func headerText(h http.Header) string {
	var b strings.Builder
	for k, vs := range h {
		b.WriteString(k + ": " + strings.Join(vs, ",") + "\n")
	}
	return b.String()
}
