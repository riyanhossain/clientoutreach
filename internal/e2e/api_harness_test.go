package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api"
	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/host"
)

// origin is the service's address on a computer, the one origin auth's
// same-origin check accepts when no public URL is set.
const origin = "http://127.0.0.1:7878"

const (
	ownerEmail    = "owner@example.com"
	ownerPassword = "example-owner-password"
)

// owner is the owner's signed-in browser on the service's one handler:
// api.New over the host, behind auth's gate, as cmd/outreach/serve.go wires
// it. Every request carries the session cookie a real sign-in gave.
type owner struct {
	t       *testing.T
	auth    *auth.Service
	cookie  *http.Cookie
	handler http.Handler
}

// signIn opens the sign-in store in dir, creates the owner account through
// the setup link and signs in, as the owner does on first run.
func signIn(t *testing.T, dir string) *owner {
	t.Helper()
	// The real clock, as the service runs it: scenarios move the agents'
	// fake clock months on, past a session's thirty days.
	a, err := auth.Open(t.Context(), filepath.Join(dir, "auth.db"), clock.Real{}, auth.Config{})
	if err != nil {
		t.Fatalf("opening the sign-in store: %v", err)
	}
	closeOnCleanup(t, "the sign-in store", a.Close)
	link, ok, err := a.SetupLink(t.Context())
	if err != nil || !ok {
		t.Fatalf("making the setup link = %v, %v", ok, err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("reading the setup link: %v", err)
	}
	o := &owner{t: t, auth: a, handler: authRoutes(a)}
	o.mustSignIn("/api/auth/setup", map[string]string{"code": u.Query().Get("code"), "email": ownerEmail,
		"password": ownerPassword}, http.StatusCreated)
	o.mustSignIn("/api/auth/sign-in", map[string]string{"email": ownerEmail, "password": ownerPassword}, http.StatusNoContent)
	return o
}

func authRoutes(a *auth.Service) http.Handler {
	mux := http.NewServeMux()
	a.Routes(mux)
	return mux
}

// mustSignIn posts in to an auth route and keeps the session it sets.
func (o *owner) mustSignIn(path string, in any, want int) {
	o.t.Helper()
	rec := o.send(http.MethodPost, path, in)
	if rec.Code != want {
		o.t.Fatalf("POST %s answered %d, want %d:\n%s", path, rec.Code, want, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			o.cookie = c
			return
		}
	}
	o.t.Fatalf("POST %s set no session cookie", path)
}

// serve points the owner's browser at the service over hst.
func (o *owner) serve(hst *host.Host, reg *fleet.Store, clk clock.Clock) {
	o.handler = api.New(api.Deps{Agents: hst, Host: hst, Registry: reg, Gate: o.auth.Gate, Auth: o.auth, Clock: clk})
}

// send makes one request from a page of the app, with in as its JSON body
// unless it is nil.
func (o *owner) send(method, path string, in any) *httptest.ResponseRecorder {
	o.t.Helper()
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			o.t.Fatalf("encoding the body of %s %s: %v", method, path, err)
		}
		body = bytes.NewReader(raw)
	}
	req := httptest.NewRequestWithContext(o.t.Context(), method, origin+path, body)
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	if o.cookie != nil {
		req.AddCookie(o.cookie)
	}
	rec := httptest.NewRecorder()
	o.handler.ServeHTTP(rec, req)
	return rec
}

// call sends a request to the agent's own route path, under
// /api/agents/{id}, and returns the answer.
func (h *harness) call(method, path string, in any) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.owner.send(method, "/api/agents/"+h.id+path, in)
}

// do is call, failing the test unless the route answered 2xx and, for a
// test or a turn-on, ok. It decodes the answer into out unless out is nil,
// and returns the answer's body.
func (h *harness) do(method, path string, in, out any) string {
	h.t.Helper()
	rec := h.call(method, path, in)
	if rec.Code >= 300 {
		h.t.Fatalf("%s %s answered %d:\n%s", method, path, rec.Code, rec.Body)
	}
	var result struct {
		OK    *bool    `json:"ok"`
		Lines []string `json:"lines"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &result) == nil && result.OK != nil && !*result.OK {
		h.t.Fatalf("%s %s was refused: %q", method, path, result.Lines)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("decoding the answer to %s %s: %v\n%s", method, path, err, rec.Body)
		}
	}
	return rec.Body.String()
}

// postOK posts in to the agent's route path and fails the test unless it
// is accepted.
func (h *harness) postOK(path string, in any) string {
	h.t.Helper()
	return h.do(http.MethodPost, path, in, nil)
}

// getOK reads the agent's route path into out and returns its body.
func (h *harness) getOK(path string, out any) string {
	h.t.Helper()
	return h.do(http.MethodGet, path, nil, out)
}
