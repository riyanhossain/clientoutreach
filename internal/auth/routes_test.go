package auth_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

// serve passes r through s's routes.
func serve(s *auth.Service, r *http.Request) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// withJSON gives r body as JSON.
func withJSON(t *testing.T, r *http.Request, body any) *http.Request {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
	return r
}

// call sends body as JSON through s's routes, from the app's own origin, with
// token as the session cookie when set.
func call(t *testing.T, s *auth.Service, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(s, withJSON(t, request(method, path, token, localOrigin), body))
}

// sessionCookie returns the session cookie w sets, failing the test without one.
func sessionCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in %d %q", auth.CookieName, w.Code, w.Body)
	return nil
}

// fieldError reads one field's message from a 422 invalid answer.
func fieldError(t *testing.T, w *httptest.ResponseRecorder, field string) string {
	t.Helper()
	var body struct {
		Error struct {
			Code   string
			Fields map[string]string
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("reading %q: %v", w.Body, err)
	}
	if w.Code != http.StatusUnprocessableEntity || body.Error.Code != "invalid" {
		t.Fatalf("%d %q, want 422 invalid", w.Code, w.Body)
	}
	return body.Error.Fields[field]
}

type setupBody struct{ Code, Email, Password string }

func TestSetupRouteSignsTheOwnerIn(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	w := call(t, s, http.MethodPost, "/api/auth/setup", setupBody{setupCode(t, s), ownerEmail, ownerPassword}, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %q, want 201", w.Code, w.Body)
	}

	w = call(t, s, http.MethodGet, "/api/auth/me", nil, sessionCookie(t, w).Value)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"email":"owner@example.com"}` {
		t.Errorf("me: %d %q, want 200 with the owner's email", w.Code, w.Body)
	}
}

func TestSetupRouteRefusals(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	code := setupCode(t, s)

	w := call(t, s, http.MethodPost, "/api/auth/setup", setupBody{"wrong", ownerEmail, ownerPassword}, "")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "bad_code" {
		t.Errorf("wrong code: %d %q, want 403 bad_code", w.Code, w.Body)
	}
	w = call(t, s, http.MethodPost, "/api/auth/setup", setupBody{code, ownerEmail, "short"}, "")
	if fieldError(t, w, "password") == "" {
		t.Errorf("short password: %q, want a message for password", w.Body)
	}
	w = call(t, s, http.MethodPost, "/api/auth/setup", setupBody{code, "owner", ownerPassword}, "")
	if fieldError(t, w, "email") == "" {
		t.Errorf("email without @: %q, want a message for email", w.Body)
	}
	w = call(t, s, http.MethodPost, "/api/auth/setup", "not an object", "")
	if w.Code != http.StatusBadRequest {
		t.Errorf("malformed body: %d %q, want 400", w.Code, w.Body)
	}

	withOwner(t, s)
	w = call(t, s, http.MethodPost, "/api/auth/setup", setupBody{code, ownerEmail, ownerPassword}, "")
	if w.Code != http.StatusConflict || errorCode(t, w) != "owner_exists" {
		t.Errorf("owner exists: %d %q, want 409 owner_exists", w.Code, w.Body)
	}
}

func TestCookieSecureOnlyWithHttpsPublicURL(t *testing.T) {
	t.Parallel()
	for _, publicURL := range []string{"", "http://outreach.example.com", "https://outreach.example.com"} {
		t.Run(publicURL, func(t *testing.T) {
			t.Parallel()
			s, _ := newService(t, auth.Config{PublicURL: publicURL})
			origin := publicURL
			if origin == "" {
				origin = localOrigin
			}
			r := request(http.MethodPost, "/api/auth/setup", "", origin)
			w := serve(s, withJSON(t, r, setupBody{setupCode(t, s), ownerEmail, ownerPassword}))

			c := sessionCookie(t, w)
			if want := strings.HasPrefix(publicURL, "https://"); c.Secure != want {
				t.Errorf("Secure = %v, want %v", c.Secure, want)
			}
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 30*24*60*60 {
				t.Errorf("cookie = %+v, want HttpOnly, SameSite=Lax, Path=/, Max-Age 30 days", c)
			}
		})
	}
}

type signInBody struct{ Email, Password string }

func TestSignInRoute(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	withOwner(t, s)

	w := call(t, s, http.MethodPost, "/api/auth/sign-in", signInBody{ownerEmail, ownerPassword}, "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("sign-in: %d %q, want 204", w.Code, w.Body)
	}
	if !signedIn(t, s, sessionCookie(t, w).Value) {
		t.Error("the cookie set by sign-in is not a session")
	}

	for range 5 {
		w = call(t, s, http.MethodPost, "/api/auth/sign-in", signInBody{ownerEmail, "not the password"}, "")
		if w.Code != http.StatusUnauthorized || errorCode(t, w) != "bad_credentials" {
			t.Fatalf("wrong password: %d %q, want 401 bad_credentials", w.Code, w.Body)
		}
	}
	w = call(t, s, http.MethodPost, "/api/auth/sign-in", signInBody{ownerEmail, ownerPassword}, "")
	if w.Code != http.StatusTooManyRequests || errorCode(t, w) != "throttled" {
		t.Errorf("after five failures: %d %q, want 429 throttled", w.Code, w.Body)
	}
}

func TestMeSaysWhetherSetupIsNeeded(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	setupNeeded := func() bool {
		t.Helper()
		w := call(t, s, http.MethodGet, "/api/auth/me", nil, "")
		var body struct {
			Error       struct{ Code string } `json:"error"`
			SetupNeeded *bool                 `json:"setup_needed"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusUnauthorized ||
			body.Error.Code != "signed_out" || body.SetupNeeded == nil {
			t.Fatalf("me: %d %q (%v), want 401 signed_out with setup_needed", w.Code, w.Body, err)
		}
		return *body.SetupNeeded
	}

	if !setupNeeded() {
		t.Error("setup_needed is false before the owner exists")
	}
	withOwner(t, s)
	if setupNeeded() {
		t.Error("setup_needed is true after the owner exists")
	}
}

