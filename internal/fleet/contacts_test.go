package fleet_test

import (
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func suppress(t *testing.T, s *fleet.Store, kind, value string) {
	t.Helper()
	if _, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: agent(1), Kind: kind, Value: value, Reason: "stop"}); err != nil {
		t.Fatalf("Suppress(%s): %v", kind, err)
	}
}

func claim(t *testing.T, s *fleet.Store, c fleetclient.Claim) fleetclient.CheckResult {
	t.Helper()
	res, err := s.Claim(t.Context(), c)
	if err != nil {
		t.Fatalf("Claim(%s): %v", c.AgentID, err)
	}
	return res
}

// contact is one row of the contact register.
type contact struct {
	holder          string
	firstAt, lastAt time.Time
	replied         bool
}

func contactOf(t *testing.T, s *fleet.Store, kind, value string) (contact, bool) {
	t.Helper()
	var c contact
	var firstAt, lastAt int64
	err := fleet.DB(s).QueryRowContext(t.Context(),
		`SELECT agent_id, first_at, last_at, replied FROM contacts WHERE kind = ? AND value = ?`, kind, value).
		Scan(&c.holder, &firstAt, &lastAt, &c.replied)
	if errors.Is(err, sql.ErrNoRows) {
		return contact{}, false
	}
	if err != nil {
		t.Fatalf("reading contact %s: %v", kind, err)
	}
	c.firstAt, c.lastAt = time.UnixMilli(firstAt).UTC(), time.UnixMilli(lastAt).UTC()
	return c, true
}

func wantContact(t *testing.T, s *fleet.Store, kind, value string, want contact) {
	t.Helper()
	got, ok := contactOf(t, s, kind, value)
	if !ok || got.holder != want.holder || !got.firstAt.Equal(want.firstAt) || !got.lastAt.Equal(want.lastAt) || got.replied != want.replied {
		t.Errorf("contact %s = %+v (found %v), want %+v", kind, got, ok, want)
	}
}

// held is the answer for a contact agent(n) holds until until, or for good
// when until is zero.
func held(n int, until time.Time) fleetclient.CheckResult {
	return fleetclient.CheckResult{Reason: "held", HolderAgentID: agent(n), HeldUntil: until}
}

func TestCheckRules(t *testing.T) {
	allowed := fleetclient.CheckResult{Allowed: true}
	suppressed := fleetclient.CheckResult{Reason: "suppressed"}

	cases := []struct {
		name  string
		setup func(t *testing.T, s *fleet.Store, clk *clock.Fake)
		req   fleetclient.CheckRequest
		want  fleetclient.CheckResult
	}{
		{
			name:  "suppressed address",
			setup: func(t *testing.T, s *fleet.Store, _ *clock.Fake) { suppress(t, s, "email", "info@example.com") },
			req:   fleetclient.CheckRequest{AgentID: agent(1), To: " INFO@Example.com "},
			want:  suppressed,
		},
		{
			name:  "suppressed business domain",
			setup: func(t *testing.T, s *fleet.Store, _ *clock.Fake) { suppress(t, s, "domain", "example.com") },
			req:   fleetclient.CheckRequest{AgentID: agent(1), To: "sales@example.com"},
			want:  suppressed,
		},
		{
			name: "free-mail address whose domain must not match",
			setup: func(t *testing.T, s *fleet.Store, _ *clock.Fake) {
				// Suppress refuses a free-mail domain, so the row is written
				// directly: Check must not rely on Suppress to keep it out.
				if _, err := fleet.DB(s).ExecContext(t.Context(), `INSERT INTO suppressions
					(kind, value, reason, agent_id, created_at) VALUES ('domain', 'gmail.com', 'stop', 'ag_aaaaaaaaaaaa', 1)`); err != nil {
					t.Fatalf("inserting a free-mail domain: %v", err)
				}
				suppress(t, s, "email", "other@gmail.com")
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "sam@gmail.com"},
			want: allowed,
		},
		{
			name: "held by another agent within 30 days",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.com", At: clk.Now()})
				clk.Advance(29 * day)
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "info@example.com"},
			want: held(2, start.Add(30*day)),
		},
		{
			name: "business domain held by another agent",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.com", Domain: "example.com", At: clk.Now()})
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "sales@example.com", Domain: "https://www.example.com/"},
			want: held(2, start.Add(30*day)),
		},
		{
			name: "held and replied after 90 days",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.com", At: clk.Now(), Replied: true})
				clk.Advance(90 * day)
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "info@example.com"},
			want: held(2, time.Time{}),
		},
		{
			name: "held by the same agent",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: "info@example.com", Domain: "example.com", At: clk.Now()})
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "info@example.com", Domain: "example.com"},
			want: allowed,
		},
		{
			name: "released after 31 days without a reply",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.com", Domain: "example.com", At: clk.Now()})
				clk.Advance(31 * day)
			},
			req:  fleetclient.CheckRequest{AgentID: agent(1), To: "info@example.com", Domain: "example.com"},
			want: allowed,
		},
		{
			name:  "never seen",
			setup: func(*testing.T, *fleet.Store, *clock.Fake) {},
			req:   fleetclient.CheckRequest{AgentID: agent(1), To: "info@example.com", Domain: "example.com"},
			want:  allowed,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, clk := newStore(t)
			c.setup(t, s, clk)
			before := map[string]int{}
			for _, table := range []string{"suppressions", "contacts", "agents", "events"} {
				before[table] = count(t, s, table)
			}

			got, err := s.Check(t.Context(), c.req)

			if err != nil || got != c.want {
				t.Fatalf("Check = %+v, %v, want %+v", got, err, c.want)
			}
			for _, table := range []string{"suppressions", "contacts", "agents"} {
				if n := count(t, s, table); n != before[table] {
					t.Errorf("Check changed %s from %d to %d rows, want none", table, before[table], n)
				}
			}
			wantEvents := before["events"]
			if !c.want.Allowed {
				wantEvents++
			}
			e := events(t, s)
			if len(e) != wantEvents {
				t.Fatalf("%d events, want %d: one send.refused only when refused", len(e), wantEvents)
			}
			if c.want.Allowed {
				return
			}
			if last := e[len(e)-1]; last.kind != "send.refused" || *last.agentID != agent(1) ||
				!strings.Contains(last.detail, `"reason":"`+c.want.Reason+`"`) {
				t.Errorf("last event = %+v, want send.refused by agent 1 with reason %s", last, c.want.Reason)
			}
		})
	}
}

