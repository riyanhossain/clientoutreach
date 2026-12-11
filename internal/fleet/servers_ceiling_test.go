package fleet_test

import (
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// reserving is the check an agent's Begin makes for its message id, an own_server
// send of action from slot on day: allowed, it takes the message's place in
// the server's day.
func reserving(slot int, action string, id int64, day string) fleetclient.CheckRequest {
	r := ownServer(slot, leadAddr(slot, id), action, serverIP, day)
	r.MessageID, r.Reserve = id, true
	return r
}

// reserveSends takes, for slot, n places on the server on day with reserving
// checks of action, for message ids from firstID on.
func reserveSends(t *testing.T, s *fleet.Store, slot int, action, day string, firstID int64, n int) {
	t.Helper()
	for id := firstID; id < firstID+int64(n); id++ {
		if got := reasonFor(t, s, reserving(slot, action, id, day)); got != "" {
			t.Fatalf("bot %d reserving message %d = %q, want allowed", slot, id, got)
		}
	}
}

// serverCount returns the messages the fleet counted on the server on day.
func serverCount(t *testing.T, s *fleet.Store, day string) int {
	t.Helper()
	var n int
	err := fleet.DB(s).QueryRowContext(t.Context(), `SELECT COALESCE((SELECT count FROM server_sends
		WHERE server_ipv4 = ? AND day = ?), 0)`, serverIP, day).Scan(&n)
	if err != nil {
		t.Fatalf("reading %s's count: %v", day, err)
	}
	return n
}

func TestEveryMessageToALeadCountsOnTheServer(t *testing.T) {
	s, _ := newStore(t)
	// Three bots share the server: it allows 20 messages to leads a day in
	// all, whichever bots send them and whatever they are.
	reserveSends(t, s, 1, "first_contact", today, 1, 7)
	reserveSends(t, s, 2, "follow_up", today, 1, 7)
	reserveSends(t, s, 3, "reply", today, 1, 5)

	// A check without Reserve, as Authorize makes, takes no place.
	for range 3 {
		if got := reasonFor(t, s, ownServer(4, "new@example.com", "first_contact", serverIP, today)); got != "" {
			t.Fatalf("19 places taken: bot 4's first contact = %q, want allowed", got)
		}
	}
	reserveSends(t, s, 3, "reply", today, 6, 1)

	for slot := 1; slot <= 5; slot++ {
		for _, action := range []string{"first_contact", "follow_up", "reply"} {
			if got := reasonFor(t, s, ownServer(slot, "new@example.com", action, serverIP, today)); got != "server_cap" {
				t.Errorf("20 places taken: bot %d's %s = %q, want server_cap", slot, action, got)
			}
		}
	}
	for _, tc := range []struct {
		name string
		r    fleetclient.CheckRequest
	}{
		{"another server", ownServer(1, "new@example.com", "first_contact", otherIP, today)},
		{"no server", fleetclient.CheckRequest{AgentID: agent(1), To: "new@example.com"}},
		{"the next day", ownServer(1, "new@example.com", "reply", serverIP, "2026-11-17")},
	} {
		if got := reasonFor(t, s, tc.r); got != "" {
			t.Errorf("%s with the server's day full = %q, want allowed", tc.name, got)
		}
	}
	if n := serverCount(t, s, today); n != 20 {
		t.Errorf("the server's day counts %d, want 20", n)
	}
}

func TestTheLimitIsStillTwentyOnDayFortyThree(t *testing.T) {
	s, _ := newStore(t)
	reserveSends(t, s, 1, "first_contact", today, 1, 1) // the server's first day
	const day43 = "2026-12-29"
	reserveSends(t, s, 2, "follow_up", day43, 1, 19)

	if got := reasonFor(t, s, reserving(3, "first_contact", 1, day43)); got != "" {
		t.Fatalf("the 20th message on day 43 = %q, want allowed", got)
	}
	if got := reasonFor(t, s, reserving(3, "first_contact", 2, day43)); got != "server_cap" {
		t.Errorf("the 21st message on day 43 = %q, want server_cap: the limit never climbs", got)
	}
}

func TestTwoAgentsRacingForTheTwentiethPlaceSendExactlyOne(t *testing.T) {
	s, _ := newStore(t)
	reserveSends(t, s, 1, "first_contact", today, 1, 19)

	// Bots 2 to 5 each ask for the last place at once, as their Begin does.
	var wg sync.WaitGroup
	results := make([]fleetclient.CheckResult, 6)
	errs := make([]error, 6)
	for slot := 2; slot <= 5; slot++ {
		wg.Go(func() {
			results[slot], errs[slot] = s.Check(t.Context(), reserving(slot, "follow_up", 1, today))
		})
	}
	wg.Wait()

	allowed := 0
	for slot := 2; slot <= 5; slot++ {
		if errs[slot] != nil {
			t.Fatalf("bot %d's check: %v", slot, errs[slot])
		}
		if results[slot].Allowed {
			allowed++
		} else if results[slot].Reason != "server_cap" {
			t.Errorf("bot %d's check = %+v, want allowed or server_cap", slot, results[slot])
		}
	}
	if allowed != 1 {
		t.Errorf("%d bots took the twentieth place, want exactly 1", allowed)
	}
	if n := serverCount(t, s, today); n != 20 {
		t.Errorf("the server's day counts %d, want 20", n)
	}
}

func TestAReservedPlaceIsCountedOnce(t *testing.T) {
	s, _ := newStore(t)
	reserveSends(t, s, 1, "first_contact", today, 1, 18)

	// Bot 2's Begin takes message 7's place; its Confirm and every sync claim
	// it again.
	reserveSends(t, s, 2, "first_contact", today, 7, 1)
	claim := fleetclient.Claim{AgentID: agent(2), Email: leadAddr(2, 7), At: start, ServerIPv4: serverIP, Day: today, MessageID: 7}
	for range 3 {
		if _, err := s.Claim(t.Context(), claim); err != nil {
			t.Fatalf("claiming message 7: %v", err)
		}
	}
	if n := serverCount(t, s, today); n != 19 {
		t.Fatalf("the server's day counts %d after one reserved and claimed message, want 19", n)
	}

	reserveSends(t, s, 2, "follow_up", today, 8, 1)
	if got := reasonFor(t, s, ownServer(3, "new@example.com", "reply", serverIP, today)); got != "server_cap" {
		t.Errorf("20 places taken: a reply = %q, want server_cap", got)
	}
}

func TestAFailedSendNeverLetsATwentyFirstOut(t *testing.T) {
	s, _ := newStore(t)
	// Bot 1 takes all 20 places. Its message 20 then fails to send: the
	// fleet is never told, so the place stays taken.
	reserveSends(t, s, 1, "first_contact", today, 1, 20)

	if got := reasonFor(t, s, reserving(2, "first_contact", 1, today)); got != "server_cap" {
		t.Errorf("another bot after a failed send = %q, want server_cap", got)
	}
	if got := reasonFor(t, s, reserving(1, "first_contact", 20, today)); got != "server_cap" {
		t.Errorf("the failed message's retry on a full day = %q, want server_cap", got)
	}
	if n := serverCount(t, s, today); n != 20 {
		t.Errorf("the server's day counts %d, want 20", n)
	}
}

func TestAMessageHeldFromOneDayAndSentOnTheNextCountsOnThatDay(t *testing.T) {
	s, clk := newStore(t)
	const tomorrow = "2026-11-17"
	// Bot 1 reserves message 1 on the 16th, and it is held to the 17th.
	reserveSends(t, s, 1, "first_contact", today, 1, 1)
	clk.Advance(day)
	reserveSends(t, s, 2, "follow_up", tomorrow, 1, 19)

	reserveSends(t, s, 1, "first_contact", tomorrow, 1, 1)
	claim := fleetclient.Claim{AgentID: agent(1), Email: leadAddr(1, 1), At: clk.Now(), ServerIPv4: serverIP, Day: tomorrow, MessageID: 1}
	if _, err := s.Claim(t.Context(), claim); err != nil {
		t.Fatalf("claiming message 1: %v", err)
	}
	if got := reasonFor(t, s, reserving(2, "reply", 20, tomorrow)); got != "server_cap" {
		t.Errorf("a 21st message on the 17th = %q, want server_cap", got)
	}
	if n := serverCount(t, s, tomorrow); n != 20 {
		t.Errorf("the 17th counts %d, want 20: the held message counts on the day it goes", n)
	}
}
