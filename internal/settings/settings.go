// Package settings gives every other package typed access to the owner's
// settings, the owner profile and the target countries, with the defaults
// from architecture §7 for anything the owner has not set.
package settings

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ErrNoModel is returned by ModelFor when the owner has not chosen a model for
// the task.
var ErrNoModel = errors.New("no model set for task")

// Cap is the most actions of one kind a channel may take in a day.
type Cap struct {
	Channel, Action string
	PerDay          int
}

// WorkingHours is when the bot may act: from StartHour up to EndHour on the
// listed weekdays, in Timezone ("Local" for the Mac's own zone).
type WorkingHours struct {
	Timezone           string
	StartHour, EndHour int
	Weekdays           []time.Weekday
}

func (w WorkingHours) validate() error {
	if w.StartHour < 0 || w.EndHour > 24 || w.StartHour >= w.EndHour {
		return fmt.Errorf("working hours %d–%d: start must be before end, both within 0–24", w.StartHour, w.EndHour)
	}
	if len(w.Weekdays) == 0 {
		return errors.New("working hours need at least one weekday")
	}
	if _, err := time.LoadLocation(w.Timezone); err != nil {
		return fmt.Errorf("working hours timezone: %w", err)
	}
	return nil
}

// querier is what a Store runs its SQL on: the pool from New or the
// transaction from WithTx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store reads and writes settings and countries.
type Store struct {
	db querier
	// The exported constructor takes no clock (architecture §3.1), so updated_at
	// and verified_at come from the real one.
	clock clock.Clock
}

// New returns a Store over db.
func New(db *sql.DB) *Store {
	return &Store{db: db, clock: clock.Real{}}
}

// WithTx returns a Store whose methods all run on tx, so a settings change
// commits or rolls back with the settings.changed action that records it.
func (s *Store) WithTx(tx *sql.Tx) *Store {
	return &Store{db: tx, clock: s.clock}
}

// Get decodes the value stored under key into dest, or the key's default when
// the owner has not set it. A key not listed in architecture §7 is an error.
func (s *Store) Get(ctx context.Context, key string, dest any) error {
	spec, ok := lookupKey(key)
	if !ok {
		return fmt.Errorf("unknown setting %q", key)
	}
	raw := spec.defaultJSON
	err := s.db.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, key).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading setting %q: %w", key, err)
	}
	if err := json.Unmarshal([]byte(raw), dest); err != nil {
		return fmt.Errorf("decoding setting %q: %w", key, err)
	}
	return nil
}

// Set stores value under key. The value must decode cleanly into the key's Go
// type, so a wrong type or an unknown field is rejected before it is saved.
func (s *Store) Set(ctx context.Context, key string, value any) error {
	spec, ok := lookupKey(key)
	if !ok {
		return fmt.Errorf("unknown setting %q", key)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encoding setting %q: %w", key, err)
	}
	typed := spec.newValue()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(typed); err != nil {
		return fmt.Errorf("setting %q has the wrong shape: %w", key, err)
	}
	if w, ok := typed.(*WorkingHours); ok {
		if err := w.validate(); err != nil {
			return err
		}
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		key, string(raw), store.Ms(s.clock.Now()))
	if err != nil {
		return fmt.Errorf("saving setting %q: %w", key, err)
	}
	return nil
}

// Paused reports whether the owner has paused all outbound actions.
func (s *Store) Paused(ctx context.Context) (bool, error) {
	var paused bool
	err := s.Get(ctx, "paused", &paused)
	return paused, err
}

// WorkingHours returns the owner's working hours, rejecting a stored value
// that is not valid.
func (s *Store) WorkingHours(ctx context.Context) (WorkingHours, error) {
	var w WorkingHours
	if err := s.Get(ctx, "working_hours", &w); err != nil {
		return WorkingHours{}, err
	}
	if err := w.validate(); err != nil {
		return WorkingHours{}, err
	}
	return w, nil
}

// CapFor returns the daily cap for a channel and action. A pair with no cap
// entry gets 0, so nothing new can be sent until the owner sets one, except
// that a social network's post reads as that network's default post cap,
// and a browser network's action as its default (defaultBrowserCap), so caps
// saved before LinkedIn's existed still cover it.
func (s *Store) CapFor(ctx context.Context, channel, action string) (int, error) {
	var caps []Cap
	if err := s.Get(ctx, "caps", &caps); err != nil {
		return 0, err
	}
	for _, c := range caps {
		if c.Channel == channel && c.Action == action {
			return c.PerDay, nil
		}
	}
	if action == "post" {
		return defaultPostCap(channel), nil
	}
	return defaultBrowserCap(channel, action), nil
}

// defaultBrowserCap is a browser network's default daily cap for action
// (architecture-fleet §16.9), and 0 for any other pair.
func defaultBrowserCap(channel, action string) int {
	if channel != "linkedin" {
		return 0
	}
	switch action {
	case "comment", "connect":
		return 10
	case "message":
		return 15
	}
	return 0
}

// AutoMode reports whether a channel and action may run without the owner's
// approval. It is off unless the owner turned it on.
func (s *Store) AutoMode(ctx context.Context, channel, action string) (bool, error) {
	var modes map[string]bool
	if err := s.Get(ctx, "auto_mode", &modes); err != nil {
		return false, err
	}
	return modes[channel+"/"+action], nil
}

// ModelFor returns the model the owner chose for an LLM task, or ErrNoModel.
func (s *Store) ModelFor(ctx context.Context, task string) (string, error) {
	var models map[string]string
	if err := s.Get(ctx, "llm_models", &models); err != nil {
		return "", err
	}
	m := models[task]
	if m == "" {
		return "", fmt.Errorf("task %q: %w", task, ErrNoModel)
	}
	return m, nil
}

// DailyBudgetMicros returns the most the bot may spend on model calls in a day,
// in millionths of a US dollar.
func (s *Store) DailyBudgetMicros(ctx context.Context) (int64, error) {
	var micros int64
	err := s.Get(ctx, "llm_daily_budget_micros", &micros)
	return micros, err
}
