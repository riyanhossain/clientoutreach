package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Channel statuses, the same words channel.Health uses.
const (
	statusOK       = "ok"
	statusStopped  = "stopped"
	statusDisabled = "disabled"
)

// State is a channel's status as the guard records it: "ok", "stopped" with
// the Reason, or "disabled" when it was never turned on. Only an "ok" channel
// may send. LastSuccess is the last confirmed send, or the zero time.
type State struct {
	Status, Reason string
	LastSuccess    time.Time
}

// StopChannel stops every send on channel until the owner resumes it, records
// channel.stopped with the reason, and raises a channel_stopped alert.
func (g *Guard) StopChannel(ctx context.Context, channel, reason string) error {
	if err := g.setState(ctx, channel, statusStopped, reason, actionlog.ChannelStopped); err != nil {
		return err
	}
	if err := g.notify.Alert(ctx, notify.KindChannelStopped, "Channel "+channel+" stopped", reason, 0); err != nil {
		return fmt.Errorf("alerting that channel %s stopped: %w", channel, err)
	}
	return nil
}

// ResumeChannel lets channel send again and records channel.resumed.
func (g *Guard) ResumeChannel(ctx context.Context, channel string) error {
	return g.setState(ctx, channel, statusOK, "", actionlog.ChannelResumed)
}

// setState sets channel's status and reason, and records the action in the
// same transaction.
func (g *Guard) setState(ctx context.Context, channel, status, reason, action string) error {
	err := store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO channel_state (channel, status, reason, last_error, updated_at)
			VALUES (?, ?, ?, '', ?)
			ON CONFLICT (channel) DO UPDATE
			SET status = excluded.status, reason = excluded.reason, updated_at = excluded.updated_at`,
			channel, status, reason, store.Ms(g.clock.Now()))
		if err != nil {
			return err
		}
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: action, Channel: channel, Reason: reason})
		return err
	})
	if err != nil {
		return fmt.Errorf("setting channel %s to %s: %w", channel, status, err)
	}
	return nil
}

// ChannelState returns channel's state, or "disabled" when it was never
// turned on.
func (g *Guard) ChannelState(ctx context.Context, channel string) (State, error) {
	var s State
	var lastSuccess sql.NullInt64
	err := g.db.QueryRowContext(ctx, `SELECT status, reason, last_success_at FROM channel_state WHERE channel = ?`,
		channel).Scan(&s.Status, &s.Reason, &lastSuccess)
	if errors.Is(err, sql.ErrNoRows) {
		return State{Status: statusDisabled}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("reading the state of channel %s: %w", channel, err)
	}
	s.LastSuccess = store.FromMs(lastSuccess.Int64)
	return s, nil
}
