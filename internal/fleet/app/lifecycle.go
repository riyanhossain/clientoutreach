package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// CreateBot takes the lowest free slot, saves the bot there, starts its
// container, waits for the instance's /healthz and configures it. Once the
// bot is saved it stays in the register whatever fails next, and the error
// says how far it got, so the owner can start it again or archive it. hint is
// the starting point's line for the strategist; the instance keeps it with
// the brief.
func (a *App) CreateBot(ctx context.Context, name string, goal fleetclient.Goal, brief, hint string,
	identity settings.OwnerProfile, budgetMicros int64, countries []string) (fleet.Bot, error) {
	a.lifecycle.Lock()
	defer a.lifecycle.Unlock()

	slot, ok, err := a.store.FreeSlot(ctx)
	if err != nil {
		return fleet.Bot{}, err
	}
	if !ok {
		return fleet.Bot{}, fmt.Errorf("creating a bot: %w", fleet.ErrNoFreeSlot)
	}
	if err := a.store.SaveBot(ctx, botFor(slot, name, goal, brief, budgetMicros)); err != nil {
		return fleet.Bot{}, err
	}
	a.forget(slot)
	b, err := a.bot(ctx, slot)
	if err != nil {
		return fleet.Bot{}, err
	}

	if err := a.start(ctx, b); err != nil {
		return b, fmt.Errorf("bot %d is saved, but its container did not start: %w", slot, err)
	}
	if err := a.waitHealthy(ctx, slot); err != nil {
		return b, fmt.Errorf("bot %d is saved and its container started, but it did not become healthy within %v: %w",
			slot, a.healthWait, err)
	}
	c := fleetclient.Configure{Name: name, Goal: goal, Identity: identity, BudgetMicros: budgetMicros, Countries: countries,
		Brief: brief, StartHint: hint}
	if err := a.call(ctx, http.MethodPost, slot, "/fleet/v1/configure", c, nil); err != nil {
		return b, fmt.Errorf("bot %d is saved and running, but configuring it failed: %w", slot, err)
	}
	return b, nil
}

// StartBot starts the container of the bot in slot.
func (a *App) StartBot(ctx context.Context, slot int) error {
	return a.withBot(ctx, slot, a.start)
}

// StopBot stops the container of the bot in slot.
func (a *App) StopBot(ctx context.Context, slot int) error {
	return a.withBot(ctx, slot, a.stop)
}

// PauseBot sets the paused setting of the bot in slot.
func (a *App) PauseBot(ctx context.Context, slot int) error {
	return a.withBot(ctx, slot, func(ctx context.Context, b fleet.Bot) error {
		return a.call(ctx, http.MethodPost, b.Slot, "/fleet/v1/pause", nil, nil)
	})
}

// ResumeBot clears the paused setting of the bot in slot.
func (a *App) ResumeBot(ctx context.Context, slot int) error {
	return a.withBot(ctx, slot, func(ctx context.Context, b fleet.Bot) error {
		return a.call(ctx, http.MethodPost, b.Slot, "/fleet/v1/resume", nil, nil)
	})
}

// PauseAll pauses every bot whose container is running. A bot that fails
// does not stop the others; the error names each failure.
func (a *App) PauseAll(ctx context.Context) error {
	return a.everyRunningBot(ctx, "/fleet/v1/pause")
}

// ResumeAll resumes every bot whose container is running.
func (a *App) ResumeAll(ctx context.Context) error {
	return a.everyRunningBot(ctx, "/fleet/v1/resume")
}

// ArchiveBot stops the container of the bot in slot and archives its row,
// which frees the slot. The bot's volume is left as it is.
func (a *App) ArchiveBot(ctx context.Context, slot int) error {
	return a.withBot(ctx, slot, func(ctx context.Context, b fleet.Bot) error {
		if err := a.stop(ctx, b); err != nil {
			return err
		}
		if err := a.store.ArchiveBot(ctx, slot); err != nil {
			return err
		}
		a.forget(slot)
		return nil
	})
}

func (a *App) everyRunningBot(ctx context.Context, path string) error {
	a.lifecycle.Lock()
	defer a.lifecycle.Unlock()
	bots, err := a.store.Bots(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, b := range bots {
		if a.containerState(b.Container) != "running" {
			continue
		}
		errs = append(errs, a.call(ctx, http.MethodPost, b.Slot, path, nil, nil))
	}
	return errors.Join(errs...)
}

// withBot runs fn on the bot in slot as one lifecycle call.
func (a *App) withBot(ctx context.Context, slot int, fn func(context.Context, fleet.Bot) error) error {
	a.lifecycle.Lock()
	defer a.lifecycle.Unlock()
	b, err := a.bot(ctx, slot)
	if err != nil {
		return err
	}
	return fn(ctx, b)
}

func (a *App) bot(ctx context.Context, slot int) (fleet.Bot, error) {
	b, ok, err := a.store.Bot(ctx, slot)
	if err != nil {
		return fleet.Bot{}, err
	}
	if !ok {
		return fleet.Bot{}, fmt.Errorf("there is no bot in slot %d", slot)
	}
	return b, nil
}

func (a *App) start(ctx context.Context, b fleet.Bot) error {
	if err := a.docker.Start(ctx, b.Container); err != nil {
		return err
	}
	a.setContainerState(b.Container, "running")
	return a.store.RecordEvent(ctx, "bot.started", b.Slot, nil)
}

func (a *App) stop(ctx context.Context, b fleet.Bot) error {
	if err := a.docker.Stop(ctx, b.Container); err != nil {
		return err
	}
	a.setContainerState(b.Container, "exited")
	return a.store.RecordEvent(ctx, "bot.stopped", b.Slot, nil)
}

func botFor(slot int, name string, goal fleetclient.Goal, brief string, budgetMicros int64) fleet.Bot {
	return fleet.Bot{Slot: slot, Slug: slug(name, slot), Name: name, Goal: goal, Brief: brief, BudgetMicros: budgetMicros}
}

// slug makes a bot's slug from its name: lower case, words joined by
// hyphens. A name without a letter or digit gets "bot-<slot>".
func slug(name string, slot int) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
		gap = false
	}
	if b.Len() == 0 {
		return fmt.Sprintf("bot-%d", slot)
	}
	return b.String()
}
