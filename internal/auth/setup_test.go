package auth_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"regexp"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

func TestSetupCodeCreatesTheOwnerOnce(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()

	link, ok, err := s.SetupLink(ctx)
	if err != nil || !ok {
		t.Fatalf("SetupLink = %q, %v, %v; want a link", link, ok, err)
	}
	// 32 random bytes in base64url without padding are 43 characters.
	if !regexp.MustCompile(`^http://127\.0\.0\.1:7878/setup\?code=[A-Za-z0-9_-]{43}$`).MatchString(link) {
		t.Fatalf("SetupLink = %q, want http://127.0.0.1:7878/setup?code=<43 base64url characters>", link)
	}
	code := link[len(link)-43:]
	var stored []byte
	if err := auth.DB(s).QueryRow(`SELECT code_hash FROM setup`).Scan(&stored); err != nil {
		t.Fatalf("reading the stored code: %v", err)
	}
	if sum := sha256.Sum256([]byte(code)); !bytes.Equal(stored, sum[:]) {
		t.Errorf("setup.code_hash = %x, want the code's SHA-256 %x", stored, sum)
	}

	token, err := s.CreateOwner(ctx, code, ownerEmail, ownerPassword)
	if err != nil {
		t.Fatalf("CreateOwner: %v", err)
	}
	if !signedIn(t, s, token) {
		t.Error("the new owner is not signed in")
	}
	if n := count(t, s, "setup"); n != 0 {
		t.Errorf("%d setup codes kept after the owner was created, want 0", n)
	}

	if _, err := s.CreateOwner(ctx, code, "other@example.com", newPassword); !errors.Is(err, auth.ErrOwnerExists) {
		t.Errorf("CreateOwner with the same code again = %v, want ErrOwnerExists", err)
	}
	if n := count(t, s, "owner"); n != 1 {
		t.Errorf("%d owner rows, want 1", n)
	}
}

func TestEachSetupLinkReplacesThePreviousCode(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()

	if _, err := s.CreateOwner(ctx, "", ownerEmail, ownerPassword); !errors.Is(err, auth.ErrBadCode) {
		t.Fatalf("CreateOwner before any link = %v, want ErrBadCode", err)
	}
	first := setupCode(t, s)
	second := setupCode(t, s)
	if first == second {
		t.Fatalf("two setup links share the code %q", first)
	}
	if _, err := s.CreateOwner(ctx, first, ownerEmail, ownerPassword); !errors.Is(err, auth.ErrBadCode) {
		t.Errorf("CreateOwner with the replaced code = %v, want ErrBadCode", err)
	}
	if _, err := s.CreateOwner(ctx, second, ownerEmail, ownerPassword); err != nil {
		t.Errorf("CreateOwner with the latest code: %v", err)
	}
}

func TestSetupRefusedOnceOwnerExists(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{PublicURL: "https://outreach.example.com"})
	ctx := context.Background()
	withOwner(t, s)

	link, ok, err := s.SetupLink(ctx)
	if err != nil {
		t.Fatalf("SetupLink: %v", err)
	}
	if ok || link != "https://outreach.example.com" {
		t.Errorf("SetupLink = %q, %v; want the sign-in address and false", link, ok)
	}
	if n := count(t, s, "setup"); n != 0 {
		t.Errorf("%d setup codes made after the owner exists, want 0", n)
	}
	if _, err := s.CreateOwner(ctx, "any-code", "other@example.com", newPassword); !errors.Is(err, auth.ErrOwnerExists) {
		t.Errorf("CreateOwner = %v, want ErrOwnerExists", err)
	}
}
