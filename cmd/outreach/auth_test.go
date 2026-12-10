package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

func TestSetupLinkCommandPrintsLinkOrSignInAddress(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTREACH_DATA_DIR", dir)
	t.Setenv("OUTREACH_PUBLIC_URL", "https://outreach.example.com")
	t.Setenv("OUTREACH_CONTAINER", "")
	t.Setenv("OUTREACH_ADDR", "")
	ctx := context.Background()

	var out bytes.Buffer
	if err := setupLink(ctx, &out); err != nil {
		t.Fatalf("setupLink: %v", err)
	}
	code, ok := strings.CutPrefix(strings.TrimSpace(out.String()), "https://outreach.example.com/setup?code=")
	if !ok || code == "" {
		t.Fatalf("setup-link printed %q, want https://outreach.example.com/setup?code=<code>", out.String())
	}

	// The printed code is the one the service accepts.
	s, err := auth.Open(ctx, filepath.Join(dir, "auth.db"), clock.Real{}, auth.Config{PublicURL: "https://outreach.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOwner(ctx, code, "owner@example.com", "correct horse battery"); err != nil {
		t.Fatalf("CreateOwner with the printed code: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := setupLink(ctx, &out); err != nil {
		t.Fatalf("setupLink: %v", err)
	}
	if want := "An owner account exists. Sign in at https://outreach.example.com.\n"; out.String() != want {
		t.Errorf("setup-link printed %q, want %q", out.String(), want)
	}
}
