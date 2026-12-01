package web

import (
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
)

// returnPage continues a network's sign-in return once, from the publisher's
// own origin. It is fixed: the one value in it is the escaped relative target.
var returnPage = template.Must(template.New("return").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0; url={{.}}"><title>Back to the publisher</title></head>
<body><p>Taking you back to the publisher. <a href="{{.}}">Continue</a></p></body></html>
`))

// signInReturn lets Mastodon's and LinkedIn's sign-in return reach Postiz for
// the owner (architecture-fleet §15.6: the one exemption from web.Gate, still
// behind the bot-address refusal and the loopback Host rule). The network
// sends the browser back with a cross-site redirect, which carries no
// SameSite=Strict owner cookie. That one request gets a fixed page that loads
// the same address again from 127.0.0.1:7809 itself; the browser then sends
// the owner cookie and web.Gate judges it as usual. The reload is
// same-origin, so it never gets this page again, and Postiz's one-time state
// survives the first request because nothing here calls Postiz.
func signInReturn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != http.MethodGet || !onPublisherPort(r.Host) || !loopbackHost(r.Host) || r.Header.Get("Sec-Fetch-Site") != "cross-site" ||
			(path != "/integrations/social/mastodon" && path != "/integrations/social/linkedin") {
			next.ServeHTTP(w, r)
			return
		}
		// Relative, from the fixed path: the query cannot name another host.
		target := path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		if err := returnPage.Execute(w, target); err != nil {
			slog.DebugContext(r.Context(), "browser went away mid-page", "path", path, "err", err)
		}
	})
}

// loopbackHost applies web.Gate's loopback rule to the Host, so a page on
// another domain that re-resolves to 127.0.0.1 never gets the bounce.
func loopbackHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}
