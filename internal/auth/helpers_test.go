package auth_test

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

const (
	ownerEmail    = "owner@example.com"
	ownerPassword = "correct horse battery"
	newPassword   = "a different long password"
	localOrigin   = "http://127.0.0.1:7878"
	// Client addresses come from the documentation ranges.
	clientAddr = "198.51.100.7"
	otherAddr  = "198.51.100.8"
)

var start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// newService opens a service on a fresh auth.db in a temporary directory, with
// a fake clock at start.
func newService(t *testing.T, cfg auth.Config) (*auth.Service, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(start)
	s, err := auth.Open(context.Background(), filepath.Join(t.TempDir(), "auth.db"), clk, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s, clk
}

// setupCode asks for a new setup link and returns its code.
func setupCode(t *testing.T, s *auth.Service) string {
	t.Helper()
	link, ok, err := s.SetupLink(context.Background())
	if err != nil || !ok {
		t.Fatalf("SetupLink = %q, %v, %v; want a link", link, ok, err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parsing the setup link: %v", err)
	}
	return u.Query().Get("code")
}

// withOwner creates the owner account and returns the session it was signed in
// with.
func withOwner(t *testing.T, s *auth.Service) string {
	t.Helper()
	token, err := s.CreateOwner(context.Background(), setupCode(t, s), ownerEmail, ownerPassword)
	if err != nil {
		t.Fatalf("CreateOwner: %v", err)
	}
	return token
}

// signedIn reports whether token is a valid session, failing the test on error.
func signedIn(t *testing.T, s *auth.Service, token string) bool {
	t.Helper()
	ok, err := s.Session(context.Background(), token)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	return ok
}

// count returns the number of rows in table.
func count(t *testing.T, s *auth.Service, table string) int {
	t.Helper()
	var n int
	if err := auth.DB(s).QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}
