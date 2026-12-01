package web

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// publisherPort carries the publisher's own screens (architecture-fleet
// §15.1). Compose publishes it on the fleet's listener, like every bot's port,
// so Postiz never receives the browser's cookies itself (invariant R5-7).
const publisherPort = "7809"

// publisherHost is the publisher's own host name (invariant R5-7). Postiz's
// sign-in cookies are readable by script, and cookies ignore ports, so no
// page on 127.0.0.1, a bot's above all, may ever share a host with them.
const publisherHost = "localhost"

const publishingOffText = "Publishing is off. Turn it on from the fleet."

func onPublisherPort(host string) bool {
	_, port, err := net.SplitHostPort(host)
	return err == nil && port == publisherPort
}

// hostPerPort refuses a request whose Host names the wrong host for its
// port, before anything is answered or passed on: the publisher's port takes
// only localhost, and every other port never takes it. web.Gate's loopback
// rule still applies after this.
func hostPerPort(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, _ := net.SplitHostPort(r.Host)
		switch {
		case port == publisherPort && host != publisherHost:
			http.Error(w, "Forbidden: the publisher opens only at localhost:7809. Open it from the fleet's Publishing screen.", http.StatusForbidden)
		case port != publisherPort && host == publisherHost:
			http.Error(w, "Forbidden: the fleet and its bots open only at 127.0.0.1, never at localhost.", http.StatusForbidden)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// byPublisherPort sends a request for the publisher's port to Postiz and any
// other to next. As on a bot's port, the fleet answers /healthz itself and
// never passes on /fleet/v1/, the two paths web.Gate lets through.
func byPublisherPort(app App, rt http.RoundTripper, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !onPublisherPort(r.Host):
			next.ServeHTTP(w, r)
		case r.URL.Path == "/healthz":
			healthz(w, r)
		case strings.HasPrefix(r.URL.Path, "/fleet/v1/"):
			http.NotFound(w, r)
		default:
			publisher(app.Publisher().UIURL(), rt).ServeHTTP(w, r)
		}
	})
}

// publisher passes the owner's requests to Postiz's interface at uiURL
// through rt, or says publishing is off when it is not installed or Postiz
// does not answer. WebSocket upgrades pass through ReverseProxy as they are.
func publisher(uiURL string, rt http.RoundTripper) http.Handler {
	target, err := url.Parse(uiURL)
	if uiURL == "" || err != nil {
		return http.HandlerFunc(publishingOff)
	}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// The browser's Host and Origin match Postiz's FRONTEND_URL.
			pr.Out.Host = pr.In.Host
			withoutOwnerCookie(pr.Out.Header)
		},
		ModifyResponse: func(resp *http.Response) error {
			dropOwnerSetCookie(resp.Header)
			return nil
		},
		Transport:    rt,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) { publishingOff(w, r) },
	}
}

func publishingOff(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, publishingOffText, http.StatusServiceUnavailable)
}

// withoutOwnerCookie removes the owner cookie from h and keeps every other
// cookie exactly as the browser sent it, Postiz's session among them.
func withoutOwnerCookie(h http.Header) {
	var kept []string
	for _, line := range h.Values("Cookie") {
		for _, c := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(c, "=")
			if c = strings.TrimSpace(c); c != "" && strings.TrimSpace(name) != dashboard.OwnerCookie {
				kept = append(kept, c)
			}
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

// dropOwnerSetCookie keeps Postiz from setting or replacing the owner cookie
// in the browser; its own cookies pass.
func dropOwnerSetCookie(h http.Header) {
	lines := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	for _, line := range lines {
		if name, _, _ := strings.Cut(line, "="); strings.TrimSpace(name) != dashboard.OwnerCookie {
			h.Add("Set-Cookie", line)
		}
	}
}
