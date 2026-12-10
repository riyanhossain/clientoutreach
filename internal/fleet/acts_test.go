package fleet_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// linkedinAct is agent(slot)'s act on message msg in environment 1.
func linkedinAct(slot int, msg int64, action string) fleet.Act {
	return fleet.Act{AgentID: agent(slot), MessageID: msg, Env: 1, Network: "linkedin", Action: action}
}

func begin(t *testing.T, s *fleet.Store, a fleet.Act) (fleet.Act, bool) {
	t.Helper()
	earlier, done, err := s.BeginAct(t.Context(), a)
	if err != nil {
		t.Fatalf("BeginAct(%+v): %v", a, err)
	}
	return earlier, done
}

func endAct(t *testing.T, s *fleet.Store, slot int, msg int64, externalID string, sent bool) {
	t.Helper()
	if err := s.EndAct(t.Context(), agent(slot), msg, externalID, sent); err != nil {
		t.Fatalf("EndAct(agent %d, %d): %v", slot, msg, err)
	}
}

func TestBeginActIsOncePerMessage(t *testing.T) {
	s, _ := newStore(t)
	liveAccount(t, s, 1)

	if _, done := begin(t, s, linkedinAct(1, 1, "connect")); done {
		t.Fatal("a first act was done already")
	}
	endAct(t, s, 1, 1, "urn:li:example-1", true)
	setState(t, s, 1, "stopped", "warning")

	earlier, done := begin(t, s, linkedinAct(1, 1, "connect"))
	want := linkedinAct(1, 1, "connect")
	want.ExternalID = "urn:li:example-1"
	if !done || earlier != want {
		t.Errorf("BeginAct again = %+v, %v, want the first result %+v and done", earlier, done, want)
	}

	setState(t, s, 1, "read_only", "")
	setState(t, s, 1, "live", "")
	// Message ids are each bot's own.
	if _, done := begin(t, s, linkedinAct(2, 1, "connect")); done {
		t.Error("another bot's message 1 was done already")
	}
	// A failed act may act again.
	begin(t, s, linkedinAct(1, 2, "message"))
	endAct(t, s, 1, 2, "", false)
	if _, done := begin(t, s, linkedinAct(1, 2, "message")); done {
		t.Error("a failed act was done, want it to act again")
	}
	// An act whose outcome never came back is never tried again.
	begin(t, s, linkedinAct(1, 3, "comment"))
	if _, done := begin(t, s, linkedinAct(1, 3, "comment")); !done {
		t.Error("an act with no outcome may act again, want it done")
	}
	if n := count(t, s, "browser_acts"); n != 4 {
		t.Errorf("%d acts, want one row per bot and message: 4", n)
	}
}

func TestBeginActNeedsALiveAccount(t *testing.T) {
	s, _ := newStore(t)
	saveEnv(t, s, 1)
	saveEnv(t, s, 2)
	addAccount(t, s, 1)
	setState(t, s, 1, "read_only", "")

	for _, a := range []fleet.Act{linkedinAct(1, 1, "connect"), {AgentID: agent(1), MessageID: 2, Env: 2, Network: "linkedin", Action: "connect"}} {
		if _, _, err := s.BeginAct(t.Context(), a); !errors.Is(err, fleet.ErrNotLive) {
			t.Errorf("BeginAct(%+v) = %v, want ErrNotLive", a, err)
		}
	}
	if n := count(t, s, "browser_acts"); n != 0 {
		t.Errorf("%d acts after refusals, want 0", n)
	}
}