func TestCheckReportsWhenAHoldLapses(t *testing.T) {
	const email, domain = "info@example.com", "example.com"
	cases := []struct {
		name  string
		setup func(t *testing.T, s *fleet.Store, clk *clock.Fake)
		want  fleetclient.CheckResult
	}{
		{
			name: "one hold, 30 days after its last message",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: email, At: clk.Now()})
				clk.Advance(10 * day)
			},
			want: held(2, start.Add(30*day)),
		},
		{
			name: "the business held after the address",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: email, At: clk.Now()})
				clk.Advance(5 * day)
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "sales@example.com", Domain: domain, At: clk.Now()})
			},
			want: held(2, start.Add(35*day)),
		},
		{
			name: "the address held after the business",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "sales@example.com", Domain: domain, At: clk.Now()})
				clk.Advance(5 * day)
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: email, At: clk.Now()})
			},
			want: held(2, start.Add(35*day)),
		},
		{
			name: "a replied hold gives zero",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: email, At: clk.Now(), Replied: true})
			},
			want: held(2, time.Time{}),
		},
		{
			name: "a replied hold beside one that lapses gives zero",
			setup: func(t *testing.T, s *fleet.Store, clk *clock.Fake) {
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: email, At: clk.Now(), Replied: true})
				clk.Advance(5 * day)
				claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "sales@example.com", Domain: domain, At: clk.Now()})
			},
			want: held(2, time.Time{}),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, clk := newStore(t)
			c.setup(t, s, clk)

			got, err := s.Check(t.Context(), fleetclient.CheckRequest{AgentID: agent(1), To: email, Domain: domain})

			if err != nil || got != c.want {
				t.Errorf("Check = %+v, %v, want %+v", got, err, c.want)
			}
			// A claim answers with the same rows, so a refused claim says the same.
			if got := claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: email, Domain: domain, At: clk.Now()}); got != c.want {
				t.Errorf("Claim = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCheckRefusesInvalidRequests(t *testing.T) {
	s, _ := newStore(t)

	for _, r := range []fleetclient.CheckRequest{
		{AgentID: "", To: "info@example.com"},
		{AgentID: "bot-6", To: "info@example.com"},
		{AgentID: agent(1), To: ""},
		{AgentID: agent(1), To: "not an address"},
	} {
		if res, err := s.Check(t.Context(), r); !errors.Is(err, fleet.ErrInvalid) || res.Allowed {
			t.Errorf("Check(%+v) = %+v, %v, want ErrInvalid and not allowed", r, res, err)
		}
	}
	if n := count(t, s, "events"); n != 0 {
		t.Errorf("%d events for invalid checks, want 0", n)
	}
}

func TestClaimRules(t *testing.T) {
	s, clk := newStore(t)
	const email, domain = "info@example.com", "example.com"
	both := func(slot int, replied bool) fleetclient.Claim {
		return fleetclient.Claim{AgentID: agent(slot), Email: email, Domain: domain, At: clk.Now(), Replied: replied}
	}

	// The first claim wins, for the address and the business.
	if res := claim(t, s, both(1, false)); !res.Allowed {
		t.Fatalf("first claim = %+v, want allowed", res)
	}
	for _, kv := range [][2]string{{"email", email}, {"domain", domain}} {
		wantContact(t, s, kv[0], kv[1], contact{holder: agent(1), firstAt: start, lastAt: start})
	}
	if e := events(t, s); len(e) != 1 || e[0].kind != "contact.claimed" || *e[0].agentID != agent(1) {
		t.Errorf("events = %+v, want one contact.claimed by slot 1", e)
	}

	// The holder refreshes last_at; first_at stays.
	clk.Advance(10 * day)
	refreshed := clk.Now()
	if res := claim(t, s, both(1, false)); !res.Allowed {
		t.Fatalf("holder's claim = %+v, want allowed", res)
	}
	wantContact(t, s, "email", email, contact{holder: agent(1), firstAt: start, lastAt: refreshed})

	// Another slot is refused within 30 days of last_at, and nothing changes.
	clk.Advance(29 * day)
	eventsBefore := count(t, s, "events")
	if res, want := claim(t, s, both(2, false)), held(1, refreshed.Add(30*day)); res != want {
		t.Errorf("claim by slot 2 after 29 days = %+v, want %+v", res, want)
	}
	wantContact(t, s, "email", email, contact{holder: agent(1), firstAt: start, lastAt: refreshed})
	if n := count(t, s, "events"); n != eventsBefore {
		t.Errorf("a refused claim recorded %d events, want none", n-eventsBefore)
	}

	// ...and takes over after.
	clk.Advance(2 * day)
	if res := claim(t, s, both(2, false)); !res.Allowed {
		t.Fatalf("claim by slot 2 after 31 days = %+v, want allowed", res)
	}
	for _, kv := range [][2]string{{"email", email}, {"domain", domain}} {
		wantContact(t, s, kv[0], kv[1], contact{holder: agent(2), firstAt: start, lastAt: clk.Now()})
	}

	// replied is permanent.
	claim(t, s, both(2, true))
	clk.Advance(day)
	claim(t, s, both(2, false))
	wantContact(t, s, "email", email, contact{holder: agent(2), firstAt: start, lastAt: clk.Now(), replied: true})
	clk.Advance(90 * day)
	if res := claim(t, s, both(1, false)); res.Allowed || res.HolderAgentID != agent(2) {
		t.Errorf("claim by slot 1 90 days after a reply = %+v, want held by 2", res)
	}
}

func TestClaimNeverMovesLastAtBack(t *testing.T) {
	s, clk := newStore(t)
	claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: "info@example.com", At: clk.Now()})

	claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: "info@example.com", At: clk.Now().Add(-5 * day)})

	wantContact(t, s, "email", "info@example.com", contact{holder: agent(1), firstAt: start, lastAt: start})
}

