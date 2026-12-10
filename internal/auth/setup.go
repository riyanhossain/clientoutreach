package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// errBadEmail refuses an owner email without an @.
var errBadEmail = errors.New("the email needs an @")

// SetupLink makes a new one-time setup code while no owner account exists,
// replacing any earlier one, and returns the link that carries it. Once the
// owner exists it makes no code and returns ok false, with link the address
// to sign in at.
func (s *Service) SetupLink(ctx context.Context) (link string, ok bool, err error) {
	code := randomToken()
	var exists bool
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM owner)`).Scan(&exists); err != nil {
			return fmt.Errorf("checking for the owner: %w", err)
		}
		if exists {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM setup`); err != nil {
			return fmt.Errorf("clearing the setup code: %w", err)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO setup (code_hash, created_at) VALUES (?, ?)`,
			digest(code), store.Ms(s.clock.Now()))
		if err != nil {
			return fmt.Errorf("saving the setup code: %w", err)
		}
		return nil
	})
	switch {
	case err != nil:
		return "", false, err
	case exists:
		return s.base, false, nil
	}
	return s.base + "/setup?code=" + code, true, nil
}

// CreateOwner creates the owner account with the latest setup code, clears
// the code, and returns a session for the new owner.
func (s *Service) CreateOwner(ctx context.Context, code, email, password string) (token string, err error) {
	email = normalEmail(email)
	// The hash runs inside the transaction, so two requests carrying the code
	// cannot both create an owner. Only the holder of the code gets that far.
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM owner)`).Scan(&exists); err != nil {
			return fmt.Errorf("checking for the owner: %w", err)
		}
		if exists {
			return ErrOwnerExists
		}
		var stored []byte
		err := tx.QueryRowContext(ctx, `SELECT code_hash FROM setup`).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrBadCode
		}
		if err != nil {
			return fmt.Errorf("reading the setup code: %w", err)
		}
		if subtle.ConstantTimeCompare(digest(code), stored) != 1 {
			return ErrBadCode
		}
		if !strings.Contains(email, "@") {
			return errBadEmail
		}
		hash, salt, err := newHash(password)
		if err != nil {
			return err
		}
		now := store.Ms(s.clock.Now())
		_, err = tx.ExecContext(ctx, `INSERT INTO owner (email, password_hash, salt, iterations, created_at, password_changed_at)
			VALUES (?, ?, ?, ?, ?, ?)`, email, hash, salt, iterations, now, now)
		if err != nil {
			return fmt.Errorf("saving the owner: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM setup`); err != nil {
			return fmt.Errorf("clearing the setup code: %w", err)
		}
		token, err = s.newSession(ctx, tx, s.host)
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// normalEmail is email as stored and compared: the owner may type it with
// other capitals or stray spaces.
func normalEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
