package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// postizRig is the API with a real sign-in service on a fake clock, the owner
// signed in, and a fake Postiz behind the 7809 listener.
type postizRig struct {
	h       http.Handler
	clock   *clock.Fake
	session string // the owner's session on the app's own host
	postiz  *fakePostiz
}

// fakePostiz records the cookies each request brought and sets one of its own
// and a planted outreach session.
type fakePostiz struct{ cookies []string }

func (p *fakePostiz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.cookies = append(p.cookies, r.Header.Get("Cookie"))
	w.Header().Add("Set-Cookie", "auth=postiz-session; Path=/")
	w.Header().Add("Set-Cookie", auth.CookieName+"=planted; Path=/")
	w.Write([]byte("postiz page"))
}

func newPostizRig(t *testing.T, postizURL string) *postizRig {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	signIn, err := auth.Open(ctx, filepath.Join(t.TempDir(), "auth.db"), clk, auth.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { signIn.Close() })
	link, _, err := signIn.SetupLink(ctx)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	session, err := signIn.CreateOwner(ctx, u.Query().Get("code"), "owner@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	postiz := &fakePostiz{}
	srv := httptest.NewServer(postiz)
	t.Cleanup(srv.Close)
	h := New(Deps{Agents: apitest.Agents{}, Gate: signIn.Gate, Auth: signIn, UI: testUI, Clock: clk,
		Sessions: signIn, PostizURL: postizURL, PostizUI: srv.URL})
	return &postizRig{h: h, clock: clk, session: session, postiz: postiz}
}

// open asks for a hand-off link as the signed-in owner and returns it.
func (r *postizRig) open(t *testing.T) *url.URL {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/publishing/open", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: r.session})
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("GET /api/publishing/open = %d %s, want 303", rec.Code, rec.Body)
	}
	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// do sends req as if it arrived on the listener at port, as http.Server does.
func (r *postizRig) do(req *http.Request, port int) *httptest.ResponseRecorder {
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, addr))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

// redeem follows a hand-off link with Host host, on the listener at port.
func (r *postizRig) redeem(link *url.URL, host string, port int) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, link.RequestURI(), nil)
	req.Host = host
	return r.do(req, port)
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	return nil
}

func TestHandoffTokenSingleUseFor60Seconds(t *testing.T) {
	rig := newPostizRig(t, "http://localhost:7809")

	if rec := get(rig.h, "/api/publishing/open"); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out, GET /api/publishing/open = %d, want 401: the route is behind the gate", rec.Code)
	}
	link := rig.open(t)
	if link.Scheme+"://"+link.Host+link.Path != "http://localhost:7809/__outreach/handoff" || link.Query().Get("token") == "" {
		t.Fatalf("the link is %s, want http://localhost:7809/__outreach/handoff?token=…", link)
	}
	if strings.Contains(link.String(), rig.session) {
		t.Error("the link carries the owner's session")
	}

	rec := rig.redeem(link, "localhost:7809", 7809)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" || sessionCookie(rec) == nil {
		t.Fatalf("first use = %d, Location %q, cookie %v; want 303 to / with a session cookie",
			rec.Code, rec.Header().Get("Location"), sessionCookie(rec))
	}
	if rec := rig.redeem(link, "localhost:7809", 7809); rec.Code != http.StatusForbidden || sessionCookie(rec) != nil {
		t.Errorf("second use = %d, cookie %v; want 403 and no cookie", rec.Code, sessionCookie(rec))
	}

	link = rig.open(t)
	rig.clock.Advance(59 * time.Second)
	if rec := rig.redeem(link, "localhost:7809", 7809); rec.Code != http.StatusSeeOther {
		t.Errorf("at 59 seconds = %d, want 303", rec.Code)
	}
	link = rig.open(t)
	rig.clock.Advance(60 * time.Second)
	if rec := rig.redeem(link, "localhost:7809", 7809); rec.Code != http.StatusForbidden || sessionCookie(rec) != nil {
		t.Errorf("at 60 seconds = %d, cookie %v; want 403 and no cookie", rec.Code, sessionCookie(rec))
	}
}