func TestClaimWithoutABusinessDomainClaimsOnlyTheAddress(t *testing.T) {
	// Strangers share a free-mail domain, so it is never held as a business.
	for _, domain := range []string{"", "Gmail.com"} {
		s, clk := newStore(t)

		claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: "sam@gmail.com", Domain: domain, At: clk.Now()})

		if n := count(t, s, "contacts"); n != 1 {
			t.Errorf("domain %q: %d contacts, want only the address", domain, n)
		}
		wantContact(t, s, "email", "sam@gmail.com", contact{holder: agent(1), firstAt: start, lastAt: start})
	}
}

func TestClaimRefusesInvalidRequests(t *testing.T) {
	s, clk := newStore(t)

	for _, c := range []fleetclient.Claim{
		{AgentID: "", Email: "info@example.com", At: clk.Now()},
		{AgentID: "bot-6", Email: "info@example.com", At: clk.Now()},
		{AgentID: agent(1), Email: "info@example.com"},
		{AgentID: agent(1), Email: "", Domain: "example.com", At: clk.Now()},
		{AgentID: agent(1), Email: "not an address", At: clk.Now()},
	} {
		if res, err := s.Claim(t.Context(), c); !errors.Is(err, fleet.ErrInvalid) || res.Allowed {
			t.Errorf("Claim(%+v) = %+v, %v, want ErrInvalid and not allowed", c, res, err)
		}
	}
	if n := count(t, s, "contacts") + count(t, s, "events"); n != 0 {
		t.Errorf("%d rows written for invalid claims, want 0", n)
	}
}

func TestConcurrentClaimsHaveOneWinner(t *testing.T) {
	s, clk := newStore(t)
	const n = 20
	slotOf := func(i int) int { return 1 + i%2 }
	results := make([]fleetclient.CheckResult, n)
	errs := make([]error, n)

	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			results[i], errs[i] = s.Claim(t.Context(),
				fleetclient.Claim{AgentID: agent(slotOf(i)), Email: "info@example.com", Domain: "example.com", At: clk.Now()})
		})
	}
	wg.Wait()

	winners := map[int]bool{}
	for i, res := range results {
		if errs[i] != nil {
			t.Fatalf("claim %d: %v", i, errs[i])
		}
		if res.Allowed {
			winners[slotOf(i)] = true
		}
	}
	if len(winners) != 1 {
		t.Fatalf("slots with an allowed claim = %v, want exactly one", winners)
	}
	winner := 1
	if winners[2] {
		winner = 2
	}
	for i, res := range results {
		want := fleetclient.CheckResult{Allowed: true}
		if slotOf(i) != winner {
			want = held(winner, start.Add(30*day))
		}
		if res != want {
			t.Errorf("claim %d by slot %d = %+v, want %+v", i, slotOf(i), res, want)
		}
	}
	if c, _ := contactOf(t, s, "email", "info@example.com"); c.holder != agent(winner) {
		t.Errorf("holder = %s, want the winner %s", c.holder, agent(winner))
	}
}
