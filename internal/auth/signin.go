package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// throttleWindow is both how close together 5 failures must be to lock an
// address and how long the lock lasts from the fifth.
const throttleWindow = 15 * time.Minute

// SignIn returns a new session when email and password are the owner's. A
// wrong email and a wrong password give the same ErrBadCredentials after the
// same work. After 5 failures from addr within 15 minutes, addr gets
// ErrThrottled for 15 minutes from the fifth.
func (s *Service) SignIn(ctx context.Context, email, password, addr string) (token string, err error) {
	if err := s.throttle(ctx, addr); err != nil {
		return "", err
	}

	o, found, err := s.loadOwner(ctx)
	if err != nil {
		return "", err
	}
	match, err := o.matches(password)
	if err != nil {
		return "", err
	}
	sameEmail := subtle.ConstantTimeCompare([]byte(normalEmail(email)), []byte(o.email)) == 1
	if !found || !sameEmail || !match {
		return "", ErrBadCredentials
	}

	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sign_in_failures WHERE addr = ?`, addr); err != nil {
			return fmt.Errorf("clearing sign-in failures: %w", err)
		}
		token, err = s.newSession(ctx, tx, s.host)
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// throttle answers ErrThrottled while 5 of key's failures within 15 minutes
// lock it, until 15 minutes after the fifth. Otherwise it records this attempt
// as a failure before its hash runs, cleared only by a success, so guesses
// sent at once cannot all pass the check while the first is still hashing.
func (s *Service) throttle(ctx context.Context, key string) error {
	now := s.clock.Now()
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var locked bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM sign_in_failures AS f
			WHERE f.addr = ? AND f.at > ?
			  AND (SELECT COUNT(*) FROM sign_in_failures AS g
			       WHERE g.addr = f.addr AND g.at > f.at - ? AND g.at <= f.at) >= 5)`,
			key, store.Ms(now.Add(-throttleWindow)), throttleWindow.Milliseconds()).Scan(&locked)
		if err != nil {
			return fmt.Errorf("checking failures: %w", err)
		}
		if locked {
			return ErrThrottled
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sign_in_failures (addr, at) VALUES (?, ?)`, key, store.Ms(now)); err != nil {
			return fmt.Errorf("recording the attempt: %w", err)
		}
		// A failure older than two windows can no longer lock anyone.
		_, err = tx.ExecContext(ctx, `DELETE FROM sign_in_failures WHERE at <= ?`, store.Ms(now.Add(-2*throttleWindow)))
		return err
	})
}
