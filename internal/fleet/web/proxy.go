package web

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// botPortBase puts bot n's dashboard on port 7800+n of the owner's machine
// (architecture-fleet §2). Compose publishes those ports on the fleet, so the
// owner's browser only ever talks to the fleet: cookies are shared by every
// port of a host, and a bot that received the browser's requests would
// receive its keys.
const botPortBase = 7800

// Keys are the owner and browser view keys (architecture-fleet §2, §16.2):
// Fleet is the one the owner's browser holds for every screen, Bots[n-1] is
// the one the fleet passes to bot n's dashboard, and Browsers[n-1] is the
// view key the fleet sends to browser-n.
type Keys struct {
	Fleet    string
	Bots     [maxBots]string
	Browsers [5]string
}

// botSlot returns the slot whose dashboard port the Host names, or 0 for the
// main screen. A forged Host only picks which screen to ask for: every one
// needs the fleet's key.
func botSlot(host string) int {
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= botPortBase || n > botPortBase+maxBots {
		return 0
	}
	return n - botPortBase
}

// byPort sends a request for a bot's port to that bot's dashboard and any
// other to the main screen. On a bot's port the fleet answers /healthz itself
// and never passes on /fleet/v1/: that API is between the fleet and the bot.
func byPort(screen http.Handler, bots [maxBots]http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slot := botSlot(r.Host)
		switch {
		case slot == 0:
			screen.ServeHTTP(w, r)
		case r.URL.Path == "/healthz":
			healthz(w, r)
		case strings.HasPrefix(r.URL.Path, "/fleet/v1/"):
			http.NotFound(w, r)
		default:
			bots[slot-1].ServeHTTP(w, r)
		}
	})
}

// botDashboard passes the owner's requests to the dashboard of the bot in
// slot, which listens on 7878 under its container's name, through rt.
func botDashboard(slot int, key string, rt http.RoundTripper) http.Handler {
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("bot-%d:7878", slot)}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// The bot's own gate judges the browser's Host and Origin as before.
			pr.Out.Host = pr.In.Host
			// The browser's cookies hold the fleet's key; the bot gets only its own.
			pr.Out.Header.Del("Cookie")
			pr.Out.AddCookie(&http.Cookie{Name: dashboard.OwnerCookie, Value: key})
		},
		// A bot cannot set or replace a cookie in the owner's browser.
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		Transport: rt,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "This bot is stopped. Start it from the fleet.", http.StatusServiceUnavailable)
		},
	}
}