func TestAccountCapCountsEveryBotAndRamps(t *testing.T) {
	for _, c := range []struct {
		action string
		days   int
		want   int
	}{
		{"connect", 0, 2}, {"connect", 7, 6}, {"connect", 14, 10}, {"connect", 60, 10},
		{"message", 0, 2}, {"message", 7, 8}, {"message", 14, 15},
		{"comment", 1, 2}, {"comment", 13, 9}, {"comment", 14, 10},
		{"like", 14, 0},
	} {
		if got := fleet.AccountCap("linkedin", c.action, start, start.Add(time.Duration(c.days)*day)); got != c.want {
			t.Errorf("AccountCap(linkedin, %s) on day %d = %d, want %d", c.action, c.days, got, c.want)
		}
	}
	if got := fleet.AccountCap("example", "connect", start, start.Add(30*day)); got != 0 {
		t.Errorf("AccountCap(an unknown network) = %d, want 0", got)
	}

	s, clk := newStore(t)
	liveAccount(t, s, 1)
	// Two bots share environment 1's account and its 2 connects a day.
	begin(t, s, linkedinAct(1, 1, "connect"))
	begin(t, s, linkedinAct(2, 1, "connect"))
	if _, _, err := s.BeginAct(t.Context(), linkedinAct(1, 2, "connect")); !errors.Is(err, fleet.ErrAccountCap) {
		t.Errorf("a third connect on the first day = %v, want ErrAccountCap", err)
	}
	endAct(t, s, 2, 1, "", false) // a failed act is not counted
	begin(t, s, linkedinAct(1, 2, "connect"))
	begin(t, s, linkedinAct(2, 2, "message")) // each action has its own count

	clk.Advance(7 * day)
	for msg := range int64(6) {
		begin(t, s, linkedinAct(1+int(msg)%2, 10+msg, "connect"))
	}
	if _, _, err := s.BeginAct(t.Context(), linkedinAct(1, 20, "connect")); !errors.Is(err, fleet.ErrAccountCap) {
		t.Errorf("a seventh connect on day 7 = %v, want ErrAccountCap", err)
	}
}

func TestAccountCapDayIsTheFleetsLocalDay(t *testing.T) {
	lateEvening := time.Date(2026, 11, 16, 23, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	clk := clock.NewFake(lateEvening)
	s := openStore(t, filepath.Join(t.TempDir(), "fleet.db"), clk)
	liveAccount(t, s, 1)
	begin(t, s, linkedinAct(1, 1, "connect"))
	begin(t, s, linkedinAct(1, 2, "connect"))

	clk.Advance(2 * time.Hour) // the same day in UTC, the next one here

	begin(t, s, linkedinAct(1, 3, "connect"))
}

func TestReadLimit(t *testing.T) {
	for _, c := range []struct {
		network, kind string
		want          int
	}{{"linkedin", "search", 10}, {"linkedin", "inbox", 48}, {"linkedin", "post", 0}, {"example", "search", 0}} {
		if got := fleet.ReadLimit(c.network, c.kind); got != c.want {
			t.Errorf("ReadLimit(%s, %s) = %d, want %d", c.network, c.kind, got, c.want)
		}
	}

	s, clk := newStore(t)
	for range 10 {
		if err := s.CountRead(t.Context(), 1, "linkedin", "search"); err != nil {
			t.Fatalf("CountRead: %v", err)
		}
	}
	if err := s.CountRead(t.Context(), 1, "linkedin", "search"); !errors.Is(err, fleet.ErrReadLimit) {
		t.Errorf("an eleventh search = %v, want ErrReadLimit", err)
	}
	if err := s.CountRead(t.Context(), 1, "linkedin", "post"); !errors.Is(err, fleet.ErrReadLimit) {
		t.Errorf("a read of an unknown kind = %v, want ErrReadLimit", err)
	}
	for _, r := range []struct {
		env  int
		kind string
	}{{2, "search"}, {1, "inbox"}} {
		if err := s.CountRead(t.Context(), r.env, "linkedin", r.kind); err != nil {
			t.Errorf("CountRead(%d, %s) = %v, want its own count", r.env, r.kind, err)
		}
	}
	clk.Advance(day)
	if err := s.CountRead(t.Context(), 1, "linkedin", "search"); err != nil {
		t.Errorf("a search the next day = %v, want a new count", err)
	}
}
