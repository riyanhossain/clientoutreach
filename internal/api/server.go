// Package api is the JSON API the web app reads and changes data through,
// and serves the app itself, on the one listener (architecture-web §9).
package api

import (
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// Agents finds a running agent by its ID; host.Host satisfies it.
type Agents interface {
	Agent(id string) (*app.App, bool)
}

// Deps are what the API serves from. Gate is auth.Gate, Auth is the
// auth.Service whose sign-in routes stay outside it, and UI is the built app.
type Deps struct {
	Agents     Agents
	Host       Lifecycle
	Publishing Publishing
	Registry   *fleet.Store
	Gate       func(http.Handler) http.Handler
	Auth       interface{ Routes(*http.ServeMux) }
	UI         fs.FS
	Clock      clock.Clock
	Version    string
	// PublicURL is OUTREACH_PUBLIC_URL: the app's address on a server, and
	// empty on a computer.
	PublicURL string

	// The browser environments (CO-166). BrowserKeys[n-1] is browser-n's view
	// key, which never leaves the server; a nil ViewTransport is the default.
	Browsers      Browsers
	BrowserKeys   [5]string
	ViewTransport http.RoundTripper

	// Sessions issues Postiz's host its own session at the hand-off.
	// PostizURL is Postiz's public origin (OUTREACH_POSTIZ_PUBLIC_URL) and
	// PostizUI its address inside the stack (OUTREACH_POSTIZ_UI).
	Sessions  Sessions
	PostizURL string
	PostizUI  string
}

type server struct {
	Deps
	handoffs handoffs
}

// New returns the service's one handler: sign-in, /healthz and the app's
// files outside the gate, and every other /api/ route behind it (R8-3).
func New(d Deps) http.Handler {
	s := &server{Deps: d}
	api := http.NewServeMux()
	s.routes(api)
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		notFound(w, "no_such_route", "There is no such API route.")
	})

	mux := http.NewServeMux()
	d.Auth.Routes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	mux.Handle("/api/", d.Gate(api))
	mux.HandleFunc("GET "+handoffPath, s.handoff)
	mux.Handle("/", appFiles(d.UI))
	return s.postiz(safeHeaders(mux, strings.HasPrefix(d.PublicURL, "https://")))
}

// safeHeaders adds the security headers to every answer of next. Postiz's
// own answers keep the headers Postiz chose.
func safeHeaders(next http.Handler, https bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// A browser ignores this header over plain HTTP, and on a computer the
		// app is plain HTTP on 127.0.0.1, so it is sent only on a server.
		if https {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// agent resolves the route's {id} to that agent's instance, so the handler
// touches only that agent (R8-1).
func (s *server) agent(h func(w http.ResponseWriter, r *http.Request, a *app.App, svc app.Services)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := s.Agents.Agent(r.PathValue("id"))
		if !ok {
			notFound(w, "no_such_agent", "There is no agent with this ID.")
			return
		}
		h(w, r, a, a.Services())
	}
}

// appFiles serves a file of the app when there is one, and index.html for
// every other path, so the app's own router answers deep links. Built assets
// have hashed names and never change; index.html names the current ones.
func appFiles(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(ui, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, ui, "index.html")
	})
}
