package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrInUse is returned by ArchiveEnvironment for an environment an active bot
// uses.
var ErrInUse = errors.New("an active bot uses the environment")

// maxEnvironments is how many environments the fleet runs at once; their
// slots are 1 to maxEnvironments, separate from bot slots.
const maxEnvironments = 5

// Environment is one browser container, browser-N, with its own saved profile
// (architecture-fleet §16.1). Container follows from Slot and is set by
// SaveEnvironment; CreatedAt is set when it is created.
type Environment struct {
	Slot                  int    // 1..5
	Name, Container       string // Container: "browser-1"
	CreatedAt, ArchivedAt time.Time
}

// activeEnvironmentColumns are the columns Environments and Environment read;
// ArchivedAt is always zero for an active environment.
const activeEnvironmentColumns = `slot, name, container, created_at`

// Environments returns the active environments, in slot order.
func (s *Store) Environments(ctx context.Context) ([]Environment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+activeEnvironmentColumns+` FROM environments WHERE archived_at IS NULL ORDER BY slot`)
	if err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	defer rows.Close()
	var envs []Environment
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, fmt.Errorf("listing environments: %w", err)
		}
		envs = append(envs, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	return envs, nil
}

// Environment returns the active environment in slot, if there is one.
func (s *Store) Environment(ctx context.Context, slot int) (Environment, bool, error) {
	e, err := scanEnvironment(s.db.QueryRowContext(ctx,
		`SELECT `+activeEnvironmentColumns+` FROM environments WHERE slot = ? AND archived_at IS NULL`, slot))
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{}, false, nil
	}
	if err != nil {
		return Environment{}, false, fmt.Errorf("reading the environment in slot %d: %w", slot, err)
	}
	return e, true, nil
}

// FreeEnvironmentSlot returns the lowest slot that is empty or archived.
func (s *Store) FreeEnvironmentSlot(ctx context.Context) (int, bool, error) {
	envs, err := s.Environments(ctx)
	if err != nil {
		return 0, false, err
	}
	taken := make(map[int]bool, len(envs))
	for _, e := range envs {
		taken[e.Slot] = true
	}
	for slot := 1; slot <= maxEnvironments; slot++ {
		if !taken[slot] {
			return slot, true, nil
		}
	}
	return 0, false, nil
}

// SaveEnvironment creates e in its slot, which must be empty or archived, and
// records environment.created. Container is set from the slot and CreatedAt to
// now. An archived environment's accounts go with it, so the new one starts
// with none. A slot outside 1 to 5, an active slot, or a name that is empty or
// used by another active environment is ErrInvalid.
func (s *Store) SaveEnvironment(ctx context.Context, e Environment) error {
	if e.Slot < 1 || e.Slot > maxEnvironments || e.Name == "" {
		return fmt.Errorf("saving the environment in slot %d: %w", e.Slot, ErrInvalid)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM environments
			WHERE archived_at IS NULL AND (slot = ? OR name = ?))`, e.Slot, e.Name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("the slot or the name is taken: %w", ErrInvalid)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE env_slot = ?`, e.Slot); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO environments (slot, name, container, created_at, archived_at)
			VALUES (?, ?, ?, ?, NULL)
			ON CONFLICT (slot) DO UPDATE SET name = excluded.name, container = excluded.container,
				created_at = excluded.created_at, archived_at = NULL`,
			e.Slot, e.Name, fmt.Sprintf("browser-%d", e.Slot), ms(s.clock.Now()))
		if err != nil {
			return err
		}
		return s.recordEvent(ctx, tx, "environment.created", 0, map[string]any{"env": e.Slot})
	})
	if err != nil {
		return fmt.Errorf("saving the environment in slot %d: %w", e.Slot, err)
	}
	return nil
}

// ArchiveEnvironment archives the active environment in slot, which frees the
// slot, and records environment.archived. While an active bot uses it, it is
// ErrInUse.
func (s *Store) ArchiveEnvironment(ctx context.Context, slot int) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM bots
			WHERE env_slot = ? AND archived_at IS NULL)`, slot).Scan(&used); err != nil {
			return err
		}
		if used {
			return ErrInUse
		}
		res, err := tx.ExecContext(ctx, `UPDATE environments SET archived_at = ? WHERE slot = ? AND archived_at IS NULL`,
			ms(s.clock.Now()), slot)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("there is no environment in that slot: %w", ErrInvalid)
		}
		return s.recordEvent(ctx, tx, "environment.archived", 0, map[string]any{"env": slot})
	})
	if err != nil {
		return fmt.Errorf("archiving the environment in slot %d: %w", slot, err)
	}
	return nil
}

// UseEnvironment sets the environment the active bot in botSlot uses, or none
// when env is 0, and records environment.used. The bot takes it up at its next
// lease. An environment that is not active, or a slot with no active bot, is
// ErrInvalid.
func (s *Store) UseEnvironment(ctx context.Context, botSlot, env int) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if env != 0 {
			if err := requireEnvironment(ctx, tx, env); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `UPDATE bots SET env_slot = ? WHERE slot = ? AND archived_at IS NULL`,
			sql.NullInt64{Int64: int64(env), Valid: env != 0}, botSlot)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("there is no bot in that slot: %w", ErrInvalid)
		}
		return s.recordEvent(ctx, tx, "environment.used", botSlot, map[string]any{"env": env})
	})
	if err != nil {
		return fmt.Errorf("setting the environment of the bot in slot %d: %w", botSlot, err)
	}
	return nil
}

// EnvironmentOf returns the environment the active bot in botSlot uses. ok is
// false when it uses none, or there is no active bot there.
func (s *Store) EnvironmentOf(ctx context.Context, botSlot int) (env int, ok bool, err error) {
	var slot sql.NullInt64
	err = s.db.QueryRowContext(ctx, `SELECT env_slot FROM bots WHERE slot = ? AND archived_at IS NULL`, botSlot).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("reading the environment of the bot in slot %d: %w", botSlot, err)
	}
	return int(slot.Int64), slot.Valid, nil
}

// requireEnvironment returns ErrInvalid unless env is an active environment.
func requireEnvironment(ctx context.Context, tx *sql.Tx, env int) error {
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM environments
		WHERE slot = ? AND archived_at IS NULL)`, env).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("there is no environment in slot %d: %w", env, ErrInvalid)
	}
	return nil
}

// scanEnvironment reads one row of activeEnvironmentColumns.
func scanEnvironment(row interface{ Scan(...any) error }) (Environment, error) {
	var e Environment
	var createdAt int64
	err := row.Scan(&e.Slot, &e.Name, &e.Container, &createdAt)
	e.CreatedAt = fromMs(createdAt)
	return e, err
}
