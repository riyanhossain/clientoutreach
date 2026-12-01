package web

import (
	"html/template"
	"log/slog"
	"net/http"
)

// returnPage continues a network's sign-in return once, from the publisher's
// own origin. It is fixed: the one value in it is the escaped relative target.
var returnPage = template.Must(template.New("return").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0; url={{.}}"><title>Back to the publisher</title></head>
<body><p>Taking you back to the publisher. <a href="{{.}}">Continue</a></p></body></html>
`))

// signInReturn lets Mastodon's and LinkedIn's sign-in return reach Postiz for
// the owner (architecture-fleet §15.6: the one exemption from web.Gate, still
// behind the bot-address refusal and the publisher's host rule). The network
// sends the browser back with a cross-site redirect, which carries no
// SameSite=Strict owner cookie. That one request gets a fixed page that loads
// the same address again from localhost:7809 itself; the browser then sends
// the owner cookie and web.Gate judges it as usual. The reload is
// same-origin, so it never gets this page again, and Postiz's one-time state
// survives the first request because nothing here calls Postiz.
func signInReturn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != http.MethodGet || !onPublisherPort(r.Host) || r.Header.Get("Sec-Fetch-Site") != "cross-site" ||
			(path != "/integrations/social/mastodon" && path != "/integrations/social/linkedin") {
			next.ServeHTTP(w, r)
			return
		}
		// Relative, from the fixed path: the query cannot name another host.
		target := path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		continuePage(w, r, target)
	})
}

// continuePage answers with returnPage, which loads target from this page's
// own origin. Unlike a redirect, that next request is same-site, so it
// carries the SameSite=Strict owner cookie; and it sends no Referer, so the
// address of this page goes no further.
func continuePage(w http.ResponseWriter, r *http.Request, target string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if err := returnPage.Execute(w, target); err != nil {
		slog.DebugContext(r.Context(), "browser went away mid-page", "path", r.URL.Path, "err", err)
	}
}