func TestHandoffSetsCookieOnlyForPostizHost(t *testing.T) {
	tests := []struct {
		name, postizURL, host string
		port                  int
		want                  bool
		secure                bool
	}{
		{"computer, Postiz's host", "http://localhost:7809", "localhost:7809", 7809, true, false},
		{"computer, the app's host", "http://localhost:7809", "127.0.0.1:7878", 7878, false, false},
		{"computer, 127.0.0.1 on 7809", "http://localhost:7809", "127.0.0.1:7809", 7809, false, false},
		{"server, Postiz's host", "https://outreach-postiz.example.com", "outreach-postiz.example.com", 7809, true, true},
		{"server, the app's host", "https://outreach-postiz.example.com", "outreach.example.com", 7878, false, false},
		{"server, the app's host on 7809", "https://outreach-postiz.example.com", "outreach.example.com", 7809, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newPostizRig(t, tt.postizURL)
			rec := rig.redeem(rig.open(t), tt.host, tt.port)
			c := sessionCookie(rec)
			if !tt.want {
				if rec.Code != http.StatusForbidden || c != nil {
					t.Errorf("= %d, cookie %v; want 403 and no cookie", rec.Code, c)
				}
				return
			}
			if c == nil {
				t.Fatalf("= %d %s, want a session cookie", rec.Code, rec.Body)
			}
			if c.Domain != "" || c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != tt.secure {
				t.Errorf("cookie %+v; want host-only, Path /, HttpOnly, SameSite=Lax, Secure %v", c, tt.secure)
			}
			if c.Value == rig.session {
				t.Error("the hand-off reused the app's session; want one of its own")
			}
		})
	}
}

func TestPostizListenerNeedsLocalhostSession(t *testing.T) {
	rig := newPostizRig(t, "http://localhost:7809")
	rec := rig.redeem(rig.open(t), "localhost:7809", 7809)
	postizSession := sessionCookie(rec).Value

	page := func(host string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/launches", nil)
		req.Host = host
		for _, c := range cookies {
			req.AddCookie(c)
		}
		return rig.do(req, 7809)
	}
	own := &http.Cookie{Name: auth.CookieName, Value: postizSession}
	refused := []struct {
		name string
		rec  *httptest.ResponseRecorder
	}{
		{"no session", page("localhost:7809")},
		{"an unknown session", page("localhost:7809", &http.Cookie{Name: auth.CookieName, Value: "not-a-session"})},
		{"another host name", page("127.0.0.1:7809", own)},
	}
	for _, tt := range refused {
		if tt.rec.Code < 400 || strings.Contains(tt.rec.Body.String(), "postiz page") {
			t.Errorf("%s: = %d %q, want refused before Postiz", tt.name, tt.rec.Code, tt.rec.Body)
		}
	}
	if len(rig.postiz.cookies) != 0 {
		t.Fatalf("Postiz was reached %d times without a session", len(rig.postiz.cookies))
	}

	rec = page("localhost:7809", own, &http.Cookie{Name: "auth", Value: "postiz-session"})
	if rec.Code != http.StatusOK || rec.Body.String() != "postiz page" {
		t.Fatalf("with the session = %d %q, want Postiz's page", rec.Code, rec.Body)
	}
	if got := rig.postiz.cookies[0]; got != "auth=postiz-session" {
		t.Errorf("Postiz got cookies %q, want only its own", got)
	}
	if c := sessionCookie(rec); c != nil {
		t.Errorf("Postiz set %s; outreach's session cookie never comes from Postiz", c)
	}

	// The same session expires with the account's sessions.
	rig.clock.Advance(31 * 24 * time.Hour)
	if rec := page("localhost:7809", own); rec.Code < 400 {
		t.Errorf("after the session expired = %d, want refused", rec.Code)
	}
}

// On a server the proxy sends Postiz's domain to the same listener, which
// holds it to that domain and a session as on a computer.
func TestPostizListenerOnAServerNeedsThatDomainsSession(t *testing.T) {
	rig := newPostizRig(t, "https://outreach-postiz.example.com")
	own := sessionCookie(rig.redeem(rig.open(t), "outreach-postiz.example.com", 7809))
	page := func(host string, c *http.Cookie) int {
		req := httptest.NewRequest(http.MethodGet, "/launches", nil)
		req.Host = host
		if c != nil {
			req.AddCookie(c)
		}
		return rig.do(req, 7809).Code
	}
	if got := page("outreach-postiz.example.com", nil); got != http.StatusUnauthorized {
		t.Errorf("no session = %d, want 401", got)
	}
	if got := page("outreach.example.com", own); got != http.StatusForbidden {
		t.Errorf("the app's domain = %d, want 403", got)
	}
	if got := page("outreach-postiz.example.com", own); got != http.StatusOK || len(rig.postiz.cookies) != 1 {
		t.Errorf("with the session = %d, Postiz reached %d times; want 200 once", got, len(rig.postiz.cookies))
	}
}

func TestAppListenerNeverReachesPostiz(t *testing.T) {
	rig := newPostizRig(t, "http://localhost:7809")
	req := httptest.NewRequest(http.MethodGet, "/launches", nil)
	req.Host = "localhost:7809"
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: rig.session})
	if rec := rig.do(req, 7878); strings.Contains(rec.Body.String(), "postiz page") {
		t.Error("a request on 7878 reached Postiz; only the 7809 listener passes requests on")
	}
}
