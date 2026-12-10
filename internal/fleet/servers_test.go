package fleet_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// The owner's mail server and another, both documentation addresses (RFC
// 5737), and the bots' local day.
const (
	serverIP = "203.0.113.10"
	otherIP  = "198.51.100.7"
	today    = "2026-11-16"
)

// ownServer is a check for an email of action from slot to `to`, sent from an
// own_server mailbox on the server at ip on day.
func ownServer(slot int, to, action, ip, day string) fleetclient.CheckRequest {
	return fleetclient.CheckRequest{AgentID: agent(slot), To: to, ServerIPv4: ip, Action: action, Day: day}
}

// reasonFor returns the fleet's reason for refusing r, or "" when it allows r.
func reasonFor(t *testing.T, s *fleet.Store, r fleetclient.CheckRequest) string {
	t.Helper()
	res, err := s.Check(t.Context(), r)
	if err != nil {
		t.Fatalf("Check(%+v): %v", r, err)
	}
	if res.Allowed != (res.Reason == "") {
		t.Fatalf("Check(%+v) = %+v: Allowed and Reason disagree", r, res)
	}
	return res.Reason
}

// leadAddr returns a distinct example address for slot's message id.
func leadAddr(slot int, id int64) string { return fmt.Sprintf("lead-%d-%d@example.com", slot, id) }

// claimSends claims, for slot, n confirmed own_server first contacts on the
// server at ip on day, with message ids from firstID on, each to its own
// address.
func claimSends(t *testing.T, s *fleet.Store, slot int, ip, day string, firstID int64, n int) {
	t.Helper()
	for id := firstID; id < firstID+int64(n); id++ {
		c := fleetclient.Claim{AgentID: agent(slot), Email: leadAddr(slot, id), At: start, ServerIPv4: ip, Day: day, MessageID: id}
		if res, err := s.Claim(t.Context(), c); err != nil || !res.Allowed {
			t.Fatalf("Claim(%+v) = %+v, %v; want allowed", c, res, err)
		}
	}
}

// serverEvents returns every server.* event as "kind by agent", in order.
func serverEvents(t *testing.T, s *fleet.Store) []string {
	t.Helper()
	var got []string
	for _, e := range events(t, s) {
		if e.kind == "server.paused" || e.kind == "server.resumed" {
			got = append(got, fmt.Sprintf("%s by %s", e.kind, *e.agentID))
		}
	}
	return got
}

func TestServerRampCountsEveryBot(t *testing.T) {
	s, _ := newStore(t)
	// Three bots share the server: on the ramp's first day it allows 20
	// first contacts in all, whichever bots send them.
	claimSends(t, s, 1, serverIP, today, 1, 7)
	claimSends(t, s, 2, serverIP, today, 1, 7)
	claimSends(t, s, 3, serverIP, today, 1, 5)

	if got := reasonFor(t, s, ownServer(4, "new@example.com", "first_contact", serverIP, today)); got != "" {
		t.Fatalf("19 sends counted: bot 4's first contact = %q, want allowed", got)
	}
	claimSends(t, s, 3, serverIP, today, 6, 1)

	for slot := 1; slot <= 5; slot++ {
		if got := reasonFor(t, s, ownServer(slot, "new@example.com", "first_contact", serverIP, today)); got != "server_cap" {
			t.Errorf("20 sends counted: bot %d's first contact = %q, want server_cap", slot, got)
		}
	}
	for _, tc := range []struct {
		name string
		r    fleetclient.CheckRequest
	}{
		{"a follow-up", ownServer(1, "new@example.com", "follow_up", serverIP, today)},
		{"a reply", ownServer(1, "new@example.com", "reply", serverIP, today)},
		{"another server", ownServer(1, "new@example.com", "first_contact", otherIP, today)},
		{"no server", fleetclient.CheckRequest{AgentID: agent(1), To: "new@example.com"}},
		// The ramp climbs: day 1 allows 20 + 280/42, so 26.
		{"the next day", ownServer(1, "new@example.com", "first_contact", serverIP, "2026-11-17")},
	} {
		if got := reasonFor(t, s, tc.r); got != "" {
			t.Errorf("%s with the server's day full = %q, want allowed", tc.name, got)
		}
	}
}

func TestServerRampClimbsFromItsFirstDay(t *testing.T) {
	s, _ := newStore(t)
	claimSends(t, s, 1, serverIP, today, 1, 1)
	db := fleet.DB(s)
	for _, tc := range []struct {
		day   string
		limit int
	}{
		{"2026-12-07", 160}, // day 21 of 42: halfway from 20 to 300
		{"2027-01-27", 300}, // past day 42 the ramp stays at its end
	} {
		// Counts this high are set directly rather than claimed one by one.
		if _, err := db.ExecContext(t.Context(), `INSERT INTO server_sends (server_ipv4, day, count) VALUES (?, ?, ?)`,
			serverIP, tc.day, tc.limit-1); err != nil {
			t.Fatalf("setting %s's count: %v", tc.day, err)
		}
		if got := reasonFor(t, s, ownServer(2, "new@example.com", "first_contact", serverIP, tc.day)); got != "" {
			t.Errorf("%s with %d sends = %q, want allowed", tc.day, tc.limit-1, got)
		}
		if _, err := db.ExecContext(t.Context(), `UPDATE server_sends SET count = count + 1 WHERE server_ipv4 = ? AND day = ?`,
			serverIP, tc.day); err != nil {
			t.Fatalf("adding a send on %s: %v", tc.day, err)
		}
		if got := reasonFor(t, s, ownServer(2, "new@example.com", "first_contact", serverIP, tc.day)); got != "server_cap" {
			t.Errorf("%s with %d sends = %q, want server_cap", tc.day, tc.limit, got)
		}
	}
}

