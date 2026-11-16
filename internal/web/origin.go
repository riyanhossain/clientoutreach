package web

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Gate is the one gate in front of every screen of the fleet and of every
// instance (architecture-fleet invariant 14): today, this machine only, and
// same-origin for changes. No handler decides for itself who may see it.
func Gate(next http.Handler) http.Handler { return checkOrigin(next) }

// checkOrigin guards every request. The Host must be a loopback name, so a
// page on another domain that re-resolves to 127.0.0.1 (DNS rebinding) can
// neither read the dashboard nor match itself as the origin. A POST must also
// come from a page of this dashboard, so another site open in the browser
// cannot trigger an action (architecture §8). /healthz and /fleet/v1/ skip
// the check, so Docker and the fleet can reach them by the container's name:
// /healthz reveals only the version, and every /fleet/v1/ call needs the
// fleet's token instead (architecture-fleet §7).
func checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/fleet/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || !isLoopback(host) {
			http.Error(w, "Forbidden: the dashboard answers only on its loopback address.", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && !sameOrigin(r) {
			http.Error(w, "Forbidden: this request did not come from the dashboard.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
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
