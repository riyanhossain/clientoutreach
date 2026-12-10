package fleet_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// addAccount adds a LinkedIn account to env, with the terms accepted now.
func addAccount(t *testing.T, s *fleet.Store, env int) {
	t.Helper()
	if err := s.AddAccount(t.Context(), env, "linkedin", start); err != nil {
		t.Fatalf("AddAccount(%d): %v", env, err)
	}
}

func setState(t *testing.T, s *fleet.Store, env int, state, reason string) {
	t.Helper()
	if err := s.SetAccountState(t.Context(), env, "linkedin", state, reason); err != nil {
		t.Fatalf("SetAccountState(%d, %s): %v", env, state, err)
	}
}

// liveAccount creates environment env with a live LinkedIn account.
func liveAccount(t *testing.T, s *fleet.Store, env int) {
	t.Helper()
	saveEnv(t, s, env)
	addAccount(t, s, env)
	setState(t, s, env, "read_only", "")
	setState(t, s, env, "live", "")
}

func mustAccount(t *testing.T, s *fleet.Store, env int) fleet.Account {
	t.Helper()
	accounts, err := s.Accounts(t.Context(), env)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("Accounts(%d) = %+v, %v, want one", env, accounts, err)
	}
	return accounts[0]
}

func TestAddAccountNeedsTheTermsTime(t *testing.T) {
	s, _ := newStore(t)
	saveEnv(t, s, 1)

	for _, c := range []struct {
		env     int
		network string
		terms   time.Time
	}{{1, "linkedin", time.Time{}}, {1, "", start}, {2, "linkedin", start}} {
		if err := s.AddAccount(t.Context(), c.env, c.network, c.terms); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("AddAccount(%d, %q, %v) = %v, want ErrInvalid", c.env, c.network, c.terms, err)
		}
	}
	addAccount(t, s, 1)
	addAccount(t, s, 1) // a second press changes nothing

	want := fleet.Account{Env: 1, Network: "linkedin", State: "signed_out", TermsAcceptedAt: start}
	if got := mustAccount(t, s, 1); got != want {
		t.Errorf("account = %+v, want %+v", got, want)
	}
	if got := describeEvents(t, s); !slices.Equal(got[1:], []string{`account.added fleet {"env":1,"network":"linkedin"}`}) {
		t.Errorf("events = %v, want one account.added", got)
	}
}

func TestAccountMovesOnlyAlongStates(t *testing.T) {
	states := []string{"signed_out", "read_only", "live", "stopped"}
	pathTo := map[string][]string{
		"read_only": {"read_only"},
		"live":      {"read_only", "live"},
		"stopped":   {"read_only", "live", "stopped"},
	}
	// The moves of architecture-fleet §16.3, each with the time it stamps. A
	// read_only account stops too: it still loads the network's pages (R6-4).
	moves := map[[2]string]func(fleet.Account) time.Time{
		{"signed_out", "read_only"}: func(a fleet.Account) time.Time { return a.SignedInAt },
		{"read_only", "live"}:       func(a fleet.Account) time.Time { return a.LiveAt },
		{"read_only", "stopped"}:    func(a fleet.Account) time.Time { return a.StoppedAt },
		{"live", "stopped"}:         func(a fleet.Account) time.Time { return a.StoppedAt },
		{"stopped", "read_only"}:    func(a fleet.Account) time.Time { return a.SignedInAt },
	}
	for _, from := range states {
		for _, to := range states {
			t.Run(from+" to "+to, func(t *testing.T) {
				s, clk := newStore(t)
				saveEnv(t, s, 1)
				addAccount(t, s, 1)
				for _, st := range pathTo[from] {
					setState(t, s, 1, st, "login")
				}
				clk.Advance(time.Hour)
				before := count(t, s, "events")

				err := s.SetAccountState(t.Context(), 1, "linkedin", to, "login")

				got := mustAccount(t, s, 1)
				stamp, allowed := moves[[2]string{from, to}]
				switch {
				case allowed && (err != nil || got.State != to || !stamp(got).Equal(clk.Now())):
					t.Errorf("SetAccountState = %v; account %+v, want %s stamped at %v", err, got, to, clk.Now())
				case allowed && count(t, s, "events") != before+1:
					t.Errorf("an allowed move recorded %d events, want 1", count(t, s, "events")-before)
				case !allowed && (!errors.Is(err, fleet.ErrInvalid) || got.State != from):
					t.Errorf("SetAccountState = %v; state %s, want ErrInvalid and %s kept", err, got.State, from)
				case !allowed && count(t, s, "events") != before:
					t.Errorf("a refused move recorded %d events, want 0", count(t, s, "events")-before)
				}
			})
		}
	}
}

func TestAccountStopKeepsItsReason(t *testing.T) {
	s, clk := newStore(t)
	liveAccount(t, s, 1)
	if err := s.SetAccountState(t.Context(), 1, "linkedin", "stopped", "tired"); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("a stop for an unknown reason = %v, want ErrInvalid", err)
	}

	setState(t, s, 1, "stopped", "verification")
	stoppedAt := clk.Now()
	clk.Advance(time.Hour)
	setState(t, s, 1, "read_only", "")

	got := mustAccount(t, s, 1)
	if got.State != "read_only" || got.StopReason != "verification" || !got.StoppedAt.Equal(stoppedAt) {
		t.Errorf("account = %+v, want read_only keeping the stop's reason and time", got)
	}
	want := []string{
		`account.signed_in fleet {"env":1,"network":"linkedin"}`,
		`account.live fleet {"env":1,"network":"linkedin"}`,
		`account.stopped fleet {"env":1,"network":"linkedin","reason":"verification"}`,
		`account.signed_in fleet {"env":1,"network":"linkedin"}`,
	}
	if got := describeEvents(t, s); !slices.Equal(got[2:], want) {
		t.Errorf("events:\n got %v\nwant %v", got[2:], want)
	}
}