func TestRepeatedClaimCountsOnce(t *testing.T) {
	s, clk := newStore(t)
	claimSends(t, s, 1, serverIP, today, 1, 19)

	// The claim made at Confirm comes again from the five-minute sync, with
	// the action's own time, and again after an answer was lost.
	repeat := fleetclient.Claim{AgentID: agent(1), Email: leadAddr(1, 19), At: start, ServerIPv4: serverIP, Day: today, MessageID: 19}
	for range 3 {
		repeat.At = repeat.At.Add(1)
		if _, err := s.Claim(t.Context(), repeat); err != nil {
			t.Fatalf("repeating the claim: %v", err)
		}
	}
	// Neither a reply's claim nor a claim without the server is a server send.
	clk.Advance(day)
	for _, c := range []fleetclient.Claim{
		{AgentID: agent(1), Email: leadAddr(1, 1), At: clk.Now(), Replied: true},
		{AgentID: agent(2), Email: "gmail-lead@example.com", At: clk.Now()},
	} {
		if _, err := s.Claim(t.Context(), c); err != nil {
			t.Fatalf("Claim(%+v): %v", c, err)
		}
	}
	if got := reasonFor(t, s, ownServer(2, "new@example.com", "first_contact", serverIP, today)); got != "" {
		t.Fatalf("19 sends claimed, one of them four times: first contact = %q, want allowed", got)
	}

	// Message ids are each bot's own, so bot 2's message 19 is another send.
	claimSends(t, s, 2, serverIP, today, 19, 1)
	if got := reasonFor(t, s, ownServer(2, "new@example.com", "first_contact", serverIP, today)); got != "server_cap" {
		t.Errorf("20 sends claimed: first contact = %q, want server_cap", got)
	}
}

func TestHeldClaimStillCountsTheSend(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Claim(t.Context(), fleetclient.Claim{AgentID: agent(2), Email: leadAddr(1, 20), At: start}); err != nil {
		t.Fatalf("bot 2's claim: %v", err)
	}
	claimSends(t, s, 1, serverIP, today, 1, 19)

	// Bot 1's send went out before bot 2's claim reached the fleet: the
	// address is held, but the message still left through the server.
	held := fleetclient.Claim{AgentID: agent(1), Email: leadAddr(1, 20), At: start, ServerIPv4: serverIP, Day: today, MessageID: 20}
	if res, err := s.Claim(t.Context(), held); err != nil || res.Reason != "held" {
		t.Fatalf("Claim of a held address = %+v, %v; want held", res, err)
	}
	if got := reasonFor(t, s, ownServer(3, "new@example.com", "first_contact", serverIP, today)); got != "server_cap" {
		t.Errorf("20 sends, one of them held: first contact = %q, want server_cap", got)
	}
}

