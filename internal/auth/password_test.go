package auth_test

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

func TestShortPasswordRefused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, password string
		want           error
	}{
		{"11 characters", strings.Repeat("a", 11), auth.ErrWeakPassword},
		// Characters, not bytes: six two-byte letters are six characters.
		{"12 bytes, 6 characters", strings.Repeat("é", 6), auth.ErrWeakPassword},
		{"257 characters", strings.Repeat("a", 257), auth.ErrWeakPassword},
		{"12 characters", strings.Repeat("a", 12), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, _ := newService(t, auth.Config{})
			_, err := s.CreateOwner(context.Background(), setupCode(t, s), ownerEmail, c.password)
			if !errors.Is(err, c.want) {
				t.Errorf("CreateOwner = %v, want %v", err, c.want)
			}
		})
	}
	t.Run("reset to 11 characters", func(t *testing.T) {
		t.Parallel()
		s, _ := newService(t, auth.Config{})
		withOwner(t, s)
		if err := s.ResetPassword(context.Background(), strings.Repeat("a", 11)); !errors.Is(err, auth.ErrWeakPassword) {
			t.Errorf("ResetPassword = %v, want ErrWeakPassword", err)
		}
	})
}

func TestEmailWithoutAtRefused(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	if _, err := s.CreateOwner(context.Background(), setupCode(t, s), "owner.example.com", ownerPassword); err == nil {
		t.Fatal("CreateOwner accepted an email without @")
	}
	if n := count(t, s, "owner"); n != 0 {
		t.Errorf("%d owner rows, want 0", n)
	}
}

func TestPasswordStoredAsPBKDF2With600000Iterations(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	withOwner(t, s)

	var hash, salt []byte
	var iterations int
	err := auth.DB(s).QueryRow(`SELECT password_hash, salt, iterations FROM owner`).Scan(&hash, &salt, &iterations)
	if err != nil {
		t.Fatalf("reading the owner: %v", err)
	}
	if iterations != 600000 {
		t.Errorf("iterations = %d, want 600000", iterations)
	}
	if len(salt) != 16 {
		t.Errorf("salt is %d bytes, want 16", len(salt))
	}
	want, err := pbkdf2.Key(sha256.New, ownerPassword, salt, 600000, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, want) {
		t.Errorf("password_hash = %x, want PBKDF2-HMAC-SHA256 %x", hash, want)
	}
}

func TestChangePasswordEndsOtherSessions(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	here := withOwner(t, s)
	elsewhere, err := s.IssueSession(ctx, "localhost:7809")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}

	if err := s.ChangePassword(ctx, here, "not the password", newPassword); !errors.Is(err, auth.ErrBadCredentials) {
		t.Fatalf("ChangePassword with a wrong old password = %v, want ErrBadCredentials", err)
	}
	if !signedIn(t, s, elsewhere) {
		t.Fatal("a refused change ended another session")
	}
	if err := s.ChangePassword(ctx, "not-a-session", ownerPassword, newPassword); err == nil {
		t.Fatal("ChangePassword without a session succeeded")
	}

	if err := s.ChangePassword(ctx, here, ownerPassword, newPassword); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if !signedIn(t, s, here) {
		t.Error("the session that changed the password was ended")
	}
	if signedIn(t, s, elsewhere) {
		t.Error("another session survived the password change")
	}
	if _, err := s.SignIn(ctx, ownerEmail, newPassword, clientAddr); err != nil {
		t.Errorf("SignIn with the new password: %v", err)
	}
}

func TestResetPasswordEndsEverySession(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	first := withOwner(t, s)
	second, err := s.IssueSession(ctx, "localhost:7809")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}

	if err := s.ResetPassword(ctx, newPassword); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	for _, token := range []string{first, second} {
		if signedIn(t, s, token) {
			t.Error("a session survived the reset")
		}
	}
	if _, err := s.SignIn(ctx, ownerEmail, newPassword, clientAddr); err != nil {
		t.Errorf("SignIn with the new password: %v", err)
	}
}

func TestWrongCurrentPasswordThrottled(t *testing.T) {
	t.Parallel()
	s, clk := newService(t, auth.Config{})
	ctx := context.Background()
	token := withOwner(t, s)

	// A too-short new password is refused before it counts as a guess.
	for range 5 {
		if err := s.ChangePassword(ctx, token, ownerPassword, "short"); !errors.Is(err, auth.ErrWeakPassword) {
			t.Fatalf("ChangePassword to a short password = %v, want ErrWeakPassword", err)
		}
	}
	for i := range 5 {
		if err := s.ChangePassword(ctx, token, "not the password", newPassword); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("guess %d = %v, want ErrBadCredentials", i+1, err)
		}
	}
	if err := s.ChangePassword(ctx, token, ownerPassword, newPassword); !errors.Is(err, auth.ErrThrottled) {
		t.Fatalf("ChangePassword after five wrong current passwords = %v, want ErrThrottled", err)
	}
	clk.Advance(15 * time.Minute)
	if err := s.ChangePassword(ctx, token, ownerPassword, newPassword); err != nil {
		t.Fatalf("ChangePassword 15 minutes later: %v", err)
	}
	// The success cleared this session's guesses.
	for range 4 {
		if err := s.ChangePassword(ctx, token, "not the password", ownerPassword); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("ChangePassword = %v, want ErrBadCredentials", err)
		}
	}
	if err := s.ChangePassword(ctx, token, newPassword, ownerPassword); err != nil {
		t.Errorf("ChangePassword after a success and four wrong guesses: %v", err)
	}
}

func TestResetPasswordLiftsTheThrottle(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	withOwner(t, s)

	// The owner who forgot the password has usually just locked themselves out.
	for range 5 {
		if _, err := s.SignIn(ctx, ownerEmail, "a forgotten guess", clientAddr); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("SignIn = %v, want ErrBadCredentials", err)
		}
	}
	if err := s.ResetPassword(ctx, newPassword); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if _, err := s.SignIn(ctx, ownerEmail, newPassword, clientAddr); err != nil {
		t.Errorf("SignIn right after the reset: %v", err)
	}
}

func TestResetPasswordRefusedWithoutOwner(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	if err := s.ResetPassword(context.Background(), newPassword); err == nil {
		t.Error("ResetPassword succeeded with no owner account")
	}
}
