// Package web serves the owner's dashboard on the loopback interface: the
// page frame, the screens and the global pause switch.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Everything a page loads is embedded, so no page load leaves the machine.
// VERSIONS.md and OFL.txt stay beside the files in the repository.
var (
	//go:embed templates
	templateFS embed.FS
	//go:embed static/app.css static/htmx.min.js static/*.woff2
	staticFS embed.FS
)

// shutdownTimeout is how long in-flight requests get to finish on shutdown.
const shutdownTimeout = 5 * time.Second

// Server is the dashboard.
type Server struct {
	d       Deps
	handler http.Handler
}

// New returns the dashboard over d.
func New(d Deps) *Server {
	s := &Server{d: d}
	mux := http.NewServeMux()
	s.routes(mux)
	s.handler = Gate(d.OwnerKey, mux)
	return s
}

// Handler returns the dashboard's routes behind the origin check.
func (s *Server) Handler() http.Handler { return s.handler }

// ListenAndServe serves the dashboard on addr until ctx ends, then lets
// in-flight requests finish. An address that is not loopback is refused
// (architecture §9, invariant 7), unless the server runs in a container,
// where the host's port mapping decides who can reach it.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !(s.d.Container || isLoopback(host)) {
		return fmt.Errorf("dashboard address %q: must be a loopback host and port, such as 127.0.0.1:7878", addr)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	srv := &http.Server{Handler: s.handler, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("serving dashboard: %w", err)
	case <-ctx.Done():
	}
	// ctx is already done, so shutdown gets its own deadline.
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stopCtx); err != nil {
		return fmt.Errorf("stopping dashboard: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving dashboard: %w", err)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}
