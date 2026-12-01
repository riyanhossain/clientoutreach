package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/api"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// shutdownTimeout is how long in-flight requests get to finish on shutdown.
const shutdownTimeout = 5 * time.Second

const maxBots = 5

// Run takes the start steps, then serves the internal API and screen (the
// main screen), samples the containers and polls the bots until ctx ends.
// The caller supplies screen because the fleet's screens are built over the
// App.
func (a *App) Run(ctx context.Context, screen http.Handler) error {
	if err := a.Prepare(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { a.sampler.Run(ctx) })
	wg.Go(func() { a.poll(ctx) })

	done := make(chan error, 2)
	go func() { done <- serve(ctx, a.cfg.APIAddr, a.API(), "internal API") }()
	go func() { done <- serve(ctx, a.cfg.Addr, screen, "main screen") }()
	err := <-done
	cancel()
	err = errors.Join(err, <-done)
	wg.Wait()
	return err
}

// API returns the internal API that instances call (architecture-fleet §6),
// with the browser calls of §16.5, which Run serves on the internal API's
// address. Requests from a browser container's address are refused with 403
// (architecture-fleet §16.2).
func (a *App) API() http.Handler { return a.refuseBrowsers(api.New(a.store, a.cfg.Tokens, a)) }

func (a *App) refuseBrowsers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		src, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || a.IsBrowserAddr(src.Addr().Unmap()) {
			http.Error(w, "Forbidden: browsers cannot use the fleet's internal API.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Prepare takes the start steps Run takes before it serves: it lists the
// containers, which also lets the Docker client control them; registers
// version 1's bot as bot 1 on an empty register; and stops the containers of
// empty bot slots and the browsers of empty environment slots. Bot 1 is
// registered first, so a version 1 bot is never stopped as an empty slot.
func (a *App) Prepare(ctx context.Context) error {
	if err := a.listContainers(ctx); err != nil {
		return err
	}
	if err := a.registerBotOne(ctx); err != nil {
		return err
	}
	for slot := 1; slot <= maxBots; slot++ {
		_, ok, err := a.store.Bot(ctx, slot)
		if err != nil {
			return err
		}
		if err := a.stopEmpty(ctx, containerName(slot), ok); err != nil {
			return fmt.Errorf("stopping the container of empty slot %d: %w", slot, err)
		}
	}
	for env := 1; env <= maxEnvironments; env++ {
		_, ok, err := a.store.Environment(ctx, env)
		if err != nil {
			return err
		}
		if err := a.stopEmpty(ctx, browserName(env), ok); err != nil {
			return fmt.Errorf("stopping the browser of empty environment slot %d: %w", env, err)
		}
	}
	return nil
}

// stopEmpty stops the container name when its slot is not used and it is
// running or restarting.
func (a *App) stopEmpty(ctx context.Context, name string, used bool) error {
	if state := a.containerState(name); used || (state != "running" && state != "restarting") {
		return nil
	}
	if err := a.docker.Stop(ctx, name); err != nil {
		return err
	}
	a.setContainerState(name, "exited")
	return nil
}

// registerBotOne makes version 1's data bot 1: on an empty register, a
// running bot-1 that answers its summary and has a model or a sender is
// registered in slot 1 under its own name and goal. Compose also starts a
// fresh bot-1 beside the fleet; it has neither, and stays an empty slot so
// the first run can create bot 1.
func (a *App) registerBotOne(ctx context.Context) error {
	bots, err := a.store.Bots(ctx)
	if err != nil || len(bots) > 0 {
		return err
	}
	if a.containerState(containerName(1)) != "running" {
		return nil
	}
	// bot-1 may still be starting beside the fleet.
	if err := a.waitHealthy(ctx, 1); err != nil {
		slog.WarnContext(ctx, "bot-1 did not answer; not registering it", "err", err)
		return nil
	}
	sum, err := a.readSummary(ctx, 1)
	if err != nil {
		slog.WarnContext(ctx, "bot-1 did not answer its summary; not registering it", "err", err)
		return nil
	}
	if !sum.Setup.Model && !sum.Setup.Sender {
		return nil
	}
	if sum.Name == "" {
		sum.Name = "Bot 1"
	}
	if sum.Goal == "" {
		sum.Goal = "book_calls"
	}
	b := botFor(1, sum.Name, fleetclient.Goal(sum.Goal), "", 0)
	if err := a.store.SaveBot(ctx, b); err != nil {
		return fmt.Errorf("registering bot-1: %w", err)
	}
	slog.InfoContext(ctx, "registered the running bot-1 as bot 1")
	return nil
}

// serve serves h on addr until ctx ends, then lets in-flight requests finish.
func serve(ctx context.Context, addr string, h http.Handler, what string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s for the %s: %w", addr, what, err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("serving the %s: %w", what, err)
	case <-ctx.Done():
	}
	// ctx is already done, so shutdown gets its own deadline.
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stopCtx); err != nil {
		return fmt.Errorf("stopping the %s: %w", what, err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving the %s: %w", what, err)
	}
	return nil
}
