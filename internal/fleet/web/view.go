package web

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// viewKeyHeader carries a browser's view key; its view refuses any request
// without it (deploy/browser, CO-110).
const viewKeyHeader = "X-Outreach-View-Key"

// remoteView is the view page: the browser's screen in the fleet's frame.
type remoteView struct {
	Slot     int
	Name     string
	Networks string // the accounts to sign in to, "LinkedIn"
	Waiting  string // "Invoicing app launch waits until you press Done."
	Running  bool
}

// viewPage shows environment slot's browser screen; the page's script opens
// the websocket that holds the environment (architecture-fleet §16.6).
func (s *server) viewPage(w http.ResponseWriter, r *http.Request) {
	p, e, ok := s.loadEnv(w, r)
	if !ok {
		return
	}
	labels := make([]string, 0, len(e.Accounts))
	for _, acc := range e.Accounts {
		labels = append(labels, networkLabel(acc.Network))
	}
	v := remoteView{Slot: e.Slot, Name: e.Name, Networks: joinList(labels), Running: e.Container == "running"}
	switch len(e.Bots) {
	case 0:
	case 1:
		v.Waiting = botNamesOf(e.Bots, p.rows) + " waits until you press Done."
	default:
		v.Waiting = botNamesOf(e.Bots, p.rows) + " wait until you press Done."
	}
	s.render(w, r, p, "environments", "view", v)
}

// passView passes the view's files and websocket to environment slot's
// browser. A websocket holds the environment for the owner while it is open,
// so bots wait (R6-2); its stream is passed through and never read (R6-8).
func (s *server) passView(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlotParam(w, r)
	if !ok {
		return
	}
	if r.Header.Get("Upgrade") != "" {
		release, err := s.app.OpenView(r.Context(), slot)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer release()
	}
	s.views[slot-1].ServeHTTP(w, r)
}

// browserView passes the owner's requests under /environments/{slot}/view/ to
// browser-slot's view on 6080 through rt. Cookies are shared by every port of
// a host, so the browser gets its view key instead of the owner's cookies,
// and nothing it answers sets a cookie in the owner's browser (§16.6).
func browserView(slot int, key string, rt http.RoundTripper) http.Handler {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("browser-%d:6080", slot)}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path, pr.Out.URL.RawPath = "/"+pr.In.PathValue("path"), ""
			pr.Out.Header.Del("Cookie")
			// A Referer can name the owner's link, key included, from before
			// web.Gate's redirect.
			pr.Out.Header.Del("Referer")
			pr.Out.Header.Set(viewKeyHeader, key)
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		Transport: rt,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "This browser is stopped.", http.StatusServiceUnavailable)
		},
	}
}
