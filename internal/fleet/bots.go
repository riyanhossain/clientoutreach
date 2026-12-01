package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// ErrNoFreeSlot is returned for a bot that would be a sixth: every slot from
// 1 to 5 is taken, or the slot asked for is outside them.
var ErrNoFreeSlot = errors.New("no free bot slot")

// Bot is one bot in the register. Container and Port follow from Slot and are
// set by SaveBot; CreatedAt is set when the bot is created. EnvSlot is set by
// UseEnvironment only.
type Bot struct {
	Slot                  int // 1..5
	Slug, Name            string
	Goal                  fleetclient.Goal
	Brief                 string
	Container             string // "bot-1"
	Port                  int    // 7801..7805
	BudgetMicros          int64
	CreatedAt, ArchivedAt time.Time
	EnvSlot               int // the environment the bot uses; 0: none
}

// activeBotColumns are the columns Bots and Bot read; ArchivedAt is always
// zero for an active bot.
const activeBotColumns = `slot, slug, name, goal, brief, container, port, budget_micros, created_at,
	COALESCE(env_slot, 0)`

// Bots returns the active bots, in slot order.
func (s *Store) Bots(ctx context.Context) ([]Bot, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+activeBotColumns+` FROM bots WHERE archived_at IS NULL ORDER BY slot`)
	if err != nil {
		return nil, fmt.Errorf("listing bots: %w", err)
	}
	defer rows.Close()
	var bots []Bot
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, fmt.Errorf("listing bots: %w", err)
		}
		bots = append(bots, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing bots: %w", err)
	}
	return bots, nil
}

// Bot returns the active bot in slot, if there is one.
func (s *Store) Bot(ctx context.Context, slot int) (Bot, bool, error) {
	b, err := scanBot(s.db.QueryRowContext(ctx,
		`SELECT `+activeBotColumns+` FROM bots WHERE slot = ? AND archived_at IS NULL`, slot))
	if errors.Is(err, sql.ErrNoRows) {
		return Bot{}, false, nil
	}
	if err != nil {
		return Bot{}, false, fmt.Errorf("reading the bot in slot %d: %w", slot, err)
	}
	return b, true, nil
}

// FreeSlot returns the lowest slot with no active bot.
func (s *Store) FreeSlot(ctx context.Context) (int, bool, error) {
	bots, err := s.Bots(ctx)
	if err != nil {
		return 0, false, err
	}
	taken := make(map[int]bool, len(bots))
	for _, b := range bots {
		taken[b.Slot] = true
	}
	for slot := 1; slot <= maxBots; slot++ {
		if !taken[slot] {
			return slot, true, nil
		}
	}
	return 0, false, nil
}

// SaveBot updates the active bot in b.Slot, keeping its CreatedAt, or creates
// b there when the slot is empty or archived, and records bot.updated or
// bot.created. Container and Port are set from the slot; the caller's values
// are ignored, as is EnvSlot: an update keeps the bot's environment, and a new
// bot uses none. A slot outside 1 to 5 is ErrNoFreeSlot, and a slug another
// active bot uses is ErrInvalid.
func (s *Store) SaveBot(ctx context.Context, b Bot) error {
	if !validSlot(b.Slot) {
		return fmt.Errorf("saving the bot in slot %d: %w", b.Slot, ErrNoFreeSlot)
	}
	b.Container, b.Port = fmt.Sprintf("bot-%d", b.Slot), 7800+b.Slot

	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var other int
		err := tx.QueryRowContext(ctx, `SELECT slot FROM bots WHERE slug = ? AND archived_at IS NULL AND slot != ?`,
			b.Slug, b.Slot).Scan(&other)
		if err == nil {
			return fmt.Errorf("slug %q is used by the bot in slot %d: %w", b.Slug, other, ErrInvalid)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		res, err := tx.ExecContext(ctx, `UPDATE bots SET slug = ?, name = ?, goal = ?, brief = ?, budget_micros = ?
			WHERE slot = ? AND archived_at IS NULL`, b.Slug, b.Name, b.Goal, b.Brief, b.BudgetMicros, b.Slot)
		if err != nil {
			return err
		}
		updated, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if updated == 1 {
			return s.recordEvent(ctx, tx, "bot.updated", b.Slot, botDetail(b))
		}

		// An archived bot's row gives way to the new one; its history is in its
		// bot.archived event.
		_, err = tx.ExecContext(ctx, `INSERT INTO bots
			(slot, slug, name, goal, brief, container, port, budget_micros, created_at, archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
			ON CONFLICT (slot) DO UPDATE SET slug = excluded.slug, name = excluded.name, goal = excluded.goal,
				brief = excluded.brief, container = excluded.container, port = excluded.port,
				budget_micros = excluded.budget_micros, created_at = excluded.created_at, archived_at = NULL,
				env_slot = NULL`,
			b.Slot, b.Slug, b.Name, b.Goal, b.Brief, b.Container, b.Port, b.BudgetMicros, ms(s.clock.Now()))
		if err != nil {
			return err
		}
		return s.recordEvent(ctx, tx, "bot.created", b.Slot, botDetail(b))
	})
	if err != nil {
		return fmt.Errorf("saving the bot in slot %d: %w", b.Slot, err)
	}
	return nil
}

// ArchiveBot archives the active bot in slot, which frees the slot, and
// records bot.archived with the row's fields so its history outlives the row.
func (s *Store) ArchiveBot(ctx context.Context, slot int) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var b Bot
		var createdAt int64
		err := tx.QueryRowContext(ctx, `UPDATE bots SET archived_at = ? WHERE slot = ? AND archived_at IS NULL
			RETURNING slug, name, goal, brief, budget_micros, created_at`, ms(s.clock.Now()), slot).
			Scan(&b.Slug, &b.Name, &b.Goal, &b.Brief, &b.BudgetMicros, &createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("there is no bot in that slot")
		}
		if err != nil {
			return err
		}
		detail := botDetail(b)
		detail["created_at"] = createdAt
		return s.recordEvent(ctx, tx, "bot.archived", slot, detail)
	})
	if err != nil {
		return fmt.Errorf("archiving the bot in slot %d: %w", slot, err)
	}
	return nil
}

// scanBot reads one row of activeBotColumns.
func scanBot(row interface{ Scan(...any) error }) (Bot, error) {
	var b Bot
	var createdAt int64
	err := row.Scan(&b.Slot, &b.Slug, &b.Name, &b.Goal, &b.Brief, &b.Container, &b.Port, &b.BudgetMicros, &createdAt,
		&b.EnvSlot)
	b.CreatedAt = fromMs(createdAt)
	return b, err
}

// botDetail is what a bot's events record about it.
func botDetail(b Bot) map[string]any {
	return map[string]any{"slug": b.Slug, "name": b.Name, "goal": b.Goal, "brief": b.Brief, "budget_micros": b.BudgetMicros}
}
