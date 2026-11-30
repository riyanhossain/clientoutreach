package strategy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

const versionColumns = `id, version, status, origin, COALESCE(based_on, 0), dictated_text, sections_json, missing_json,
	fail_reason, created_at, COALESCE(decided_at, 0)`

func scanVersion(scan func(dest ...any) error) (Version, error) {
	var v Version
	var sections, missing string
	var createdAt, decidedAt int64
	err := scan(&v.ID, &v.Version, &v.Status, &v.Origin, &v.BasedOn, &v.DictatedText, &sections, &missing,
		&v.FailReason, &createdAt, &decidedAt)
	if err != nil {
		return Version{}, err
	}
	if err := json.Unmarshal([]byte(sections), &v.Sections); err != nil {
		return Version{}, fmt.Errorf("decoding sections of strategy %d: %w", v.ID, err)
	}
	if err := json.Unmarshal([]byte(missing), &v.Missing); err != nil {
		return Version{}, fmt.Errorf("decoding missing of strategy %d: %w", v.ID, err)
	}
	v.CreatedAt, v.DecidedAt = store.FromMs(createdAt), store.FromMs(decidedAt)
	return v, nil
}

// find returns the one version the query selects, and false when there is
// none.
func (s *Service) find(ctx context.Context, where string, args ...any) (Version, bool, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx, `SELECT `+versionColumns+` FROM strategies `+where, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, fmt.Errorf("reading strategy: %w", err)
	}
	return v, true, nil
}

// Approved returns the approved version, and false when there is none.
func (s *Service) Approved(ctx context.Context) (Version, bool, error) {
	return s.find(ctx, `WHERE status = 'approved'`)
}

// Latest returns the version with the highest number, and false when there
// is none.
func (s *Service) Latest(ctx context.Context) (Version, bool, error) {
	return s.find(ctx, `ORDER BY version DESC LIMIT 1`)
}

// Get returns version id, or an error when there is none.
func (s *Service) Get(ctx context.Context, id int64) (Version, error) {
	v, ok, err := s.find(ctx, `WHERE id = ?`, id)
	if err == nil && !ok {
		err = fmt.Errorf("strategy %d: %w", id, sql.ErrNoRows)
	}
	return v, err
}

// List returns every version, newest first.
func (s *Service) List(ctx context.Context) ([]Version, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+versionColumns+` FROM strategies ORDER BY version DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing strategies: %w", err)
	}
	defer rows.Close()
	versions := []Version{}
	for rows.Next() {
		v, err := scanVersion(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("listing strategies: %w", err)
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing strategies: %w", err)
	}
	return versions, nil
}

// insert stores v as the next version inside tx and returns its id and
// number.
func (s *Service) insert(ctx context.Context, tx *sql.Tx, v Version) (int64, int, error) {
	sections, err := json.Marshal(v.Sections)
	if err != nil {
		return 0, 0, fmt.Errorf("encoding sections: %w", err)
	}
	missing, err := json.Marshal(v.Missing)
	if err != nil {
		return 0, 0, fmt.Errorf("encoding missing: %w", err)
	}
	basedOn := sql.NullInt64{Int64: v.BasedOn, Valid: v.BasedOn != 0}
	var id int64
	var number int
	err = tx.QueryRowContext(ctx, `INSERT INTO strategies (version, status, origin, based_on, dictated_text,
		sections_json, missing_json, fail_reason, created_at)
		VALUES ((SELECT COALESCE(MAX(version), 0) + 1 FROM strategies), ?, ?, ?, ?, ?, ?, '', ?)
		RETURNING id, version`,
		v.Status, v.Origin, basedOn, v.DictatedText, string(sections), string(missing), store.Ms(s.clock.Now())).
		Scan(&id, &number)
	if err != nil {
		return 0, 0, fmt.Errorf("saving strategy: %w", err)
	}
	return id, number, nil
}
