package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

// gated returns s's gate in front of a handler that answers 200, and reports
// whether that handler was reached.
func gated(s *auth.Service) (http.Handler, *bool) {
	reached := new(bool)
	return s.Gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { *reached = true })), reached
}

// request builds a request to the app with token as its session cookie, when
// set, and origin as its Origin header, when set.
func request(method, path, token, origin string) *http.Request {
	r := httptest.NewRequest(method, "http://127.0.0.1:7878"+path, nil)
	if token != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	return r
}

// errorCode reads the code of a {"error": {"code": ...}} answer.
func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("reading %q: %v", w.Body, err)
	}
	return body.Error.Code
}

func TestGateAnswers401WithoutSession(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token, err := s.IssueSession(context.Background(), "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}
	h, reached := gated(s)

	for _, cookie := range []string{"", "not-a-session"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request(http.MethodGet, "/api/overview", cookie, ""))
		if w.Code != http.StatusUnauthorized || errorCode(t, w) != "signed_out" || *reached {
			t.Errorf("cookie %q: %d %q, reached %v; want 401 signed_out, not reached", cookie, w.Code, w.Body, *reached)
		}
	}

	// A cookie planted beside the real one does not lock the owner out.
	r := request(http.MethodGet, "/api/overview", "planted", "")
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !*reached {
		t.Errorf("with a session: %d, reached %v; want 200, reached", w.Code, *reached)
	}
}

func TestGateRefusesChangeFromAnotherOrigin(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, publicURL, method, origin string
		upgrade, want                   bool
	}{
		{"POST from another site", "", http.MethodPost, "https://evil.example", false, false},
		{"PUT from another site", "", http.MethodPut, "https://evil.example", false, false},
		{"PATCH from another site", "", http.MethodPatch, "https://evil.example", false, false},
		{"DELETE from another site", "", http.MethodDelete, "https://evil.example", false, false},
		{"POST without an Origin", "", http.MethodPost, "", false, false},
		{"POST from another port", "", http.MethodPost, "http://localhost:7809", false, false},
		{"websocket from another site", "", http.MethodGet, "https://evil.example", true, false},
		{"POST from 127.0.0.1", "", http.MethodPost, "http://127.0.0.1:7878", false, true},
		{"POST from localhost", "", http.MethodPost, "http://localhost:7878", false, true},
		{"GET from another site", "", http.MethodGet, "https://evil.example", false, true},
		{"POST from the public address", "https://outreach.example.com", http.MethodPost, "https://outreach.example.com", false, true},
		{"POST from 127.0.0.1 on a server", "https://outreach.example.com", http.MethodPost, "http://127.0.0.1:7878", false, false},
		{"POST over http on a server", "https://outreach.example.com", http.MethodPost, "http://outreach.example.com", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, _ := newService(t, auth.Config{PublicURL: c.publicURL})
			token, err := s.IssueSession(context.Background(), "127.0.0.1:7878")
			if err != nil {
				t.Fatal(err)
			}
			h, reached := gated(s)
			r := request(c.method, "/api/agents", token, c.origin)
			if c.upgrade {
				r.Header.Set("Connection", "Upgrade")
				r.Header.Set("Upgrade", "websocket")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)

			if c.want && (w.Code != http.StatusOK || !*reached) {
				t.Errorf("%d %q, reached %v; want it let through", w.Code, w.Body, *reached)
			}
			if !c.want && (w.Code != http.StatusForbidden || errorCode(t, w) != "cross_origin" || *reached) {
				t.Errorf("%d %q, reached %v; want 403 cross_origin, not reached", w.Code, w.Body, *reached)
			}
		})
	}
}

func TestGateNeverFramed(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token, err := s.IssueSession(context.Background(), "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}
	h, _ := gated(s)
	mux := http.NewServeMux()
	s.Routes(mux)

	for _, c := range []struct {
		name string
		h    http.Handler
		r    *http.Request
	}{
		{"signed out", h, request(http.MethodGet, "/api/overview", "", "")},
		{"cross origin", h, request(http.MethodPost, "/api/overview", token, "https://evil.example")},
		{"signed in", h, request(http.MethodGet, "/api/overview", token, "")},
		{"auth route", mux, request(http.MethodGet, "/api/auth/me", token, "")},
	} {
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, c.r)
		for header, want := range map[string]string{
			"X-Frame-Options":         "DENY",
			"Content-Security-Policy": "frame-ancestors 'none'",
			"Cache-Control":           "no-store",
		} {
			if got := w.Header().Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", c.name, header, got, want)
			}
		}
	}
}

func TestForwardedForTrustedOnlyFromPrivateProxy(t *testing.T) {
	t.Parallel()
	server := auth.Config{PublicURL: "https://outreach.example.com"}
	cases := []struct {
		name      string
		cfg       auth.Config
		remote    string
		forwarded []string
		want      string
	}{
		{"proxy on a private network", server, "172.18.0.5:41000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"proxy on loopback, last hop", server, "127.0.0.1:5555", []string{"198.51.100.1, 203.0.113.9"}, "203.0.113.9"},
		{"two header lines", server, "10.0.0.2:5555", []string{"198.51.100.1", "203.0.113.9"}, "203.0.113.9"},
		{"IPv6 private proxy", server, "[fd00::2]:5555", []string{"2001:db8::9"}, "2001:db8::9"},
		{"private proxy without the header", server, "10.0.0.2:5555", nil, "10.0.0.2"},
		{"public peer", server, "203.0.113.50:1234", []string{"10.0.0.1"}, "203.0.113.50"},
		{"on a computer", auth.Config{}, "127.0.0.1:5555", []string{"203.0.113.9"}, "127.0.0.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/auth/sign-in", nil)
			r.RemoteAddr = c.remote
			for _, v := range c.forwarded {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := auth.ClientAddr(r, c.cfg); got != c.want {
				t.Errorf("ClientAddr = %q, want %q", got, c.want)
			}
		})
	}
}
