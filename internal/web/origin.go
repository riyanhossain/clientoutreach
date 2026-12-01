package web

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// OwnerCookie is the cookie that carries a service's owner key
// (architecture-fleet §3). The fleet's proxy sets it, with bot n's key, on
// every request it passes to bot n's dashboard.
const OwnerCookie = "outreach_owner"

// ownerCookieMaxAge is the longest lifetime browsers keep (Chrome caps a
// cookie at 400 days), so the owner needs their link again only in a new
// browser.
const ownerCookieMaxAge = 400 * 24 * 60 * 60

// withoutKey is what a browser without the owner key reads: plain words, no
// container names or file paths.
const withoutKey = "This page opens only in the browser of the person who set up Outreach, " +
	"after they open their own link once. To get that link, go to the computer where Outreach runs, " +
	"open a terminal in the Outreach folder and paste the line under \"Open the screens again\" in the install guide. " +
	"Then open the link it prints in this browser."

// Gate is the one gate in front of every screen of the fleet and of every
// instance (architecture-fleet invariant 14): this machine only, the owner's
// key, and same-origin for changes, websockets included. No handler decides
// for itself who may see it. With an empty key, as in version 1, there is no
// key to check.
//
// The Host must be a loopback name, so a page on another domain that
// re-resolves to 127.0.0.1 (DNS rebinding) can neither read the dashboard nor
// match itself as the origin. A POST, and any protocol upgrade such as a
// websocket, must also come from a page of this dashboard, so another site
// open in the browser cannot trigger an action (architecture §8) or open the
// remote view (architecture-fleet §16.6). /healthz and /fleet/v1/ skip the
// gate, so Docker and the fleet can reach them by the container's name:
// /healthz reveals only the version, and every /fleet/v1/ call needs the
// bot's own token instead (architecture-fleet §7).
func Gate(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/fleet/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		// No screen is ever framed: a bot's page is same-site with the
		// fleet's, so framing is the one way left to trick the owner's click.
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || !isLoopback(host) {
			http.Error(w, "Forbidden: the dashboard answers only on its loopback address.", http.StatusForbidden)
			return
		}
		if key != "" && r.Method == http.MethodGet && r.URL.Query().Has("key") {
			exchangeKey(w, r, key)
			return
		}
		if key != "" && !hasKey(r, key) {
			http.Error(w, withoutKey, http.StatusForbidden)
			return
		}
		if (r.Method == http.MethodPost || r.Header.Get("Upgrade") != "") && !sameOrigin(r) {
			http.Error(w, "Forbidden: this request did not come from the dashboard.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// exchangeKey answers the owner's link. When its key is this service's, the
// browser gets the key as a cookie; either way it goes at once to the same
// page without the key, so no address the browser keeps carries one.
func exchangeKey(w http.ResponseWriter, r *http.Request, key string) {
	q := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("key")), []byte(key)) == 1 {
		http.SetCookie(w, &http.Cookie{Name: OwnerCookie, Value: key, Path: "/", MaxAge: ownerCookieMaxAge,
			HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	q.Del("key")
	// One leading slash keeps the redirect on this server; "//host" would leave it.
	to := "/" + strings.TrimLeft(r.URL.EscapedPath(), "/")
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusSeeOther)
}

// hasKey reports whether one of the request's owner cookies holds key. Every
// one is checked, so a cookie a page planted beside the real one cannot lock
// the owner out.
func hasKey(r *http.Request, key string) bool {
	for _, c := range r.CookiesNamed(OwnerCookie) {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(key)) == 1 {
			return true
		}
	}
	return false
}

// sameOrigin reports whether the Origin header, or the Referer when Origin is
// absent, names this server's host and port.
func sameOrigin(r *http.Request) bool {
	source := r.Header.Get("Origin")
	if source == "" {
		source = r.Referer()
	}
	u, err := url.Parse(source)
	return err == nil && u.Host == r.Host
}