func TestCheckAnswers204OnlyWithSession(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token, err := s.IssueSession(t.Context(), "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}
	if w := call(t, s, http.MethodGet, "/api/auth/check", nil, token); w.Code != http.StatusNoContent {
		t.Errorf("with a session: %d, want 204", w.Code)
	}
	if w := call(t, s, http.MethodGet, "/api/auth/check", nil, "not-a-session"); w.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d, want 401", w.Code)
	}
}

func TestSignOutRouteEndsSessionAndClearsCookie(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token, err := s.IssueSession(t.Context(), "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}

	w := call(t, s, http.MethodPost, "/api/auth/sign-out", nil, token)
	if w.Code != http.StatusNoContent {
		t.Fatalf("sign-out: %d %q, want 204", w.Code, w.Body)
	}
	if c := sessionCookie(t, w); c.Value != "" || c.MaxAge >= 0 {
		t.Errorf("cookie = %+v, want it cleared", c)
	}
	if signedIn(t, s, token) {
		t.Error("the session survived sign-out")
	}
}

type passwordBody struct{ Old, New string }

func TestPasswordRoute(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token := withOwner(t, s)

	w := call(t, s, http.MethodPost, "/api/auth/password", passwordBody{ownerPassword, newPassword}, "")
	if w.Code != http.StatusUnauthorized || errorCode(t, w) != "signed_out" {
		t.Errorf("signed out: %d %q, want 401 signed_out", w.Code, w.Body)
	}
	// A wrong old password is a field error, not 401: the app sends a 401 to the
	// sign-in screen.
	w = call(t, s, http.MethodPost, "/api/auth/password", passwordBody{"not the password", newPassword}, token)
	if fieldError(t, w, "old") == "" {
		t.Errorf("wrong old password: %q, want a message for old", w.Body)
	}
	w = call(t, s, http.MethodPost, "/api/auth/password", passwordBody{ownerPassword, "short"}, token)
	if fieldError(t, w, "new") == "" {
		t.Errorf("short new password: %q, want a message for new", w.Body)
	}
	w = call(t, s, http.MethodPost, "/api/auth/password", passwordBody{ownerPassword, newPassword}, token)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change: %d %q, want 204", w.Code, w.Body)
	}

	for range 5 {
		call(t, s, http.MethodPost, "/api/auth/password", passwordBody{"not the password", ownerPassword}, token)
	}
	w = call(t, s, http.MethodPost, "/api/auth/password", passwordBody{newPassword, ownerPassword}, token)
	if w.Code != http.StatusTooManyRequests || errorCode(t, w) != "throttled" {
		t.Errorf("after five wrong current passwords: %d %q, want 429 throttled", w.Code, w.Body)
	}
}

func TestAuthRoutesRefuseChangesFromAnotherOrigin(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	withOwner(t, s)

	r := request(http.MethodPost, "/api/auth/sign-in", "", "https://evil.example")
	w := serve(s, withJSON(t, r, signInBody{ownerEmail, ownerPassword}))
	if w.Code != http.StatusForbidden || errorCode(t, w) != "cross_origin" {
		t.Errorf("%d %q, want 403 cross_origin", w.Code, w.Body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("a refused sign-in set a cookie")
	}
}
