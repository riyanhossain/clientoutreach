package api

import (
	"context"
	"crypto/rand"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

// handoffTTL is how long a link from GET /api/publishing/open stays good.
const handoffTTL = 60 * time.Second

// handoffPath answers on Postiz's own host, through the 7809 listener.
const handoffPath = "/__outreach/handoff"

// Sessions issues and checks sign-in sessions; auth.Service satisfies it.
type Sessions interface {
	IssueSession(ctx context.Context, host string) (string, error)
	Session(ctx context.Context, token string) (bool, error)
}

// handoffs are the one-time tokens of links not yet followed, kept only in
// memory: a restart forgets them, and the owner opens the publisher again.
type handoffs struct {
	mu     sync.Mutex
	expiry map[string]time.Time
}

// openPublishing sends the signed-in owner to Postiz's own host name (R5-7).
// The app's session cookie is not sent there, and a session never goes in a
// URL, so the browser carries a one-time token instead.
func (s *server) openPublishing(w http.ResponseWriter, r *http.Request) {
	token := rand.Text()
	now := s.Clock.Now()
	s.handoffs.mu.Lock()
	maps.DeleteFunc(s.handoffs.expiry, func(_ string, expiry time.Time) bool { return !now.Before(expiry) })
	if s.handoffs.expiry == nil {
		s.handoffs.expiry = map[string]time.Time{}
	}
	s.handoffs.expiry[token] = now.Add(handoffTTL)
	s.handoffs.mu.Unlock()
	http.Redirect(w, r, s.PostizURL+handoffPath+"?token="+token, http.StatusSeeOther)
}

// handoff spends a token from openPublishing on Postiz's host: it issues a
// session for that host, sets it as a host-only cookie and goes on to Postiz.
// Any other request gets 403 and no cookie.
func (s *server) handoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u, err := url.Parse(s.PostizURL)
	// The token is spent first, so one that reached the wrong host is gone.
	if !s.useHandoff(r.URL.Query().Get("token")) || err != nil || u.Host == "" || !strings.EqualFold(r.Host, u.Host) {
		http.Error(w, "This link to the publisher has expired. Open the publisher again from Outreach's Publishing screen.",
			http.StatusForbidden)
		return
	}
	token, err := s.Sessions.IssueSession(r.Context(), strings.ToLower(u.Host))
	if err != nil {
		internalError(w, r, err)
		return
	}
	// No MaxAge: the browser forgets it when it closes, and the owner opens
	// the publisher again from the app.
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: u.Scheme == "https"})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// useHandoff reports whether token is one openPublishing made that has not
// expired, and forgets it either way.
func (s *server) useHandoff(token string) bool {
	s.handoffs.mu.Lock()
	defer s.handoffs.mu.Unlock()
	expiry, ok := s.handoffs.expiry[token]
	delete(s.handoffs.expiry, token)
	return ok && s.Clock.Now().Before(expiry)
}
