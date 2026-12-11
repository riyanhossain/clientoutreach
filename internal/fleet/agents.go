package fleet

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// base32Lower is the alphabet of an agent ID after its "ag_".
const base32Lower = "abcdefghijklmnopqrstuvwxyz234567"

// Agent is one agent in the register (architecture-web §6.1). EnvSlot is set
// by UseEnvironment only.
type Agent struct {
	ID         string // "ag_" and 12 lowercase base32 characters
	Name, Goal string
	State      string // "running" or "paused"
	EnvSlot    int    // the environment the agent uses; 0: none
	CreatedAt  time.Time
}

const agentColumns = `id, name, goal, state, COALESCE(env_slot, 0), created_at`

// NewAgentID returns a new agent ID: "ag_" and 12 random lowercase base32
// characters, 60 bits from crypto/rand, for example "ag_7k2m9x4qpz3c".
func NewAgentID() string {
	// rand.Text is base32 in upper case; any 12 of its characters are random.
	return "ag_" + strings.ToLower(rand.Text()[:12])
}

// CreateAgent adds an agent called name, working towards goal, under a new
// ID, running, and records agent.created. A name need not be unique; an
// empty one is ErrInvalid.
func (s *Store) CreateAgent(ctx context.Context, name, goal string) (Agent, error) {
	if name == "" {
		return Agent{}, fmt.Errorf("creating an agent without a name: %w", ErrInvalid)
	}
	a := Agent{ID: NewAgentID(), Name: name, Goal: goal, State: "running", CreatedAt: fromMs(ms(s.clock.Now()))}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO agents (id, name, goal, state, env_slot, created_at)
			VALUES (?, ?, ?, ?, NULL, ?)`, a.ID, a.Name, a.Goal, a.State, ms(a.CreatedAt)); err != nil {
			return err
		}
		return s.recordEvent(ctx, tx, "agent.created", a.ID, map[string]any{"name": a.Name, "goal": a.Goal})
	})
	if err != nil {
		return Agent{}, fmt.Errorf("creating an agent: %w", err)
	}
	return a, nil
}

// ListAgents returns every agent, oldest first.
func (s *Store) ListAgents(ctx context.Context) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentColumns+` FROM agents ORDER BY created_at, rowid`)
	if err != nil {
		return nil, fmt.Errorf("listing agents: %w", err)
	}
	defer rows.Close()
	var agents []Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, fmt.Errorf("listing agents: %w", err)
		}
		agents = append(agents, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing agents: %w", err)
	}
	return agents, nil
}

// GetAgent returns the agent id. An unknown id is ErrInvalid.
func (s *Store) GetAgent(ctx context.Context, id string) (Agent, error) {
	a, err := scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentColumns+` FROM agents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Agent{}, fmt.Errorf("there is no agent %s: %w", id, ErrInvalid)
	}
	if err != nil {
		return Agent{}, fmt.Errorf("reading agent %s: %w", id, err)
	}
	return a, nil
}

// SetAgentState moves the agent id to state, "running" or "paused", and
// records agent.resumed or agent.paused. Any other state, or an unknown id,
// is ErrInvalid.
func (s *Store) SetAgentState(ctx context.Context, id, state string) error {
	event := map[string]string{"running": "agent.resumed", "paused": "agent.paused"}[state]
	if event == "" {
		return fmt.Errorf("moving agent %s to %q: %w", id, state, ErrInvalid)
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE agents SET state = ? WHERE id = ?`, state, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("there is no such agent: %w", ErrInvalid)
		}
		return s.recordEvent(ctx, tx, event, id, nil)
	})
	if err != nil {
		return fmt.Errorf("moving agent %s to %s: %w", id, state, err)
	}
	return nil
}

// RenameAgent sets the agent id's name. It records no event: the agent's
// event kinds are only created, paused, resumed and deleted
// (architecture-web §6.2). An empty name, or an unknown id, is ErrInvalid.
func (s *Store) RenameAgent(ctx context.Context, id, name string) error {
	if name == "" {
		return fmt.Errorf("renaming agent %s without a name: %w", id, ErrInvalid)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE agents SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("renaming agent %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("renaming agent %s: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("there is no agent %s: %w", id, ErrInvalid)
	}
	return nil
}

// DeleteAgent removes the agent id's row and records agent.deleted with the
// row's fields, so its history outlives it. Its suppressions and its holds
// in the contact register stay (architecture-web §6.3). An unknown id is
// ErrInvalid.
func (s *Store) DeleteAgent(ctx context.Context, id string) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var name, goal string
		var createdAt int64
		err := tx.QueryRowContext(ctx, `DELETE FROM agents WHERE id = ? RETURNING name, goal, created_at`, id).
			Scan(&name, &goal, &createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("there is no such agent: %w", ErrInvalid)
		}
		if err != nil {
			return err
		}
		return s.recordEvent(ctx, tx, "agent.deleted", id,
			map[string]any{"name": name, "goal": goal, "created_at": createdAt})
	})
	if err != nil {
		return fmt.Errorf("deleting agent %s: %w", id, err)
	}
	return nil
}

// scanAgent reads one row of agentColumns.
func scanAgent(row interface{ Scan(...any) error }) (Agent, error) {
	var a Agent
	var createdAt int64
	err := row.Scan(&a.ID, &a.Name, &a.Goal, &a.State, &a.EnvSlot, &createdAt)
	a.CreatedAt = fromMs(createdAt)
	return a, err
}
