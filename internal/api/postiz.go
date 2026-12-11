package api

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

// postizPort is the listener that passes the owner's requests to Postiz on its
// own host name (R5-7): localhost:7809 on a computer, and on a server the
// Postiz domain, which the proxy sends here.
const postizPort = "7809"

// onPostizListener reports whether r came in on the 7809 listener. It reads
// the address the connection reached, which the client cannot choose.
func onPostizListener(r *http.Request) bool {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return false
	}
	_, port, err := net.SplitHostPort(addr.String())
	return err == nil && port == postizPort
}

// postiz answers a request on the 7809 listener and passes any other to app.
// The hand-off goes to app's own route; everything else reaches Postiz only
// on Postiz's host name and with a valid session.
func (s *server) postiz(app http.Handler) http.Handler {
	proxy := postizProxy(s.PostizUI)
	host := ""
	if u, err := url.Parse(s.PostizURL); err == nil {
		host = u.Host
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !onPostizListener(r) || r.URL.Path == handoffPath {
			app.ServeHTTP(w, r)
			return
		}
		if host == "" || !strings.EqualFold(r.Host, host) {
			http.Error(w, "The publisher opens only at "+s.PostizURL+". Open it from Outreach's Publishing screen.",
				http.StatusForbidden)
			return
		}
		ok, err := s.signedIn(r)
		if err != nil {
			internalError(w, r, err)
			return
		}
		if !ok {
			http.Error(w, "Sign in to Outreach, then open the publisher from its Publishing screen.", http.StatusUnauthorized)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// signedIn reports whether any of r's session cookies is a valid session, so
// one planted beside the real one cannot lock the owner out.
func (s *server) signedIn(r *http.Request) (bool, error) {
	for _, c := range r.CookiesNamed(auth.CookieName) {
		if ok, err := s.Sessions.Session(r.Context(), c.Value); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// postizProxy passes requests to Postiz's interface at uiURL, or says
// publishing is off when it is not installed or Postiz does not answer.
// WebSocket upgrades pass through ReverseProxy as they are.
func postizProxy(uiURL string) http.Handler {
	target, err := url.Parse(uiURL)
	if uiURL == "" || err != nil {
		return http.HandlerFunc(postizOff)
	}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// The browser's Host and Origin match Postiz's FRONTEND_URL.
			pr.Out.Host = pr.In.Host
			withoutSessionCookie(pr.Out.Header)
		},
		ModifyResponse: func(resp *http.Response) error {
			dropSessionSetCookie(resp.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) { postizOff(w, r) },
	}
}

func postizOff(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "Publishing is off. Turn it on from Outreach's Publishing screen.", http.StatusServiceUnavailable)
}

// withoutSessionCookie removes outreach's session cookie from h and keeps
// every other cookie exactly as the browser sent it, Postiz's among them: the
// session never reaches Postiz (R5-7).
func withoutSessionCookie(h http.Header) {
	var kept []string
	for _, line := range h.Values("Cookie") {
		for _, c := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(c, "=")
			if c = strings.TrimSpace(c); c != "" && strings.TrimSpace(name) != auth.CookieName {
				kept = append(kept, c)
			}
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

// dropSessionSetCookie keeps Postiz from setting outreach's session cookie in
// the browser; its own cookies pass.
func dropSessionSetCookie(h http.Header) {
	lines := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	for _, line := range lines {
		if name, _, _ := strings.Cut(line, "="); strings.TrimSpace(name) != auth.CookieName {
			h.Add("Set-Cookie", line)
		}
	}
}