func TestRefusalHoldsEveryBot(t *testing.T) {
	s, _ := newStore(t)
	if err := s.PauseServer(t.Context(), fleetclient.ServerPause{AgentID: agent(2), ServerIPv4: serverIP, Reason: "server_refused"}); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}

	for slot := 1; slot <= 5; slot++ {
		for _, action := range []string{"first_contact", "follow_up", "reply"} {
			if got := reasonFor(t, s, ownServer(slot, "new@example.com", action, serverIP, today)); got != "server_paused" {
				t.Errorf("bot %d's %s after bot 2's refusal = %q, want server_paused", slot, action, got)
			}
		}
	}
	if got := reasonFor(t, s, ownServer(1, "new@example.com", "first_contact", otherIP, today)); got != "" {
		t.Errorf("a send from another server = %q, want allowed", got)
	}

	// A second report while the pause holds changes nothing.
	if err := s.PauseServer(t.Context(), fleetclient.ServerPause{AgentID: agent(3), ServerIPv4: serverIP, Reason: "blocklisted"}); err != nil {
		t.Fatalf("PauseServer again: %v", err)
	}
	if n := count(t, s, "server_pauses"); n != 1 {
		t.Errorf("server_pauses has %d rows after two reports, want 1", n)
	}
	if got, want := serverEvents(t, s), []string{"server.paused by " + agent(2)}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestOwnerResumesServer(t *testing.T) {
	s, _ := newStore(t)
	pause := fleetclient.ServerPause{AgentID: agent(2), ServerIPv4: serverIP, Reason: "server_refused"}
	if err := s.PauseServer(t.Context(), pause); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}

	// The owner resumes on bot 5, which did not report the refusal.
	if err := s.ResumeServer(t.Context(), fleetclient.ServerPause{AgentID: agent(5), ServerIPv4: serverIP}); err != nil {
		t.Fatalf("ResumeServer: %v", err)
	}
	for slot := 1; slot <= 5; slot++ {
		if got := reasonFor(t, s, ownServer(slot, "new@example.com", "first_contact", serverIP, today)); got != "" {
			t.Errorf("bot %d's first contact after the resume = %q, want allowed", slot, got)
		}
	}
	// A resume with nothing paused changes nothing.
	if err := s.ResumeServer(t.Context(), fleetclient.ServerPause{AgentID: agent(1), ServerIPv4: serverIP}); err != nil {
		t.Fatalf("ResumeServer again: %v", err)
	}

	// A later refusal pauses the server again.
	if err := s.PauseServer(t.Context(), pause); err != nil {
		t.Fatalf("PauseServer after the resume: %v", err)
	}
	if got := reasonFor(t, s, ownServer(1, "new@example.com", "first_contact", serverIP, today)); got != "server_paused" {
		t.Errorf("after a second refusal = %q, want server_paused", got)
	}
	want := []string{"server.paused by " + agent(2), "server.resumed by " + agent(5), "server.paused by " + agent(2)}
	if got := serverEvents(t, s); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestServerRulesComeAfterSuppressedAndHeld(t *testing.T) {
	s, _ := newStore(t)
	if err := s.PauseServer(t.Context(), fleetclient.ServerPause{AgentID: agent(1), ServerIPv4: serverIP, Reason: "blocklisted"}); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	if _, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(1), Kind: "email", Value: "stop@example.com", Reason: "stop"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	if _, err := s.Claim(t.Context(), fleetclient.Claim{AgentID: agent(3), Email: "held@example.com", At: start}); err != nil {
		t.Fatalf("Claim: %v", err)
	}

	if got := reasonFor(t, s, ownServer(2, "stop@example.com", "first_contact", serverIP, today)); got != "suppressed" {
		t.Errorf("a suppressed address on a paused server = %q, want suppressed", got)
	}
	if got := reasonFor(t, s, ownServer(2, "held@example.com", "first_contact", serverIP, today)); got != "held" {
		t.Errorf("a held address on a paused server = %q, want held", got)
	}
}

func TestServerRequestsAreValidated(t *testing.T) {
	s, _ := newStore(t)
	ctx := t.Context()
	const to, first = "new@example.com", "first_contact"

	for name, r := range map[string]fleetclient.CheckRequest{
		"a name, not an address": ownServer(1, to, first, "mail.example.com", today),
		"an IPv6 address":        ownServer(1, to, first, "2001:db8::1", today),
		"a day in another form":  ownServer(1, to, first, serverIP, "16/11/2026"),
		"no day":                 ownServer(1, to, first, serverIP, ""),
		"an unknown action":      ownServer(1, to, "preflight_test", serverIP, today),
	} {
		if _, err := s.Check(ctx, r); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("Check with %s: err = %v, want ErrInvalid", name, err)
		}
	}

	claim := fleetclient.Claim{AgentID: agent(1), Email: to, At: start, ServerIPv4: serverIP, Day: today, MessageID: 1}
	for name, mutate := range map[string]func(c *fleetclient.Claim){
		"no message":   func(c *fleetclient.Claim) { c.MessageID = 0 },
		"a bad server": func(c *fleetclient.Claim) { c.ServerIPv4 = "203.0.113" },
		"a bad day":    func(c *fleetclient.Claim) { c.Day = "2026-13-01" },
	} {
		c := claim
		mutate(&c)
		if _, err := s.Claim(ctx, c); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("Claim with %s: err = %v, want ErrInvalid", name, err)
		}
	}

	for name, p := range map[string]fleetclient.ServerPause{
		"no agent":        {AgentID: "", ServerIPv4: serverIP, Reason: "blocklisted"},
		"not an agent ID": {AgentID: "bot-6", ServerIPv4: serverIP, Reason: "blocklisted"},
		"no server":       {AgentID: agent(1), Reason: "blocklisted"},
		"no reason":       {AgentID: agent(1), ServerIPv4: serverIP},
		"a bad server":    {AgentID: agent(1), ServerIPv4: "203.0.113.256", Reason: "blocklisted"},
	} {
		if err := s.PauseServer(ctx, p); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("PauseServer with %s: err = %v, want ErrInvalid", name, err)
		}
	}
	for name, p := range map[string]fleetclient.ServerPause{
		"no agent":  {AgentID: "", ServerIPv4: serverIP},
		"no server": {AgentID: agent(1)},
	} {
		if err := s.ResumeServer(ctx, p); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("ResumeServer with %s: err = %v, want ErrInvalid", name, err)
		}
	}
	if n := count(t, s, "server_pauses") + count(t, s, "server_sends") + count(t, s, "server_claims") + count(t, s, "contacts"); n != 0 {
		t.Errorf("refused requests wrote %d rows, want 0", n)
	}
}
