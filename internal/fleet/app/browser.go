package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// The browser API's calls, by the calling bot's slot (architecture-fleet
// §16.5). A refusal is a *fleetclient.Refusal, and a bot that uses no
// environment gets fleetclient.ErrNoEnvironment. Nothing here logs, and no
// event or error carries a handle, a target, text or a page.

// Lease gives the bot in slot a turn in the environment it uses, or refuses
// it with lease_held while another holder has it.
func (a *App) Lease(ctx context.Context, slot int) (fleetclient.Lease, error) {
	env, err := a.envOf(ctx, slot)
	if err != nil {
		return fleetclient.Lease{}, err
	}
	l, err := a.leases.Acquire(env, slot)
	var held *lease.HeldError
	if errors.As(err, &held) {
		return fleetclient.Lease{}, &fleetclient.Refusal{Reason: "lease_held", HolderSlot: held.Holder, RetryAt: held.RetryAt}
	}
	if err != nil {
		return fleetclient.Lease{}, err
	}
	if err := a.store.RecordEvent(ctx, "lease.granted", slot, map[string]any{"env": env}); err != nil {
		a.leases.Release(l.ID)
		return fleetclient.Lease{}, err
	}
	return fleetclient.Lease{Slot: slot, ID: l.ID, ExpiresAt: l.ExpiresAt}, nil
}

// Release ends the bot in slot's lease id. An unknown or ended lease is not
// an error.
func (a *App) Release(ctx context.Context, slot int, id string) error {
	env, ok, err := a.store.EnvironmentOf(ctx, slot)
	if err != nil || !ok {
		return err
	}
	if l, held := a.leases.Current(env); !held || l.ID != id || l.Holder != slot {
		return nil
	}
	a.leases.Release(id)
	return a.store.RecordEvent(ctx, "lease.released", slot, map[string]any{"env": env})
}

// Act runs act under its lease, in §16.5's order: the lease, then the
// account, which must be live; the fleet's own check for the person; once
// per message, within the account's cap shared by every bot; then the
// network's Act in a fresh tab. A refusal means nothing was sent; any other
// error leaves the outcome unknown.
func (a *App) Act(ctx context.Context, act fleetclient.Act) (fleetclient.ActResult, error) {
	env, err := a.envOf(ctx, act.Slot)
	if err != nil {
		return fleetclient.ActResult{}, err
	}
	nw, err := a.network(act.Network)
	if err != nil {
		return fleetclient.ActResult{}, err
	}
	// The fleet's check is on Handle, so a connection or message goes only to
	// that exact value; case folding would let a look-alike through.
	// shortcut: a comment's post is trusted to be Handle's; checking its
	// author needs the network to read the post.
	if act.Action != "comment" && act.Target != act.Handle {
		return fleetclient.ActResult{}, fmt.Errorf("acting: the target is not the person checked: %w", fleet.ErrInvalid)
	}
	var res fleetclient.ActResult
	err = a.under(ctx, env, act.Slot, act.LeaseID, func(ctx context.Context) (err error) {
		res, err = a.act(ctx, env, nw, act)
		return err
	})
	return res, err
}

func (a *App) act(ctx context.Context, env int, nw browser.Network, act fleetclient.Act) (fleetclient.ActResult, error) {
	if err := a.requireAccount(ctx, env, act.Network, "live"); err != nil {
		return fleetclient.ActResult{}, err
	}
	// The bot's own guard let the send through; the fleet checks again, by
	// the shared lists, at the moment of acting.
	chk, err := a.store.Check(ctx, fleetclient.CheckRequest{Slot: act.Slot, To: act.Handle, Action: act.Action, Channel: act.Network})
	if err != nil {
		return fleetclient.ActResult{}, err
	}
	if !chk.Allowed {
		return fleetclient.ActResult{}, refuse(chk.Reason)
	}
	earlier, done, err := a.store.BeginAct(ctx, fleet.Act{Slot: act.Slot, MessageID: act.MessageID, Env: env,
		Network: act.Network, Action: act.Action})
	switch {
	case errors.Is(err, fleet.ErrNotLive):
		return fleetclient.ActResult{}, refuse("account_not_live")
	case errors.Is(err, fleet.ErrAccountCap):
		return fleetclient.ActResult{}, refuse("account_cap")
	case err != nil:
		return fleetclient.ActResult{}, err
	case done:
		return fleetclient.ActResult{ExternalID: earlier.ExternalID}, nil
	}

	var id string
	p, closeTab, err := a.dialer.Open(ctx, env, nw.Hosts())
	if err != nil {
		err = fmt.Errorf("opening a tab: %w: %w", browser.ErrNotSent, err)
	} else {
		id, err = nw.Act(ctx, p, act)
		closeTab()
	}
	if err := a.endAct(ctx, env, act, id, err); err != nil {
		return fleetclient.ActResult{}, err
	}
	return fleetclient.ActResult{ExternalID: id}, nil
}

