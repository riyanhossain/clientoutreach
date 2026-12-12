package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/searxng"
	"github.com/riyanhossain/clientoutreach/internal/verify"
	webui "github.com/riyanhossain/clientoutreach/web"
)

// serve runs the one service until SIGINT or SIGTERM (architecture-web §5).
func serve() error {
	slog.SetDefault(slog.New(host.LogHandler(slog.NewJSONHandler(os.Stderr, nil))))

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	cfg.Version = version
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", cfg.Addr, err)
	}
	// Postiz's own port on a computer (R5-7), on the same address as the app.
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return fmt.Errorf("reading the address %s: %w", cfg.Addr, err)
	}
	postizAddr := net.JoinHostPort(host, "7809")
	postizLn, err := net.Listen("tcp", postizAddr)
	if err != nil {
		return errors.Join(fmt.Errorf("listening on %s: %w", postizAddr, err), ln.Close())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runService(ctx, cfg, os.Getenv("OUTREACH_PUBLIC_URL"), ln, postizLn)
}

// runService runs, on ln and the other listeners until ctx is cancelled, the
// registry and the sign-in database in cfg's data directory, every agent, what
// remains of the fleet service, and the API with the app. publicURL is
// OUTREACH_PUBLIC_URL.
func runService(ctx context.Context, cfg config.Config, publicURL string, ln net.Listener, more ...net.Listener) (err error) {
	defer ln.Close()
	for _, l := range more {
		defer l.Close()
	}
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	keys, err := browserKeys(cfg.Container)
	if err != nil {
		return err
	}
	reg, err := fleet.Open(ctx, filepath.Join(cfg.DataDir, "outreach.db"), clock.Real{})
	if err != nil {
		return fmt.Errorf("opening the registry: %w", err)
	}
	defer func() { err = errors.Join(err, reg.Close()) }()
	signIn, err := auth.Open(ctx, filepath.Join(cfg.DataDir, "auth.db"), clock.Real{}, auth.Config{PublicURL: publicURL})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, signIn.Close()) }()
	if err := logSetupLink(ctx, signIn); err != nil {
		return err
	}

	browsers := newFleetApp(reg, keys)
	// One searcher for the install, handed to every agent, so its pace holds
	// across them (R9-8).
	search := newSearcher(os.Getenv("OUTREACH_SEARXNG_URL"))
	// Every agent's guard refuses its mailboxes at the install's company domain,
	// and its alert emails link to the public address.
	agentOptions := func(string) app.Options {
		return app.Options{CompanyDomain: cfg.CompanyDomain, PublicURL: publicURL, Searcher: search}
	}
	agents := host.New(host.Config{DataDir: cfg.DataDir, Version: cfg.Version, PostizAPI: cfg.PostizAPI}, reg,
		host.Deps{Local: fleetclient.LocalDeps{Registry: reg, Browsers: browsers}, Options: agentOptions}, clock.Real{})
	ui, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		return fmt.Errorf("reading the app's files: %w", err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: api.New(api.Deps{Agents: agents, Host: agents, Publishing: browsers, Registry: reg,
		Gate: signIn.Gate, Auth: signIn, UI: ui, Clock: clock.Real{}, Version: cfg.Version,
		Browsers: browsers, BrowserKeys: keys, Sessions: signIn, PublicURL: publicURL,
		PostizURL: envOr("OUTREACH_POSTIZ_PUBLIC_URL", "http://localhost:7809"), PostizUI: os.Getenv("OUTREACH_POSTIZ_UI")})}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var sampling sync.WaitGroup
	sampling.Go(func() {
		// Without the Docker proxy, as with make run, agents still run.
		if err := browsers.Run(runCtx); err != nil {
			slog.ErrorContext(runCtx, "the browser environments' start steps and the resource sampler are off", "err", err)
		}
	})
	done := make(chan error, 2)
	go func() { done <- agents.Run(runCtx) }()
	go func() { done <- serveHTTP(runCtx, srv, append([]net.Listener{ln}, more...)...) }()
	slog.InfoContext(ctx, "outreach started", "addr", ln.Addr().String(), "data_dir", cfg.DataDir)
	err = <-done
	cancel()
	err = errors.Join(err, <-done)
	sampling.Wait()
	return err
}

// newSearcher returns a client of the SearXNG service at url, or none when url
// is empty: search is then off and verification runs without it.
func newSearcher(url string) verify.Searcher {
	if url == "" {
		return nil
	}
	return searxng.New(url, &http.Client{}, clock.Real{})
}

// logSetupLink writes the one-time setup link to the log while no owner
// account exists: on a server, the log is where the owner finds it
// (architecture-web §8).
func logSetupLink(ctx context.Context, s *auth.Service) error {
	link, ok, err := s.SetupLink(ctx)
	if err != nil || !ok {
		return err
	}
	slog.InfoContext(ctx, "No owner account yet. Open the setup link to create it.", "setup_link", link)
	return nil
}

// serveHTTP serves srv on every listener until ctx is cancelled, then lets
// requests in flight finish for up to ten seconds.
func serveHTTP(ctx context.Context, srv *http.Server, lns ...net.Listener) error {
	served := make(chan error, len(lns))
	for _, ln := range lns {
		go func() { served <- srv.Serve(ln) }()
	}
	// One listener failing stops the others too.
	var err error
	select {
	case err = <-served:
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(err, srv.Shutdown(shutdownCtx))
}
