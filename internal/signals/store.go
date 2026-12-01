// Package signals records why the bot may contact a person on a browser
// network, and holds the rule that no browser action goes out without such a
// signal (architecture-fleet §16.7, invariant R6-6).
package signals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// maxTextChars is how much of a signal's text is kept.
const maxTextChars = 1000

// Signal is one row of the signals table: something the person did on
// Channel that lets the bot contact them there. Kind is "intent_post",
// "comment_reply", "connection_accepted" or "message"; ExternalID is the
// network's own id for it, and At when it happened there. A zero CampaignID
// means none, and a zero DraftedAt that no draft has been made from it yet.
type Signal struct {
	ID, LeadID, CampaignID               int64
	Channel, Kind, URL, Text, ExternalID string
	At, DraftedAt                        time.Time
}

// Store reads and writes the signals table.
type Store struct {
	db  *sql.DB
	log *actionlog.Log
	clk clock.Clock
}

// New returns a Store over db that records to l and stamps rows with c's time.
func New(db *sql.DB, l *actionlog.Log, c clock.Clock) *Store {
	return &Store{db: db, log: l, clk: c}
}

const columns = `id, lead_id, campaign_id, channel, kind, url, text, external_id, at, drafted_at`

// Record keeps sg, its text cut to 1,000 characters, and records
// signal.recorded in the same transaction. A signal already kept under the
// same channel, kind and external id is a repeat: Record returns the first
// one's id with created false and writes nothing. sg.ID and sg.DraftedAt are
// ignored. An empty ExternalID is refused, since it is what keeps a signal
// once.
func (s *Store) Record(ctx context.Context, sg Signal) (id int64, created bool, err error) {
	if sg.ExternalID == "" {
		return 0, false, errors.New("recording signal: the external id is empty")
	}
	if r := []rune(sg.Text); len(r) > maxTextChars {
		sg.Text = string(r[:maxTextChars])
	}
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO signals (lead_id, campaign_id, channel, kind, url, text,
			external_id, at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (channel, kind, external_id) DO NOTHING`,
			sg.LeadID, nullID(sg.CampaignID), sg.Channel, sg.Kind, sg.URL, sg.Text, sg.ExternalID,
			store.Ms(sg.At), store.Ms(s.clk.Now()))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return tx.QueryRowContext(ctx, `SELECT id FROM signals WHERE channel = ? AND kind = ? AND external_id = ?`,
				sg.Channel, sg.Kind, sg.ExternalID).Scan(&id)
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		created = true
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SignalRecorded, Channel: sg.Channel,
			CampaignID: sg.CampaignID, LeadID: sg.LeadID, Detail: map[string]any{"signal_id": id, "kind": sg.Kind}})
		return err
	})
	if err != nil {
		return 0, false, fmt.Errorf("recording %s signal for lead %d: %w", sg.Kind, sg.LeadID, err)
	}
	return id, created, nil
}

// Get returns the signal with id. A missing signal is an error wrapping
// sql.ErrNoRows.
func (s *Store) Get(ctx context.Context, id int64) (Signal, error) {
	sg, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM signals WHERE id = ?`, id))
	if err != nil {
		return Signal{}, fmt.Errorf("getting signal %d: %w", id, err)
	}
	return sg, nil
}

// ListByLead returns a lead's signals, oldest first.
func (s *Store) ListByLead(ctx context.Context, leadID int64) ([]Signal, error) {
	return s.list(ctx, `SELECT `+columns+` FROM signals WHERE lead_id = ? ORDER BY at, id`, leadID)
}

// Undrafted returns at most limit signals that no draft has been made from,
// oldest first.
func (s *Store) Undrafted(ctx context.Context, limit int) ([]Signal, error) {
	return s.list(ctx, `SELECT `+columns+` FROM signals WHERE drafted_at IS NULL ORDER BY at, id LIMIT ?`, limit)
}

// SetDrafted marks signal id as drafted now, in tx, the caller's transaction,
// so the mark commits with the draft made from it. A missing signal is an
// error wrapping sql.ErrNoRows.
func (s *Store) SetDrafted(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE signals SET drafted_at = ? WHERE id = ?`, store.Ms(s.clk.Now()), id)
	if err != nil {
		return fmt.Errorf("marking signal %d drafted: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("marking signal %d drafted: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("marking signal %d drafted: %w", id, sql.ErrNoRows)
	}
	return nil
}

func (s *Store) list(ctx context.Context, query string, args ...any) ([]Signal, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing signals: %w", err)
	}
	defer rows.Close()

	var sgs []Signal
	for rows.Next() {
		sg, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning signal: %w", err)
		}
		sgs = append(sgs, sg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading signals: %w", err)
	}
	return sgs, nil
}

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// scan reads one row in the order of columns. Its error is returned as is,
// so callers can test for sql.ErrNoRows and add their own context.
func scan(row scanner) (Signal, error) {
	var (
		sg                    Signal
		campaignID, draftedAt sql.NullInt64
		at                    int64
	)
	err := row.Scan(&sg.ID, &sg.LeadID, &campaignID, &sg.Channel, &sg.Kind, &sg.URL, &sg.Text,
		&sg.ExternalID, &at, &draftedAt)
	if err != nil {
		return Signal{}, err
	}
	sg.CampaignID = campaignID.Int64
	sg.At = store.FromMs(at)
	sg.DraftedAt = store.FromMs(draftedAt.Int64)
	return sg, nil
}

// nullID stores a zero id as NULL, so campaign_id keeps meaning "none".
func nullID(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
