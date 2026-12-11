// Package host runs every agent in the one service (architecture-web §6.3):
// each is built on its own data directory with a registry client bound to
// its ID, and its job queue runs while the host does.
package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// Config is where the host keeps agents and what it tells each of them.
type Config struct {
	DataDir   string // the service's; agent id's data is in <DataDir>/agents/<id>
	Version   string // the build's version
	PostizAPI string // Postiz's public API as agents reach it; "" when nothing publishes
}

// Deps are what the host builds each agent with. Local is what each agent's
// registry client calls: the registry and the browser service. Options
// returns what agent id reaches outside the process with, so a test can give
// each agent its own fakes; nil keeps the real services.
type Deps struct {
	Local   fleetclient.LocalDeps
	Options func(id string) app.Options
}

// Host is the running agents.
type Host struct {
	cfg   Config
	reg   *fleet.Store
	deps  Deps
	clock clock.Clock

	mu     sync.Mutex
	agents map[string]*agent
	runCtx context.Context // Run's, while it runs: every agent's queue runs under it
}

// agent is one built agent and, while the host runs, its queue.
type agent struct {
	app  *app.App
	stop context.CancelFunc // stops its queue; nil while the queue does not run
	done chan struct{}      // closed once its queue has stopped
}

// New returns a host for the agents in reg, with none started.
func New(cfg Config, reg *fleet.Store, deps Deps, clk clock.Clock) *Host {
	return &Host{cfg: cfg, reg: reg, deps: deps, clock: clk, agents: map[string]*agent{}}
}

// Start builds the agent id on its own data directory, creating it if
// needed, and adds it to the running agents. Its queue runs while Run does;
// a test that never calls Run drives it with RunOnce. A started agent is
// left as it is, and an ID the registry does not hold is fleet.ErrInvalid.
func (h *Host) Start(ctx context.Context, id string) error {
	// Only an ID from the registry names a directory under agents/.
	if _, err := h.reg.GetAgent(ctx, id); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.agents[id]; ok {
		return nil
	}
	a, err := h.build(withAgent(ctx, id), id)
	if err != nil {
		return fmt.Errorf("starting agent %s: %w", id, err)
	}
	ag := &agent{app: a}
	h.agents[id] = ag
	if h.runCtx != nil {
		h.runQueue(id, ag)
	}
	return nil
}

func (h *Host) build(ctx context.Context, id string) (*app.App, error) {
	dir := h.dir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the data directory: %w", err)
	}
	var o app.Options
	if h.deps.Options != nil {
		o = h.deps.Options(id)
	}
	o.Clock = h.clock
	return app.Build(ctx, config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"), Version: h.cfg.Version, PostizAPI: h.cfg.PostizAPI,
		Registry: fleetclient.Local(h.deps.Local, id)}, o)
}

func (h *Host) dir(id string) string { return filepath.Join(h.cfg.DataDir, "agents", id) }

// runQueue runs ag's queue under Run's context. h.mu is held.
func (h *Host) runQueue(id string, ag *agent) {
	ctx, stop := context.WithCancel(withAgent(h.runCtx, id))
	ag.stop, ag.done = stop, make(chan struct{})
	go func() {
		defer close(ag.done)
		if err := ag.app.Run(ctx); err != nil {
			slog.ErrorContext(ctx, "the agent's queue stopped with an error", "err", err)
		}
	}()
}

// Stop takes the agent id out of the running agents, lets its running jobs
// finish, and closes its database. An agent that is not running is left
// alone.
func (h *Host) Stop(_ context.Context, id string) error {
	h.mu.Lock()
	ag, ok := h.agents[id]
	delete(h.agents, id)
	h.mu.Unlock()
	if !ok {
		return nil
	}
	return ag.close()
}

func (ag *agent) close() error {
	if ag.stop != nil {
		ag.stop()
		<-ag.done
	}
	return ag.app.Close()
}

// Agent returns the running agent id, for the API.
func (h *Host) Agent(id string) (*app.App, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ag, ok := h.agents[id]
	if !ok {
		return nil, false
	}
	return ag.app, true
}

// Run starts every agent in the registry, running or paused, and runs every
// started agent's queue until ctx is cancelled; it then stops them all and
// returns. An agent that fails to start is logged and left out, so one
// broken agent never stops the others. Meanwhile it makes the daily backup
// pass (architecture-r9 §9.3).
func (h *Host) Run(ctx context.Context) error {
	backupCtx, stopBackups := context.WithCancel(ctx)
	var backups sync.WaitGroup
	backups.Go(func() { h.backUpDaily(backupCtx) })
	defer backups.Wait()
	defer stopBackups()
	h.mu.Lock()
	h.runCtx = ctx
	for id, ag := range h.agents {
		h.runQueue(id, ag)
	}
	h.mu.Unlock()
	err := h.startAll(ctx)
	if err == nil {
		<-ctx.Done()
	}

	h.mu.Lock()
	running := h.agents
	h.agents, h.runCtx = map[string]*agent{}, nil
	h.mu.Unlock()
	errs := []error{err}
	for _, ag := range running {
		errs = append(errs, ag.close())
	}
	return errors.Join(errs...)
}

// startAll starts every agent in the registry. A ctx cancelled first is a
// shutdown, not an error.
func (h *Host) startAll(ctx context.Context) error {
	agents, err := h.reg.ListAgents(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	for _, a := range agents {
		if err := h.Start(ctx, a.ID); err != nil {
			slog.ErrorContext(withAgent(ctx, a.ID), "the agent did not start", "err", err)
		}
	}
	return nil
}
