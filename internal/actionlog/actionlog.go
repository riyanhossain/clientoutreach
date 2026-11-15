// Package actionlog is the append-only log of everything the bot does. The
// dashboard reads only from it, so every state change records a row here,
// in the same transaction as the change where there is one.
package actionlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	defaultLimit = 100
	maxLimit     = 1000
)

// Result is how an action ended: ResultSuccess, ResultFailed or ResultSkipped.
type Result string

// Entry is one row of the action log. Zero CampaignID, LeadID and VariantID
// mean "none".
//
// Detail must never hold message bodies, secrets or full email addresses of
// leads: the log is shown on the dashboard and kept forever, so callers pass
// ids and short labels instead.
type Entry struct {
	ID                            int64
	At                            time.Time
	Type, Channel                 string
	CampaignID, LeadID, VariantID int64
	PromptID                      string
	PromptVersion                 int
	Model                         string
	Result                        Result
	Reason                        string
	Duration                      time.Duration
	CostMicros                    int64
	Detail                        map[string]any
}

// Filter selects entries. Zero fields match everything. Since is inclusive
// and Until exclusive. Limit defaults to 100 and is capped at 1,000.
type Filter struct {
	Types              []string
	Channel            string
	LeadID, CampaignID int64
	Since, Until       time.Time
	Limit, Offset      int
}

// Log records and reads actions. It has no way to change or remove a row.
type Log struct {
	db    *sql.DB
	clock clock.Clock
}

// New returns a Log over db that stamps entries with c's time.
func New(db *sql.DB, c clock.Clock) *Log { return &Log{db: db, clock: c} }

// Record writes e in its own transaction and returns its id. See RecordTx.
func (l *Log) Record(ctx context.Context, e Entry) (int64, error) {
	var id int64
	err := store.InTx(ctx, l.db, func(tx *sql.Tx) error {
		var err error
		id, err = l.RecordTx(ctx, tx, e)
		return err
	})
	return id, err
}

// RecordTx writes e inside tx and returns its id, so the entry commits or
// rolls back with the change it describes. A zero At becomes the clock's
// time and an empty Result becomes ResultSuccess. An unknown Type is an
// error and writes nothing.
func (l *Log) RecordTx(ctx context.Context, tx *sql.Tx, e Entry) (int64, error) {
	if !knownType(e.Type) {
		return 0, fmt.Errorf("recording action: unknown type %q", e.Type)
	}
	if e.At.IsZero() {
		e.At = l.clock.Now()
	}
	if e.Result == "" {
		e.Result = ResultSuccess
	}
	detail := "{}"
	if e.Detail != nil {
		b, err := json.Marshal(e.Detail)
		if err != nil {
			return 0, fmt.Errorf("recording action %s: encoding detail: %w", e.Type, err)
		}
		detail = string(b)
	}

	res, err := tx.ExecContext(ctx, `INSERT INTO actions
		(at, type, channel, campaign_id, lead_id, variant_id, prompt_id, prompt_version,
		 model, result, reason, duration_ms, cost_micros, detail_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		store.Ms(e.At), e.Type, e.Channel, nullID(e.CampaignID), nullID(e.LeadID), nullID(e.VariantID),
		e.PromptID, e.PromptVersion, e.Model, string(e.Result), e.Reason,
		e.Duration.Milliseconds(), e.CostMicros, detail)
	if err != nil {
		return 0, fmt.Errorf("recording action %s: %w", e.Type, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("recording action %s: reading id: %w", e.Type, err)
	}
	return id, nil
}

// List returns the entries matching f, newest first.
func (l *Log) List(ctx context.Context, f Filter) ([]Entry, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	where, args := f.where()

	rows, err := l.db.QueryContext(ctx, `SELECT id, at, type, channel, campaign_id, lead_id, variant_id,
		prompt_id, prompt_version, model, result, reason, duration_ms, cost_micros, detail_json
		FROM actions`+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, f.Offset)...)
	if err != nil {
		return nil, fmt.Errorf("listing actions: %w", err)
	}
	defer rows.Close()

	entries := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("listing actions: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing actions: %w", err)
	}
	return entries, nil
}

// CountByType returns the number of entries of each type matching f. Limit
// and Offset are ignored.
func (l *Log) CountByType(ctx context.Context, f Filter) (map[string]int, error) {
	where, args := f.where()
	rows, err := l.db.QueryContext(ctx, `SELECT type, COUNT(*) FROM actions`+where+` GROUP BY type`, args...)
	if err != nil {
		return nil, fmt.Errorf("counting actions: %w", err)
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var typ string
		var n int
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, fmt.Errorf("counting actions: %w", err)
		}
		counts[typ] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting actions: %w", err)
	}
	return counts, nil
}

// where returns the WHERE clause for f, or "" when f matches everything,
// and its arguments. Only placeholders are written into the SQL.
func (f Filter) where() (string, []any) {
	var conds []string
	var args []any
	if len(f.Types) > 0 {
		conds = append(conds, "type IN (?"+strings.Repeat(", ?", len(f.Types)-1)+")")
		for _, t := range f.Types {
			args = append(args, t)
		}
	}
	if f.Channel != "" {
		conds = append(conds, "channel = ?")
		args = append(args, f.Channel)
	}
	if f.LeadID != 0 {
		conds = append(conds, "lead_id = ?")
		args = append(args, f.LeadID)
	}
	if f.CampaignID != 0 {
		conds = append(conds, "campaign_id = ?")
		args = append(args, f.CampaignID)
	}
	if !f.Since.IsZero() {
		conds = append(conds, "at >= ?")
		args = append(args, store.Ms(f.Since))
	}
	if !f.Until.IsZero() {
		conds = append(conds, "at < ?")
		args = append(args, store.Ms(f.Until))
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func scanEntry(rows *sql.Rows) (Entry, error) {
	var e Entry
	var at, durationMs int64
	var campaignID, leadID, variantID sql.NullInt64
	var result, detail string
	err := rows.Scan(&e.ID, &at, &e.Type, &e.Channel, &campaignID, &leadID, &variantID,
		&e.PromptID, &e.PromptVersion, &e.Model, &result, &e.Reason, &durationMs, &e.CostMicros, &detail)
	if err != nil {
		return Entry{}, err
	}
	if err := json.Unmarshal([]byte(detail), &e.Detail); err != nil {
		return Entry{}, fmt.Errorf("decoding detail of action %d: %w", e.ID, err)
	}
	e.At = store.FromMs(at)
	e.CampaignID, e.LeadID, e.VariantID = campaignID.Int64, leadID.Int64, variantID.Int64
	e.Result = Result(result)
	e.Duration = time.Duration(durationMs) * time.Millisecond
	return e, nil
}

// nullID stores the "none" id 0 as NULL.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