// endAct records how the network's Act ended, and answers for it. A stop
// stops the account first (R6-4). An act that ended before its final step
// frees its place in the cap and is refused. One that failed after it stays
// in progress, so it is never sent again, and the outcome is unknown.
func (a *App) endAct(ctx context.Context, env int, act fleetclient.Act, id string, actErr error) error {
	var stop *browser.StopError
	if errors.As(actErr, &stop) {
		if err := a.store.SetAccountState(ctx, env, act.Network, "stopped", stop.Reason); err != nil {
			return err
		}
	}
	outcome := outcomeOf(actErr)
	var err error
	switch outcome {
	case "sent":
		err = a.store.EndAct(ctx, act.Slot, act.MessageID, id, true)
	case "unknown":
	default:
		err = a.store.EndAct(ctx, act.Slot, act.MessageID, "", false)
	}
	if err != nil {
		return err
	}
	if err := a.store.RecordEvent(ctx, "browser.acted", act.Slot,
		map[string]any{"env": env, "network": act.Network, "action": act.Action, "outcome": outcome}); err != nil {
		return err
	}
	switch outcome {
	case "sent":
		return nil
	case "unknown":
		return fmt.Errorf("acting on %s: the outcome is unknown: %w", act.Network, actErr)
	}
	return refuse(outcome)
}

// outcomeOf names how a network's Act ended: "sent"; "challenge" or
// "page_changed" when a page stopped it before its final step; "not_sent"
// for any other failure before it; "unknown" for a failure after it.
func outcomeOf(err error) string {
	var stop *browser.StopError
	switch {
	case err == nil:
		return "sent"
	case !errors.Is(err, browser.ErrNotSent):
		return "unknown"
	case errors.As(err, &stop):
		return stopRefusal(stop.Reason)
	}
	return "not_sent"
}

// stopRefusal is the refusal for a stop with reason: "page_changed" for an
// unrecognised page, and "challenge" for the others.
func stopRefusal(reason string) string {
	if reason == "page_changed" {
		return reason
	}
	return "challenge"
}

// Read runs r under its lease: the account must be read_only or live, and
// within today's read limit. A stop stops the account (R6-4). From an inbox,
// only the items whose person the calling bot holds go back (R6-3).
func (a *App) Read(ctx context.Context, r fleetclient.Read) ([]fleetclient.ReadItem, error) {
	env, err := a.envOf(ctx, r.Slot)
	if err != nil {
		return nil, err
	}
	nw, err := a.network(r.Network)
	if err != nil {
		return nil, err
	}
	var items []fleetclient.ReadItem
	err = a.under(ctx, env, r.Slot, r.LeaseID, func(ctx context.Context) (err error) {
		items, err = a.read(ctx, env, nw, r)
		return err
	})
	return items, err
}

func (a *App) read(ctx context.Context, env int, nw browser.Network, r fleetclient.Read) ([]fleetclient.ReadItem, error) {
	if err := a.requireAccount(ctx, env, r.Network, "read_only", "live"); err != nil {
		return nil, err
	}
	err := a.store.CountRead(ctx, env, r.Network, r.Kind)
	if errors.Is(err, fleet.ErrReadLimit) {
		return nil, refuse("read_limit")
	}
	if err != nil {
		return nil, err
	}
	var items []fleetclient.ReadItem
	err = a.inTab(ctx, env, nw, func(p browser.Page) (err error) {
		items, err = nw.Read(ctx, p, r)
		return err
	})
	var stop *browser.StopError
	if errors.As(err, &stop) {
		if err := a.store.SetAccountState(ctx, env, r.Network, "stopped", stop.Reason); err != nil {
			return nil, err
		}
		return nil, refuse(stopRefusal(stop.Reason))
	}
	if err != nil {
		return nil, err
	}
	if r.Kind != "inbox" {
		return items, nil
	}
	return a.ownPeople(ctx, r.Slot, items)
}

