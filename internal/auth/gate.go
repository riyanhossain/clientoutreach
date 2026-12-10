package auth

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// Gate is the one gate in front of every data route (R8-3): it answers 401
// signed_out without a valid session, and 403 cross_origin to a change, or a
// websocket such as the browser's remote view, from a page of another origin.
// No page behind it is ever framed or cached.
func (s *Service) Gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.refused(w, r, changes(r.Method) || r.Header.Get("Upgrade") != "") {
			return
		}
		token, err := s.sessionToken(r)
		if err != nil {
			fail(w, r, err)
			return
		}
		if token == "" {
			writeError(w, http.StatusUnauthorized, "signed_out")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refused sets the headers every answer carries, and answers 403 cross_origin
// when check is set and r's Origin is not one of the app's own.
func (s *Service) refused(w http.ResponseWriter, r *http.Request, check bool) bool {
	h := w.Header()
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	if check && !slices.Contains(s.origins, r.Header.Get("Origin")) {
		writeError(w, http.StatusForbidden, "cross_origin")
		return true
	}
	return false
}

// changes reports whether method is one that changes something.
func changes(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// sessionToken returns the request's valid session token, or "" without one.
// Every session cookie is tried, so one a page planted beside the real one
// cannot lock the owner out.
func (s *Service) sessionToken(r *http.Request) (string, error) {
	for _, c := range r.CookiesNamed(CookieName) {
		ok, err := s.Session(r.Context(), c.Value)
		if err != nil || ok {
			return c.Value, err
		}
	}
	return "", nil
}

// ClientAddr is the address sign-in throttling counts against. On a server
// (PublicURL set), a request from a private or loopback address came through
// the proxy, whose X-Forwarded-For hop is the client; anyone else could write
// that header, so otherwise it is the connection's address.
func ClientAddr(r *http.Request, cfg Config) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if cfg.PublicURL == "" || err != nil || !(ip.Unmap().IsPrivate() || ip.Unmap().IsLoopback()) {
		return host
	}
	// The proxy appends the hop it saw last, after anything the client sent.
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if last := strings.TrimSpace(hops[len(hops)-1]); last != "" {
		return last
	}
	return host
}

// writeJSON answers v as JSON with status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is sent; a failed write means the client has gone.
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers {"error": {"code": code}} with status.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

// fail logs err and answers 500. err never carries a password, token or code.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "auth request failed", "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal")
}
