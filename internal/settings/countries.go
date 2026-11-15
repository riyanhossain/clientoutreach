package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// EmailMode is how cold email may be used in a country: "on",
// "published_only" (only addresses the business publishes), "companies_only",
// or "off".
type EmailMode string

// Country is a target market and its cold email rule. VerifiedAt is when the
// owner last set the mode, and Note records what the decision was based on.
type Country struct {
	Code, Name string
	Tier       int
	EmailMode  EmailMode
	VerifiedAt time.Time
	Note       string
}

// Countries returns every target country, ordered by tier, then name.
func (s *Store) Countries(ctx context.Context) ([]Country, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, name, tier, email_mode, verified_at, note FROM countries ORDER BY tier, name`)
	if err != nil {
		return nil, fmt.Errorf("listing countries: %w", err)
	}
	defer rows.Close()
	var countries []Country
	for rows.Next() {
		c, err := scanCountry(rows)
		if err != nil {
			return nil, err
		}
		countries = append(countries, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing countries: %w", err)
	}
	return countries, nil
}

// Country returns the country with the given ISO code, and false when it is
// not a target country.
func (s *Store) Country(ctx context.Context, code string) (Country, bool, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT code, name, tier, email_mode, verified_at, note FROM countries WHERE code = ?`, code)
	c, err := scanCountry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Country{}, false, nil
	}
	if err != nil {
		return Country{}, false, err
	}
	return c, true, nil
}

// SetCountryEmailMode sets a country's email mode and records note and the
// time. Any mode other than off must say what it was checked against.
func (s *Store) SetCountryEmailMode(ctx context.Context, code string, m EmailMode, note string) error {
	switch m {
	case "on", "published_only", "companies_only", "off":
	default:
		return fmt.Errorf("unknown email mode %q", m)
	}
	if m != "off" && note == "" {
		return fmt.Errorf("email mode %q for %s needs a note saying what it was checked against", m, code)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE countries SET email_mode = ?, note = ?, verified_at = ? WHERE code = ?`,
		string(m), note, store.Ms(s.clock.Now()), code)
	if err != nil {
		return fmt.Errorf("setting email mode for %s: %w", code, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("setting email mode for %s: %w", code, err)
	}
	if n == 0 {
		return fmt.Errorf("unknown country %q", code)
	}
	return nil
}

// SeedCountries inserts the target countries that are missing and leaves
// existing rows, which the owner may have changed, as they are. The inserts
// share one transaction: their own on a Store from New, the caller's on a
// Store from WithTx.
func (s *Store) SeedCountries(ctx context.Context) error {
	if db, ok := s.db.(*sql.DB); ok {
		return store.InTx(ctx, db, func(tx *sql.Tx) error { return s.WithTx(tx).SeedCountries(ctx) })
	}
	for _, c := range seedCountries() {
		_, err := s.db.ExecContext(ctx,
			`INSERT INTO countries (code, name, tier, email_mode, note) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (code) DO NOTHING`,
			c.Code, c.Name, c.Tier, string(c.EmailMode), c.Note)
		if err != nil {
			return fmt.Errorf("seeding country %s: %w", c.Code, err)
		}
	}
	return nil
}

func scanCountry(row interface{ Scan(...any) error }) (Country, error) {
	var (
		c          Country
		mode       string
		verifiedAt sql.NullInt64
	)
	if err := row.Scan(&c.Code, &c.Name, &c.Tier, &mode, &verifiedAt, &c.Note); err != nil {
		return Country{}, fmt.Errorf("reading country: %w", err)
	}
	c.EmailMode = EmailMode(mode)
	c.VerifiedAt = store.FromMs(verifiedAt.Int64)
	return c, nil
}
