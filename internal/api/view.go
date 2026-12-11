package api

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// viewKeyHeader carries a browser's view key; its noVNC refuses any request
// without it (deploy/browser).
const viewKeyHeader = "X-Outreach-View-Key"

// passView passes the remote view's websocket, behind the session, to
// environment slot's websockify on browser-<slot>:6080, and nothing else: the
// view's client is bundled in the app, so a compromised browser container can
// never run script on the app's origin. The websocket holds the environment
// for the owner while it is open, so agents wait (R6-2); its stream is passed
// through and never read (R6-8).
func (s *server) passView(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		notFound(w, "no_such_route", "There is no such API route.")
		return
	}
	release, err := s.Browsers.OpenView(r.Context(), slot)
	if err != nil {
		internalError(w, r, err)
		return
	}
	defer release()
	s.browserView(slot).ServeHTTP(w, r)
}

// browserView adds the browser's view key here, server-side, in place of
// anything the owner's browser sent: the key never reaches the owner's
// browser, and the owner's session cookie never reaches the browser.
func (s *server) browserView(slot int) http.Handler {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("browser-%d:6080", slot)}
	key := s.BrowserKeys[slot-1]
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path, pr.Out.URL.RawPath = "/websockify", ""
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Referer")
			pr.Out.Header.Set(viewKeyHeader, key)
		},
		// Nothing the browser answers sets a cookie in the owner's browser.
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		Transport: s.ViewTransport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeError(w, http.StatusServiceUnavailable, apiError{Code: "browser_stopped", Message: "This browser is stopped."})
		},
	}
}
