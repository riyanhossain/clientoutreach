package host

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Create adds an agent called name, working towards goal, to the registry,
// running, then creates its data directory and starts it. An agent that
// fails to start stays in the registry, and the next Run tries again.
func (h *Host) Create(ctx context.Context, name, goal string) (fleet.Agent, error) {
	a, err := h.reg.CreateAgent(ctx, name, goal)
	if err != nil {
		return fleet.Agent{}, err
	}
	if err := h.Start(ctx, a.ID); err != nil {
		return fleet.Agent{}, err
	}
	return a, nil
}

// Pause turns on the agent id's own pause switch, as version 1's pause
// button did: its guard refuses every send, while it keeps running, reading
// replies and opt-outs, and its screens keep working. The registry's state
// follows.
func (h *Host) Pause(ctx context.Context, id string) error { return h.setPaused(ctx, id, true) }

// Resume turns the agent id's pause switch off again, and the registry's
// state follows.
func (h *Host) Resume(ctx context.Context, id string) error { return h.setPaused(ctx, id, false) }

// setPaused sets the pause switch and records the change in one
// transaction, as the pause button does, then moves the registry's state.
func (h *Host) setPaused(ctx context.Context, id string, paused bool) error {
	a, ok := h.Agent(id)
	if !ok {
		return fmt.Errorf("agent %s is not running: %w", id, fleet.ErrInvalid)
	}
	svc := a.Services()
	err := store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		if err := svc.Settings.WithTx(tx).Set(ctx, "paused", paused); err != nil {
			return err
		}
		_, err := svc.Log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SettingsChanged,
			Detail: map[string]any{"key": "paused", "value": paused}})
		return err
	})
	if err != nil {
		return fmt.Errorf("setting agent %s's pause switch: %w", id, err)
	}
	return h.reg.SetAgentState(ctx, id, map[bool]string{true: "paused", false: "running"}[paused])
}

// Delete stops the agent id, removes its data directory and deletes its
// registry row. Its entries in the shared do-not-contact list and its holds
// in the contact register stay (architecture-web §6.3). The owner confirms
// by typing the agent's name before the API calls it.
func (h *Host) Delete(ctx context.Context, id string) error {
	// Only an ID from the registry names a directory under agents/.
	if _, err := h.reg.GetAgent(ctx, id); err != nil {
		return err
	}
	if err := h.Stop(ctx, id); err != nil {
		return err
	}
	if err := os.RemoveAll(h.dir(id)); err != nil {
		return fmt.Errorf("removing agent %s's data: %w", id, err)
	}
	return h.reg.DeleteAgent(ctx, id)
}