// ownPeople keeps the items whose person the bot in slot holds in the
// contact register. Every other item, the owner's own conversations
// included, is dropped here and never logged.
func (a *App) ownPeople(ctx context.Context, slot int, items []fleetclient.ReadItem) ([]fleetclient.ReadItem, error) {
	var own []fleetclient.ReadItem
	for _, it := range items {
		holder, ok, err := a.store.Holder(ctx, "handle", it.AuthorHandle)
		if err != nil {
			return nil, err
		}
		if ok && holder == slot {
			own = append(own, it)
		}
	}
	return own, nil
}

// Accounts returns the accounts in the environment the bot in slot uses, or
// none when it uses none. Shared says another active bot uses it too, never
// which.
func (a *App) Accounts(ctx context.Context, slot int) ([]fleetclient.Account, error) {
	env, ok, err := a.store.EnvironmentOf(ctx, slot)
	if err != nil || !ok {
		return nil, err
	}
	accounts, err := a.store.Accounts(ctx, env)
	if err != nil {
		return nil, err
	}
	bots, err := a.store.Bots(ctx)
	if err != nil {
		return nil, err
	}
	shared := slices.ContainsFunc(bots, func(b fleet.Bot) bool { return b.Slot != slot && b.EnvSlot == env })
	out := make([]fleetclient.Account, 0, len(accounts))
	for _, acc := range accounts {
		got := fleetclient.Account{Network: acc.Network, State: acc.State, Shared: shared}
		if acc.State == "stopped" {
			got.Reason = acc.StopReason
		}
		out = append(out, got)
	}
	return out, nil
}

// envOf returns the environment the bot in slot uses.
func (a *App) envOf(ctx context.Context, slot int) (int, error) {
	env, ok, err := a.store.EnvironmentOf(ctx, slot)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fleetclient.ErrNoEnvironment
	}
	return env, nil
}

// under runs fn while id is the bot in slot's current, unexpired lease of
// env, one operation per environment at a time (R6-2), and bounds it by
// what is left of the lease. Otherwise it refuses with lease_lost.
func (a *App) under(ctx context.Context, env, slot int, id string, fn func(context.Context) error) error {
	l, ok := a.leases.Current(env)
	left := l.ExpiresAt.Sub(a.clock.Now())
	if !ok || l.ID != id || l.Holder != slot || left <= 0 {
		return refuse("lease_lost")
	}
	ctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	err := a.leases.Do(ctx, id, slot, fn)
	if errors.Is(err, lease.ErrLost) {
		return refuse("lease_lost")
	}
	return err
}

// requireAccount refuses an operation unless the account for network in env
// is in one of states: account_stopped when it is stopped, and
// account_not_live when it is missing or in another state.
func (a *App) requireAccount(ctx context.Context, env int, network string, states ...string) error {
	state, err := a.accountState(ctx, env, network)
	switch {
	case err != nil:
		return err
	case slices.Contains(states, state):
		return nil
	case state == "stopped":
		return refuse("account_stopped")
	}
	return refuse("account_not_live")
}

// inTab runs fn in a fresh tab of env that goes only to nw's hosts (R6-11),
// closed when fn returns, so no holder sees what another left open.
func (a *App) inTab(ctx context.Context, env int, nw browser.Network, fn func(browser.Page) error) error {
	p, closeTab, err := a.dialer.Open(ctx, env, nw.Hosts())
	if err != nil {
		return fmt.Errorf("opening a tab in environment %d: %w", env, err)
	}
	defer closeTab()
	return fn(p)
}

func refuse(reason string) error { return &fleetclient.Refusal{Reason: reason} }
