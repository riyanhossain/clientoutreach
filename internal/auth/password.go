package auth

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// iterations is the PBKDF2 work factor for new hashes; each hash stores its
// own, so a later change still verifies older passwords.
const iterations = 600_000

// errSignedOut refuses a password change without a valid session.
var errSignedOut = errors.New("not signed in")

// owner is the owner account's row.
type owner struct {
	email      string
	hash, salt []byte
	iterations int
}

// loadOwner reads the owner account. Without one it returns a stand-in that
// matches no email and no password but costs the same to check, so a sign-in
// before setup takes as long as any other.
func (s *Service) loadOwner(ctx context.Context) (owner, bool, error) {
	var o owner
	err := s.db.QueryRowContext(ctx, `SELECT email, password_hash, salt, iterations FROM owner`).
		Scan(&o.email, &o.hash, &o.salt, &o.iterations)
	if errors.Is(err, sql.ErrNoRows) {
		return owner{salt: make([]byte, 16), iterations: iterations}, false, nil
	}
	if err != nil {
		return owner{}, false, fmt.Errorf("reading the owner: %w", err)
	}
	return o, true, nil
}

// matches reports whether password is o's. It always runs the full hash.
func (o owner) matches(password string) (bool, error) {
	got, err := pbkdf2.Key(sha256.New, password, o.salt, o.iterations, sha256.Size)
	if err != nil {
		return false, fmt.Errorf("hashing the password: %w", err)
	}
	return subtle.ConstantTimeCompare(got, o.hash) == 1, nil
}

// checkLength refuses a password outside 12 to 256 characters.
func checkLength(password string) error {
	if n := utf8.RuneCountInString(password); n < 12 || n > 256 {
		return ErrWeakPassword
	}
	return nil
}

// newHash checks password's length and returns its hash under a new salt.
func newHash(password string) (hash, salt []byte, err error) {
	if err := checkLength(password); err != nil {
		return nil, nil, err
	}
	salt = make([]byte, 16)
	_, _ = rand.Read(salt) // never fails: crypto/rand crashes the program instead
	if hash, err = pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size); err != nil {
		return nil, nil, fmt.Errorf("hashing the password: %w", err)
	}
	return hash, salt, nil
}

// ChangePassword sets a new password for the owner signed in with token, who
// must give the current one, and ends every other session. After 5 wrong
// current passwords within 15 minutes, the session gets ErrThrottled for 15
// minutes from the fifth.
func (s *Service) ChangePassword(ctx context.Context, token, oldPassword, newPassword string) error {
	ok, err := s.Session(ctx, token)
	if err != nil {
		return err
	}
	if !ok {
		return errSignedOut
	}
	// Checked first, so a too-short new password is not counted as a guess.
	if err := checkLength(newPassword); err != nil {
		return err
	}
	// The current password is what stops a stolen session from taking the
	// account, so guesses at it are throttled as sign-ins are.
	if err := s.throttle(ctx, sessionKey(digest(token))); err != nil {
		return err
	}
	o, found, err := s.loadOwner(ctx)
	if err != nil {
		return err
	}
	match, err := o.matches(oldPassword)
	if err != nil {
		return err
	}
	if !found || !match {
		return ErrBadCredentials
	}
	return s.setPassword(ctx, newPassword, digest(token))
}

// ResetPassword sets a new password for the owner and ends every session. It
// is for outreach reset-password, run where the service runs.
func (s *Service) ResetPassword(ctx context.Context, newPassword string) error {
	return s.setPassword(ctx, newPassword, nil)
}

// setPassword stores a new hash of password and ends every session but the
// one whose token hash is keep, clearing that session's guesses; a nil keep
// ends every session and lifts every lock, since an owner who forgot the
// password has usually just locked themselves out.
func (s *Service) setPassword(ctx context.Context, password string, keep []byte) error {
	hash, salt, err := newHash(password)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE owner SET password_hash = ?, salt = ?, iterations = ?, password_changed_at = ?`,
			hash, salt, iterations, store.Ms(s.clock.Now()))
		if err != nil {
			return fmt.Errorf("saving the password: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(errors.New("there is no owner account yet; open the link outreach setup-link prints"), err)
		}
		// With a nil keep this is "IS NOT NULL", true of every row.
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash IS NOT ?`, keep); err != nil {
			return fmt.Errorf("ending sessions: %w", err)
		}
		var key any // NULL: COALESCE makes the condition true of every row
		if keep != nil {
			key = sessionKey(keep)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sign_in_failures WHERE addr = COALESCE(?, addr)`, key); err != nil {
			return fmt.Errorf("clearing failures: %w", err)
		}
		return nil
	})
}

// sessionKey is the throttle key for guesses at the current password from the
// session whose token hash is h; no client address looks like it.
func sessionKey(h []byte) string { return "session " + hex.EncodeToString(h) }
