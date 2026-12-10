package fleet_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// jane is a person's LinkedIn handle, normalised as a lead identity holds it.
const jane = "in/jane-doe"

// connect is a check for a LinkedIn connection request from agent(slot)
// to jane.
func connect(slot int) fleetclient.CheckRequest {
	return fleetclient.CheckRequest{AgentID: agent(slot), Channel: "linkedin", To: jane, Action: "connect"}
}

// botsOnLiveAccount puts the bots in slots on environment env, which gets a
// live LinkedIn account.
func botsOnLiveAccount(t *testing.T, s *fleet.Store, env int, slots ...int) {
	t.Helper()
	liveAccount(t, s, env)
	for _, slot := range slots {
		addAgent(t, s, slot)
		useEnv(t, s, slot, env)
	}
}

// wantNoHandleInEvents fails when an event's detail holds jane's handle.
func wantNoHandleInEvents(t *testing.T, s *fleet.Store) {
	t.Helper()
	for _, e := range events(t, s) {
		if strings.Contains(strings.ToLower(e.detail), "jane") {
			t.Errorf("event %s holds the handle: %s", e.kind, e.detail)
		}
	}
}

func TestCheckRefusesAStoppedAccount(t *testing.T) {
	s, _ := newStore(t)
	botsOnLiveAccount(t, s, 1, 1, 2)
	setState(t, s, 1, "stopped", "warning")

	for _, slot := range []int{1, 2} {
		if got := reasonFor(t, s, connect(slot)); got != "account_stopped" {
			t.Errorf("agent %d's check = %q, want account_stopped", slot, got)
		}
	}
	e := events(t, s)
	if last := e[len(e)-1]; last.kind != "send.refused" || !strings.Contains(last.detail, `"reason":"account_stopped"`) {
		t.Errorf("last event = %+v, want send.refused for account_stopped", last)
	}
	wantNoHandleInEvents(t, s)
}

func TestCheckRefusesAnAccountNotLive(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, s *fleet.Store)
	}{
		{"no environment", func(t *testing.T, s *fleet.Store) {
			addAgent(t, s, 1)
		}},
		{"no account", func(t *testing.T, s *fleet.Store) {
			addAgent(t, s, 1)
			saveEnv(t, s, 1)
			useEnv(t, s, 1, 1)
		}},
		{"signed out", func(t *testing.T, s *fleet.Store) {
			addAgent(t, s, 1)
			saveEnv(t, s, 1)
			useEnv(t, s, 1, 1)
			addAccount(t, s, 1)
		}},
		{"read only", func(t *testing.T, s *fleet.Store) {
			addAgent(t, s, 1)
			saveEnv(t, s, 1)
			useEnv(t, s, 1, 1)
			addAccount(t, s, 1)
			setState(t, s, 1, "read_only", "")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := newStore(t)
			c.setup(t, s)
			if got := reasonFor(t, s, connect(1)); got != "account_not_live" {
				t.Errorf("check = %q, want account_not_live", got)
			}
		})
	}
}

func TestCheckRefusesAtTheSharedCap(t *testing.T) {
	s, clk := newStore(t)
	// Two bots share environment 1's account, newly live: 2 connects a day.
	botsOnLiveAccount(t, s, 1, 1, 2)
	wantReason := func(r fleetclient.CheckRequest, want string) {
		t.Helper()
		if got := reasonFor(t, s, r); got != want {
			t.Errorf("%s's %s check = %q, want %q", r.AgentID, r.Action, got, want)
		}
	}
	message := connect(1)
	message.Action = "message"

	begin(t, s, linkedinAct(1, 1, "connect"))
	wantReason(connect(2), "")
	begin(t, s, linkedinAct(2, 1, "connect"))
	wantReason(connect(1), "account_cap")
	wantReason(connect(2), "account_cap")
	wantReason(message, "") // each action has its own count

	endAct(t, s, 2, 1, "", false) // a failed act is not counted
	wantReason(connect(1), "")

	begin(t, s, linkedinAct(2, 2, "connect"))
	wantReason(connect(2), "account_cap")
	clk.Advance(day)
	wantReason(connect(2), "") // a new day, a new count

	like := connect(1)
	like.Action = "like"
	wantReason(like, "account_cap") // no cap for an unknown action
}

func TestBrowserCheckSkipsTheMailServerRules(t *testing.T) {
	s, _ := newStore(t)
	botsOnLiveAccount(t, s, 1, 1)
	if err := s.PauseServer(t.Context(), fleetclient.ServerPause{AgentID: agent(1), ServerIPv4: serverIP, Reason: "blocklisted"}); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	r := connect(1)
	r.ServerIPv4, r.Day = serverIP, today
	if got := reasonFor(t, s, r); got != "" {
		t.Errorf("check naming a paused mail server = %q, want allowed", got)
	}
}

