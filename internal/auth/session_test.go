package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSessionExpiresAfter30Days(t *testing.T) {
	t.Parallel()
	s, clk := newService(t, auth.Config{})
	token, err := s.IssueSession(context.Background(), "127.0.0.1:7878")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}

	// Daily use does not stretch the 30 days.
	for range 29 {
		clk.Advance(24 * time.Hour)
		if !signedIn(t, s, token) {
			t.Fatalf("the session ended %v after it began", clk.Now().Sub(start))
		}
	}
	clk.Advance(24*time.Hour - time.Millisecond)
	if !signedIn(t, s, token) {
		t.Fatal("the session ended before 30 days")
	}
	clk.Advance(time.Millisecond)
	if signedIn(t, s, token) {
		t.Error("the session is still valid 30 days after it began")
	}
}

func TestSessionLastSeenUpdatedAtMostHourly(t *testing.T) {
	t.Parallel()
	s, clk := newService(t, auth.Config{})
	token, err := s.IssueSession(context.Background(), "localhost:7809")
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	lastSeen := func() time.Time {
		t.Helper()
		var ms int64
		if err := auth.DB(s).QueryRow(`SELECT last_seen_at FROM sessions`).Scan(&ms); err != nil {
			t.Fatalf("reading last_seen_at: %v", err)
		}
		return store.FromMs(ms)
	}

	clk.Advance(59 * time.Minute)
	signedIn(t, s, token)
	if got := lastSeen(); !got.Equal(start) {
		t.Errorf("last_seen_at = %v after 59 minutes, want it unchanged at %v", got, start)
	}
	clk.Advance(time.Minute)
	signedIn(t, s, token)
	if got, want := lastSeen(), start.Add(time.Hour); !got.Equal(want) {
		t.Errorf("last_seen_at = %v after an hour, want %v", got, want)
	}
}

func TestSessionRecordsItsHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  auth.Config
		want string
	}{
		{"computer", auth.Config{}, "127.0.0.1:7878"},
		{"server", auth.Config{PublicURL: "https://outreach.example.com"}, "outreach.example.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, _ := newService(t, c.cfg)
			withOwner(t, s)
			var host string
			if err := auth.DB(s).QueryRow(`SELECT host FROM sessions`).Scan(&host); err != nil {
				t.Fatal(err)
			}
			if host != c.want {
				t.Errorf("the owner's first session has host %q, want %q", host, c.want)
			}

			if _, err := s.IssueSession(context.Background(), "localhost:7809"); err != nil {
				t.Fatalf("IssueSession: %v", err)
			}
			var n int
			if err := auth.DB(s).QueryRow(`SELECT COUNT(*) FROM sessions WHERE host = 'localhost:7809'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Errorf("%d sessions with the issued host, want 1", n)
			}
		})
	}
}

func TestSignOutEndsThatSessionOnly(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	here, err := s.IssueSession(ctx, "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}
	there, err := s.IssueSession(ctx, "localhost:7809")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SignOut(ctx, here); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if signedIn(t, s, here) {
		t.Error("the signed-out session is still valid")
	}
	if !signedIn(t, s, there) {
		t.Error("signing out ended another session")
	}
}

func TestOnlyTheTokensHashIsStored(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	token, err := s.IssueSession(context.Background(), "127.0.0.1:7878")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	err = auth.DB(s).QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ? OR host = ?`, token, token).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("the session's token is stored as it is")
	}
	if len(token) != 43 {
		t.Errorf("the token is %d characters, want 43 (32 bytes in base64url)", len(token))
	}
}
