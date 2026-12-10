package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Session reports whether token is a session that has not expired.
func (s *Service) Session(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var lastSeen, expires int64
	err := s.db.QueryRowContext(ctx, `SELECT last_seen_at, expires_at FROM sessions WHERE token_hash = ?`,
		digest(token)).Scan(&lastSeen, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the session: %w", err)
	}
	now := store.Ms(s.clock.Now())
	if now >= expires {
		return false, nil
	}
	// Hourly is enough to see when a session was last used, without a write
	// on every request.
	if now-lastSeen >= time.Hour.Milliseconds() {
		_, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, digest(token))
		if err != nil {
			return false, fmt.Errorf("updating the session: %w", err)
		}
	}
	return true, nil
}

// SignOut ends the session token.
func (s *Service) SignOut(ctx context.Context, token string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, digest(token)); err != nil {
		return fmt.Errorf("ending the session: %w", err)
	}
	return nil
}

// IssueSession returns a new session for host, for a request that is already
// signed in to hand on, such as the Postiz hand-off on a computer (§8).
func (s *Service) IssueSession(ctx context.Context, host string) (token string, err error) {
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		token, err = s.newSession(ctx, tx, host)
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// newSession stores a new session for host and returns its token.
func (s *Service) newSession(ctx context.Context, tx *sql.Tx, host string) (string, error) {
	token := randomToken()
	now := s.clock.Now()
	_, err := tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, host, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?)`, digest(token), host, store.Ms(now), store.Ms(now), store.Ms(now.Add(sessionLifetime)))
	if err != nil {
		return "", fmt.Errorf("saving the session: %w", err)
	}
	return token, nil
}

// cookie is the session cookie carrying token; an empty token clears it.
func (s *Service) cookie(token string) *http.Cookie {
	maxAge := int(sessionLifetime / time.Second)
	if token == "" {
		maxAge = -1
	}
	return &http.Cookie{Name: CookieName, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secure}
}

// randomToken returns 32 random bytes in base64url, for a session token or a
// setup code.
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails: crypto/rand crashes the program instead
	return base64.RawURLEncoding.EncodeToString(b)
}

// digest is the SHA-256 of a token or code, the only form either is stored in.
func digest(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
