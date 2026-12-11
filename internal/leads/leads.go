// Package leads stores the people and businesses the bot may contact, with
// the addresses, handles and sites they were found through. It merges
// duplicates so one person or business is one lead, and moves leads through
// the pipeline, recording every change in the action log.
package leads

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	kindBusiness = "business"
	kindPerson   = "person"

	defaultListLimit = 50
	maxListLimit     = 500
)

// Lead is one person or business. Kind is "business" or "person"; Domain is
// the normalised host of Website; Country is an upper-case ISO 3166-1
// alpha-2 code or empty. Score is 0 until the lead is scored. Source and
// SourceRef are where the lead was first found.
type Lead struct {
	ID                                                  int64
	Kind, Name, Website, Domain, Country, City, Segment string
	Stage                                               Stage
	Score                                               int
	ScoreReason, Source, SourceRef                      string
	CreatedAt, UpdatedAt                                time.Time
}

// Identity is one way to reach a lead: an address, a handle or a site on a
// channel. Kind is "email", "handle" or "url". Normalized is Value in the
// form identities are compared by, and is unique per channel. Published
// means the lead made the address public themselves.
type Identity struct {
	ID, LeadID                       int64
	Channel, Kind, Value, Normalized string
	Published                        bool
}

// NewLead is a lead as a source found it, before it is stored or merged.
// Source and SourceRef together identify it within its source and are
// required.
type NewLead struct {
	Kind, Name, Website, Country, City, Segment, Source, SourceRef string
	Identities                                                     []Identity
}

// Filter selects leads for List. Zero fields match everything. Query
// matches a substring of the name or domain. Limit defaults to 50 and is
// capped at 500.
type Filter struct {
	Stages                  []Stage
	Segment, Country, Query string
	Limit, Offset           int
}

// invalidError is a lead or identity that cannot be stored as given.
// ImportCSV reports it as a skipped row instead of stopping the import.
type invalidError struct{ msg string }

func (e invalidError) Error() string { return e.msg }

func invalidf(format string, args ...any) error {
	return invalidError{msg: fmt.Sprintf(format, args...)}
}

// rowQuerier is what single-row reads run on: the pool or a transaction.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Service stores leads and their identities.
type Service struct {
	db    *sql.DB
	log   *actionlog.Log
	clock clock.Clock
}

// New returns a Service over db that records changes in l and stamps them
// with c's time.
func New(db *sql.DB, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, log: l, clock: c}
}

const leadColumns = `id, kind, name, website, domain, country, city, segment, stage,
	COALESCE(score, 0), score_reason, source, source_ref, created_at, updated_at`

func scanLead(scan func(dest ...any) error) (Lead, error) {
	var l Lead
	var stage string
	var created, updated int64
	err := scan(&l.ID, &l.Kind, &l.Name, &l.Website, &l.Domain, &l.Country, &l.City, &l.Segment, &stage,
		&l.Score, &l.ScoreReason, &l.Source, &l.SourceRef, &created, &updated)
	l.Stage = Stage(stage)
	l.CreatedAt, l.UpdatedAt = store.FromMs(created), store.FromMs(updated)
	return l, err
}

func getLead(ctx context.Context, q rowQuerier, id int64) (Lead, error) {
	l, err := scanLead(q.QueryRowContext(ctx, `SELECT `+leadColumns+` FROM leads WHERE id = ?`, id).Scan)
	if err != nil {
		return Lead{}, fmt.Errorf("getting lead %d: %w", id, err)
	}
	return l, nil
}

// Get returns lead id, or an error wrapping sql.ErrNoRows when there is none.
func (s *Service) Get(ctx context.Context, id int64) (Lead, error) {
	return getLead(ctx, s.db, id)
}

// List returns the leads matching f, newest first.
func (s *Service) List(ctx context.Context, f Filter) ([]Lead, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	limit = min(limit, maxListLimit)
	where, args := f.where()

	rows, err := s.db.QueryContext(ctx, `SELECT `+leadColumns+` FROM leads`+where+
		` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, fmt.Errorf("listing leads: %w", err)
	}
	defer rows.Close()

	leads := []Lead{}
	for rows.Next() {
		l, err := scanLead(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing leads: %w", err)
		}
		leads = append(leads, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing leads: %w", err)
	}
	return leads, nil
}

// Count returns how many leads match f, ignoring its Limit and Offset.
func (s *Service) Count(ctx context.Context, f Filter) (int, error) {
	where, args := f.where()
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM leads`+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting leads: %w", err)
	}
	return n, nil
}

// where returns the WHERE clause for f, or "" when f matches everything,
// and its arguments. Only placeholders are written into the SQL.
func (f Filter) where() (string, []any) {
	var conds []string
	var args []any
	if len(f.Stages) > 0 {
		conds = append(conds, "stage IN (?"+strings.Repeat(", ?", len(f.Stages)-1)+")")
		for _, st := range f.Stages {
			args = append(args, string(st))
		}
	}
	if f.Segment != "" {
		conds = append(conds, "segment = ?")
		args = append(args, f.Segment)
	}
	if f.Country != "" {
		conds = append(conds, "country = ?")
		args = append(args, strings.ToUpper(f.Country))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		conds = append(conds, `(name LIKE ? ESCAPE '\' OR domain LIKE ? ESCAPE '\')`)
		// The owner's search text is matched literally, so "100%" is not a
		// wildcard.
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		args = append(args, pattern, pattern)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// SetScore stores lead id's fit score and its reason, and records
// lead.scored in the same transaction. A score outside 0–100 is an error.
func (s *Service) SetScore(ctx context.Context, id int64, score int, reason string) error {
	if score < 0 || score > 100 {
		return fmt.Errorf("scoring lead %d: score %d is outside 0–100", id, score)
	}
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE leads SET score = ?, score_reason = ?, updated_at = ? WHERE id = ?`,
			score, reason, store.Ms(s.clock.Now()), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type:   actionlog.LeadScored,
			LeadID: id,
			Detail: map[string]any{"score": score},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("scoring lead %d: %w", id, err)
	}
	return nil
}
