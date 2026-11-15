package web

import (
	"net"
	"net/http"
	"net/url"
)

// checkOrigin refuses a POST unless the browser says it came from a page of
// this dashboard, so another site open in the browser cannot trigger an
// action (architecture §8).
func checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !sameOrigin(r) {
			http.Error(w, "Forbidden: this request did not come from the dashboard.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin reports whether the Origin header, or the Referer when Origin is
// absent, names this server's host and port. The Host must also be a loopback
// name: a page on another domain that re-resolves to 127.0.0.1 would
// otherwise match itself.
func sameOrigin(r *http.Request) bool {
	source := r.Header.Get("Origin")
	if source == "" {
		source = r.Referer()
	}
	u, err := url.Parse(source)
	if err != nil || u.Host != r.Host {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	return err == nil && isLoopback(host)
}
