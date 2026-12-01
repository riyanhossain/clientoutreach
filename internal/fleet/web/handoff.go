package web

import (
	"crypto/rand"
	"net/http"
	"time"

	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// handoffTTL is how long a token from "Open the publisher" stays good.
const handoffTTL = 60 * time.Second

// handoffURL is where "Open the publisher" sends the browser, token last.
const handoffURL = "http://" + publisherHost + ":" + publisherPort + "/owner-handoff?t="

// ownerCookieMaxAge is the lifetime web.Gate gives the owner cookie: 400
// days, the most browsers keep.
const ownerCookieMaxAge = 400 * 24 * 60 * 60

// openPublisher sends the owner's browser to the publisher's own host
// (invariant R5-7). The owner cookie on 127.0.0.1 is not sent to localhost,
// and the key never goes in a URL, so the browser carries a one-time token
// instead, kept only in memory.
func (s *server) openPublisher(w http.ResponseWriter, r *http.Request) {
	token := rand.Text()
	now := s.clock.Now()
	s.mu.Lock()
	for t, expiry := range s.handoffs {
		if !now.Before(expiry) {
			delete(s.handoffs, t)
		}
	}
	s.handoffs[token] = now.Add(handoffTTL)
	s.mu.Unlock()
	http.Redirect(w, r, handoffURL+token, http.StatusSeeOther)
}

// ownerHandoff answers /owner-handoff on the publisher's port ahead of
// web.Gate, since the browser holds no owner cookie for localhost yet. A
// token from openPublisher, used once within handoffTTL, sets that cookie;
// any other request to it gets 403 and nothing. It never reaches Postiz.
func (s *server) ownerHandoff(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/owner-handoff" || !onPublisherPort(r.Host) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet || !s.useHandoff(r.URL.Query().Get("t")) {
			http.Error(w, "Forbidden: this link to the publisher has expired. Open the publisher again from the fleet's Publishing screen.", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: dashboard.OwnerCookie, Value: key, Path: "/", MaxAge: ownerCookieMaxAge,
			HttpOnly: true, SameSite: http.SameSiteStrictMode})
		// A redirect would keep the navigation cross-site, from 127.0.0.1, and
		// the browser would not send the Strict cookie it has just stored.
		continuePage(w, r, "/")
	})
}

// useHandoff reports whether token is one openPublisher made that has not
// expired, and forgets it either way.
func (s *server) useHandoff(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry, ok := s.handoffs[token]
	delete(s.handoffs, token)
	return ok && s.clock.Now().Before(expiry)
}