func TestEmailCheckUnchanged(t *testing.T) {
	for _, channel := range []string{"", "email"} {
		t.Run("channel "+channel, func(t *testing.T) {
			s, clk := newStore(t)
			// The account rules would refuse bot 1 if email followed them.
			botsOnLiveAccount(t, s, 1, 1)
			setState(t, s, 1, "stopped", "warning")
			suppress(t, s, "handle", "info@example.com")
			suppress(t, s, "email", "stop@example.com")
			claim(t, s, fleetclient.Claim{AgentID: agent(2), Channel: channel, Email: "held@example.com", At: clk.Now()})
			if err := s.PauseServer(t.Context(), fleetclient.ServerPause{AgentID: agent(2), ServerIPv4: serverIP, Reason: "blocklisted"}); err != nil {
				t.Fatalf("PauseServer: %v", err)
			}

			for _, c := range []struct {
				req  fleetclient.CheckRequest
				want string
			}{
				{fleetclient.CheckRequest{To: "info@example.com", Domain: "example.com"}, ""},
				{fleetclient.CheckRequest{To: "stop@example.com"}, "suppressed"},
				{fleetclient.CheckRequest{To: "held@example.com"}, "held"},
				{ownServer(1, "info@example.com", "first_contact", serverIP, today), "server_paused"},
			} {
				c.req.AgentID, c.req.Channel = agent(1), channel
				if got := reasonFor(t, s, c.req); got != c.want {
					t.Errorf("Check(%+v) = %q, want %q", c.req, got, c.want)
				}
			}
			if _, ok := contactOf(t, s, "email", "held@example.com"); !ok {
				t.Error("the email claim registered no address")
			}
		})
	}
}

func TestFirstBotHoldsAHandle(t *testing.T) {
	cases := []struct {
		name    string
		replied bool
		after   time.Duration
		want    fleetclient.CheckResult
	}{
		{"held within 30 days", false, 29 * day, held(2, start.Add(30*day))},
		{"released after 31 days without a reply", false, 31 * day, fleetclient.CheckResult{Allowed: true}},
		{"held for good once the person replied", true, 90 * day, held(2, time.Time{})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, clk := newStore(t)
			botsOnLiveAccount(t, s, 1, 1, 2)
			first := fleetclient.Claim{AgentID: agent(2), Channel: "linkedin", Handle: " @IN/Jane-Doe ", At: clk.Now(), Replied: c.replied}
			if res := claim(t, s, first); !res.Allowed {
				t.Fatalf("first claim = %+v, want allowed", res)
			}
			wantContact(t, s, "handle", jane, contact{holder: agent(2), firstAt: start, lastAt: start, replied: c.replied})
			if n := count(t, s, "contacts"); n != 1 {
				t.Errorf("%d contacts, want the handle only", n)
			}
			clk.Advance(c.after)

			if got := reasonFor(t, s, connect(2)); got != "" {
				t.Errorf("the holder's own check = %q, want allowed", got)
			}
			if got, err := s.Check(t.Context(), connect(1)); err != nil || got != c.want {
				t.Errorf("agent 1's check = %+v, %v, want %+v", got, err, c.want)
			}
			if got := claim(t, s, fleetclient.Claim{AgentID: agent(1), Channel: "linkedin", Handle: jane, At: clk.Now()}); got != c.want {
				t.Errorf("agent 1's claim = %+v, want %+v", got, c.want)
			}
			wantHolder := 2
			if c.want.Allowed {
				wantHolder = 1
			}
			if got, _ := contactOf(t, s, "handle", jane); got.holder != agent(wantHolder) {
				t.Errorf("holder = %s, want %s", got.holder, agent(wantHolder))
			}
			wantNoHandleInEvents(t, s)
		})
	}
}

func TestHandleRequestsNeedAHandle(t *testing.T) {
	s, _ := newStore(t)

	for _, r := range []fleetclient.CheckRequest{
		{AgentID: agent(1), Channel: "linkedin", To: " @ "},
		{AgentID: agent(1), Channel: "linkedin", To: "in/jane doe"},
		{AgentID: "", Channel: "linkedin", To: jane},
	} {
		if res, err := s.Check(t.Context(), r); !errors.Is(err, fleet.ErrInvalid) || res.Allowed {
			t.Errorf("Check(%+v) = %+v, %v, want ErrInvalid", r, res, err)
		}
	}
	for _, c := range []fleetclient.Claim{
		{AgentID: agent(1), Channel: "linkedin", Email: "info@example.com", At: start},
		{AgentID: agent(1), Channel: "linkedin", Handle: jane},
	} {
		if res, err := s.Claim(t.Context(), c); !errors.Is(err, fleet.ErrInvalid) || res.Allowed {
			t.Errorf("Claim(%+v) = %+v, %v, want ErrInvalid", c, res, err)
		}
	}
	if n := count(t, s, "contacts") + count(t, s, "events"); n != 0 {
		t.Errorf("%d rows written for invalid requests, want 0", n)
	}
}
