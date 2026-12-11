package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/net/websocket"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
)

// fakeAuth answers GET /api/auth/check itself, as auth.Service's routes do.
type fakeAuth struct{}

func (fakeAuth) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/check", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "signed in") })
}

func pass(h http.Handler) http.Handler { return h }

// deny is a gate that lets nothing through.
func deny(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "sign in", http.StatusUnauthorized)
	})
}

var testUI = fstest.MapFS{
	"index.html":         {Data: []byte("<!doctype html><div id=root></div>")},
	"assets/app-1a2b.js": {Data: []byte("console.log(1)")},
}

func newTestHandler(gate func(http.Handler) http.Handler) http.Handler {
	return New(Deps{Agents: apitest.Agents{}, Gate: gate, Auth: fakeAuth{}, UI: testUI})
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// errorBody is the error shape every API error answers with.
type errorBody struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields"`
	} `json:"error"`
}

func TestUnknownAgentIs404(t *testing.T) {
	s := &server{Deps: Deps{Agents: apitest.Agents{}}}
	mux := http.NewServeMux()
	mux.Handle("GET /api/agents/{id}/leads", s.agent(func(w http.ResponseWriter, r *http.Request, a *app.App, svc app.Services) {
		t.Error("the handler ran for an agent that does not exist")
	}))
	rec := get(mux, "/api/agents/ag_7k2m9x4qpz3c/leads")
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusNotFound || body.Error.Code != "no_such_agent" {
		t.Errorf("got %d %q, want 404 no_such_agent", rec.Code, body.Error.Code)
	}
}

func TestUnknownApiRouteIs404JSON(t *testing.T) {
	rec := get(newTestHandler(pass), "/api/no-such-thing")
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusNotFound || body.Error.Code != "no_such_route" {
		t.Errorf("got %d %q, want 404 no_such_route", rec.Code, body.Error.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestApiGoesThroughGate(t *testing.T) {
	h := newTestHandler(deny)
	for _, path := range []string{"/api/agents/ag_7k2m9x4qpz3c/leads", "/api/overview", "/api/no-such-thing"} {
		if rec := get(h, path); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d past a closed gate, want 401", path, rec.Code)
		}
	}
}

func TestAuthRoutesAndHealthzSkipGate(t *testing.T) {
	h := newTestHandler(deny)
	for path, want := range map[string]string{"/api/auth/check": "signed in", "/healthz": "ok"} {
		rec := get(h, path)
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q behind a closed gate, want 200 %q", path, rec.Code, rec.Body, want)
		}
	}
}

func TestDeepLinkServesIndexHtml(t *testing.T) {
	rec := get(newTestHandler(deny), "/agents/ag_7k2m9x4qpz3c/leads")
	if rec.Code != http.StatusOK || rec.Body.String() != string(testUI["index.html"].Data) {
		t.Errorf("deep link = %d %q, want 200 and index.html", rec.Code, rec.Body)
	}
}

func TestAssetsAreCachedIndexIsNot(t *testing.T) {
	h := newTestHandler(pass)
	for path, want := range map[string]string{
		"/assets/app-1a2b.js": "public, max-age=31536000, immutable",
		"/":                   "no-cache",
		"/agents":             "no-cache",
	} {
		rec := get(h, path)
		if got := rec.Header().Get("Cache-Control"); rec.Code != http.StatusOK || got != want {
			t.Errorf("GET %s = %d, Cache-Control %q; want 200, %q", path, rec.Code, got, want)
		}
	}
}

func TestEveryAnswerSaysNoSniff(t *testing.T) {
	h := newTestHandler(pass)
	for _, path := range []string{"/api/no-such-thing", "/api/auth/check", "/healthz", "/assets/app-1a2b.js", "/agents"} {
		if got := get(h, path).Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s: X-Content-Type-Options = %q, want nosniff", path, got)
		}
	}
}

func TestHSTSOnlyWhenThePublicAddressIsHTTPS(t *testing.T) {
	for publicURL, want := range map[string]string{
		"":                             "",
		"http://127.0.0.1:7878":        "",
		"https://outreach.example.com": "max-age=31536000",
	} {
		h := New(Deps{Agents: apitest.Agents{}, Gate: pass, Auth: fakeAuth{}, UI: testUI, PublicURL: publicURL})
		for _, path := range []string{"/api/no-such-thing", "/assets/app-1a2b.js"} {
			if got := get(h, path).Header().Get("Strict-Transport-Security"); got != want {
				t.Errorf("public address %q, GET %s: Strict-Transport-Security = %q, want %q", publicURL, path, got, want)
			}
		}
	}
}

// The headers are set before the view's websocket is handed over, so they
// must not stop it opening.
func TestRemoteViewStillConnects(t *testing.T) {
	f := newEnvFixture(t)
	f.environment("Studio browser")
	f.deps.PublicURL = "https://outreach.example.com"
	srv := httptest.NewServer(New(f.deps))
	t.Cleanup(srv.Close)

	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/environments/1/view/websockify", "", srv.URL)
	if err != nil {
		t.Fatalf("opening the view's websocket: %v", err)
	}
	defer ws.Close()
	frame := make([]byte, 5)
	if _, err := ws.Read(frame); err != nil || string(frame) != "frame" {
		t.Fatalf("reading the screen = %q %v, want the browser's frame", frame, err)
	}
}
