package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
)

// maxEnvironments is how many browser environments the fleet runs; their
// slots are separate from bot slots (architecture-fleet §16.1).
const maxEnvironments = 5

func browserName(env int) string { return fmt.Sprintf("browser-%d", env) }

// EnvironmentState is an active environment as the fleet's screens show it.
type EnvironmentState struct {
	fleet.Environment
	Accounts  []fleet.Account
	Bots      []int  // active bots that use it
	Container string // Docker's state of browser-N
	Holder    int    // the lease holder now, when Held; 0 is the owner
	Held      bool
}

// Environments returns the active environments, in slot order.
func (a *App) Environments(ctx context.Context) ([]EnvironmentState, error) {
	envs, err := a.store.Environments(ctx)
	if err != nil {
		return nil, err
	}
	bots, err := a.store.Bots(ctx)
	if err != nil {
		return nil, err
	}
	states := make([]EnvironmentState, 0, len(envs))
	for _, e := range envs {
		accounts, err := a.store.Accounts(ctx, e.Slot)
		if err != nil {
			return nil, err
		}
		s := EnvironmentState{Environment: e, Accounts: accounts, Container: a.containerState(e.Container)}
		for _, b := range bots {
			if b.EnvSlot == e.Slot {
				s.Bots = append(s.Bots, b.Slot)
			}
		}
		if l, ok := a.leases.Current(e.Slot); ok {
			s.Holder, s.Held = l.Holder, true
		}
		states = append(states, s)
	}
	return states, nil
}

// CreateEnvironment takes the lowest free environment slot, saves the
// environment there and starts its browser container. Once saved it stays,
// whatever fails next, and the error says how far it got.
func (a *App) CreateEnvironment(ctx context.Context, name string) (fleet.Environment, error) {
	a.lifecycle.Lock()
	defer a.lifecycle.Unlock()
	slot, ok, err := a.store.FreeEnvironmentSlot(ctx)
	if err != nil {
		return fleet.Environment{}, err
	}
	if !ok {
		return fleet.Environment{}, errors.New("creating an environment: every environment slot is taken")
	}
	if err := a.store.SaveEnvironment(ctx, fleet.Environment{Slot: slot, Name: name}); err != nil {
		return fleet.Environment{}, err
	}
	e, _, err := a.store.Environment(ctx, slot)
	if err != nil {
		return fleet.Environment{}, err
	}
	if err := a.docker.Start(ctx, e.Container); err != nil {
		return e, fmt.Errorf("environment %d is saved, but its browser did not start: %w", slot, err)
	}
	a.setContainerState(e.Container, "running")
	return e, nil
}

// ArchiveEnvironment archives environment env and stops its browser. While an
// active bot uses it, it is fleet.ErrInUse and nothing changes.
func (a *App) ArchiveEnvironment(ctx context.Context, env int) error {
	a.lifecycle.Lock()
	defer a.lifecycle.Unlock()
	if err := a.store.ArchiveEnvironment(ctx, env); err != nil {
		return err
	}
	name := browserName(env)
	if err := a.docker.Stop(ctx, name); err != nil {
		return fmt.Errorf("environment %d is archived, but its browser did not stop: %w", env, err)
	}
	a.setContainerState(name, "exited")
	return nil
}

// UseEnvironment sets the environment the bot in botSlot uses, or none when
// env is 0. The store refuses a slot without an active bot or environment,
// and the bot takes the change up at its next lease.
func (a *App) UseEnvironment(ctx context.Context, botSlot, env int) error {
	return a.store.UseEnvironment(ctx, botSlot, env)
}

// Networks returns the names of the networks a browser can drive.
func (a *App) Networks() []string {
	names := make([]string, 0, len(a.cfg.Networks))
	for _, n := range a.cfg.Networks {
		names = append(names, n.Name())
	}
	return names
}

// AddAccount adds network to environment env, signed out, only once the
// owner has accepted that network's terms on screen (R6-10). An unknown
// network, or terms not accepted, is fleet.ErrInvalid.
func (a *App) AddAccount(ctx context.Context, env int, network string, termsAccepted bool) error {
	if _, err := a.network(network); err != nil {
		return err
	}
	if !termsAccepted {
		return fmt.Errorf("adding an account: the owner has not accepted the network's terms: %w", fleet.ErrInvalid)
	}
	return a.store.AddAccount(ctx, env, network, a.clock.Now())
}

// CheckSignIn is the owner's "I've signed in": under the owner's hold on env
// (R6-2), it opens the network's home page in a fresh tab and asks the
// network whether the account is signed in. A signed-out or stopped account
// that is signed in moves to read_only.
func (a *App) CheckSignIn(ctx context.Context, env int, network string) (signedIn bool, err error) {
	nw, err := a.network(network)
	if err != nil {
		return false, err
	}
	release, err := a.leases.Owner(ctx, env)
	if err != nil {
		return false, err
	}
	defer release()
	// Read under the hold: a bot's operation may have stopped the account.
	state, err := a.accountState(ctx, env, network)
	if err != nil {
		return false, err
	}
	if state == "" {
		return false, fmt.Errorf("environment %d has no %s account: %w", env, network, fleet.ErrInvalid)
	}
	err = a.inTab(ctx, env, nw, func(p browser.Page) (err error) {
		signedIn, err = nw.SignedIn(ctx, p)
		return err
	})
	if err != nil || !signedIn {
		return false, err
	}
	if state == "signed_out" || state == "stopped" {
		if err := a.store.SetAccountState(ctx, env, network, "read_only", ""); err != nil {
			return false, err
		}
	}
	return true, nil
}

// GoLive is the owner's "Go live": it moves a read_only account to live.
// From any other state it is fleet.ErrInvalid.
func (a *App) GoLive(ctx context.Context, env int, network string) error {
	return a.store.SetAccountState(ctx, env, network, "live", "")
}

// OpenView gives environment env to the owner for the remote view: it waits
// for the operation in progress, ends any bot's lease and refuses bots until
// release is called (architecture-fleet §16.4). The view.opened and
// view.closed events name the environment only (R6-8). Release is safe to
// call twice.
func (a *App) OpenView(ctx context.Context, env int) (release func(), err error) {
	hold, err := a.leases.Owner(ctx, env)
	if err != nil {
		return nil, err
	}
	detail := map[string]any{"env": env}
	if err := a.store.RecordEvent(ctx, "view.opened", 0, detail); err != nil {
		hold()
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			hold()
			// The view's connection has ended by now, and its context with it.
			if err := a.store.RecordEvent(context.WithoutCancel(ctx), "view.closed", 0, detail); err != nil {
				slog.ErrorContext(ctx, "recording view.closed", "env", env, "err", err)
			}
		})
	}, nil
}

// network returns the configured network called name. Nothing runs on a
// network the fleet doesn't know: it is fleet.ErrInvalid.
func (a *App) network(name string) (browser.Network, error) {
	i := slices.IndexFunc(a.cfg.Networks, func(n browser.Network) bool { return n.Name() == name })
	if i < 0 {
		return nil, fmt.Errorf("an unknown network: %w", fleet.ErrInvalid)
	}
	return a.cfg.Networks[i], nil
}

// accountState returns the state of the account for network in env, or ""
// when there is none.
func (a *App) accountState(ctx context.Context, env int, network string) (string, error) {
	accounts, err := a.store.Accounts(ctx, env)
	if err != nil {
		return "", err
	}
	for _, acc := range accounts {
		if acc.Network == network {
			return acc.State, nil
		}
	}
	return "", nil
}
