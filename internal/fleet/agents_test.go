package fleet_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// check is s's answer to r.
func check(t *testing.T, s *fleet.Store, r fleetclient.CheckRequest) fleetclient.CheckResult {
	t.Helper()
	res, err := s.Check(t.Context(), r)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return res
}

// createAgent adds an agent called name to s.
func createAgent(t *testing.T, s *fleet.Store, name string) fleet.Agent {
	t.Helper()
	a, err := s.CreateAgent(t.Context(), name, "book_calls")
	if err != nil {
		t.Fatalf("CreateAgent(%q): %v", name, err)
	}
	return a
}

func TestAgentIDsAreUniqueAndWellFormed(t *testing.T) {
	wellFormed := regexp.MustCompile(`^ag_[a-z2-7]{12}$`)
	seen := map[string]bool{}
	for range 10_000 {
		id := fleet.NewAgentID()
		if !wellFormed.MatchString(id) {
			t.Fatalf("NewAgentID() = %q, want ag_ and 12 lowercase base32 characters", id)
		}
		if seen[id] {
			t.Fatalf("NewAgentID() repeated %q", id)
		}
		seen[id] = true
	}
}

func TestCreateAgentAddsARunningAgent(t *testing.T) {
	s, _ := newStore(t)

	a, err := s.CreateAgent(t.Context(), "Web clients, Austin", "get_signups")
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}

	want := fleet.Agent{ID: a.ID, Name: "Web clients, Austin", Goal: "get_signups", State: "running", CreatedAt: start}
	if a != want {
		t.Errorf("CreateAgent = %+v, want %+v", a, want)
	}
	if got, err := s.GetAgent(t.Context(), a.ID); err != nil || got != want {
		t.Errorf("GetAgent = %+v, %v; want %+v", got, err, want)
	}
	if e := events(t, s); len(e) != 1 || e[0].kind != "agent.created" || *e[0].agentID != a.ID {
		t.Errorf("events = %+v, want one agent.created for %s", e, a.ID)
	}
}

func TestCreateAgentNeedsAName(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.CreateAgent(t.Context(), "", "book_calls"); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("CreateAgent without a name = %v, want ErrInvalid", err)
	}
	if n := count(t, s, "agents"); n != 0 {
		t.Errorf("%d agents after a refused create, want 0", n)
	}
}

func TestListAgentsKeepsCreationOrderWithinTheSameInstant(t *testing.T) {
	s, _ := newStore(t)
	want := []string{
		createAgent(t, s, "First").ID,
		createAgent(t, s, "Second").ID,
		createAgent(t, s, "Third").ID,
	}

	agents, err := s.ListAgents(t.Context())
	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	var got []string
	for _, a := range agents {
		got = append(got, a.ID)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("ListAgents = %v, want agents in creation order %v", got, want)
	}
}

func TestNoCapOnAgents(t *testing.T) {
	s, clk := newStore(t)
	var want []string
	for i := range 12 {
		// The same name twice is allowed: an agent is its ID.
		want = append(want, createAgent(t, s, fmt.Sprintf("Job %d", i/2)).ID)
		clk.Advance(time.Millisecond)
	}

	agents, err := s.ListAgents(t.Context())
	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	var got []string
	for _, a := range agents {
		got = append(got, a.ID)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("ListAgents = %v, want all 12 in the order they were created, %v", got, want)
	}
}

func TestGetAgentRefusesAnUnknownID(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.GetAgent(t.Context(), fleet.NewAgentID()); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("GetAgent(unknown) = %v, want ErrInvalid", err)
	}
}

func TestSetAgentStatePausesAndResumes(t *testing.T) {
	s, _ := newStore(t)
	a := createAgent(t, s, "Job")

	for _, state := range []string{"paused", "running"} {
		if err := s.SetAgentState(t.Context(), a.ID, state); err != nil {
			t.Fatalf("SetAgentState(%s): %v", state, err)
		}
		if got, err := s.GetAgent(t.Context(), a.ID); err != nil || got.State != state {
			t.Errorf("after SetAgentState(%s), state = %q, %v", state, got.State, err)
		}
	}
	e := events(t, s)
	if len(e) != 3 || e[1].kind != "agent.paused" || e[2].kind != "agent.resumed" || *e[2].agentID != a.ID {
		t.Errorf("events = %+v, want agent.created, agent.paused, agent.resumed for %s", e, a.ID)
	}

	for _, tt := range []struct{ id, state string }{{a.ID, "stopped"}, {fleet.NewAgentID(), "paused"}} {
		if err := s.SetAgentState(t.Context(), tt.id, tt.state); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("SetAgentState(%s, %s) = %v, want ErrInvalid", tt.id, tt.state, err)
		}
	}
	if n := count(t, s, "events"); n != 3 {
		t.Errorf("%d events after refused moves, want 3", n)
	}
}

func TestDeleteAgentRecordsItsHistory(t *testing.T) {
	s, clk := newStore(t)
	a, keep := createAgent(t, s, "Job 1"), createAgent(t, s, "Job 2")
	clk.Advance(day)

	if err := s.DeleteAgent(t.Context(), a.ID); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}

	if agents, err := s.ListAgents(t.Context()); err != nil || len(agents) != 1 || agents[0].ID != keep.ID {
		t.Errorf("ListAgents = %+v, %v; want only the other agent", agents, err)
	}
	last := events(t, s)[2]
	var detail map[string]any
	if err := json.Unmarshal([]byte(last.detail), &detail); err != nil {
		t.Fatalf("decoding agent.deleted: %v", err)
	}
	want := map[string]any{"name": "Job 1", "goal": "book_calls", "created_at": float64(start.UnixMilli())}
	if last.kind != "agent.deleted" || *last.agentID != a.ID || fmt.Sprint(detail) != fmt.Sprint(want) {
		t.Errorf("last event = %s %v %s, want agent.deleted for %s with %v", last.kind, *last.agentID, last.detail, a.ID, want)
	}
	if err := s.DeleteAgent(t.Context(), a.ID); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("deleting it again = %v, want ErrInvalid", err)
	}
}

// Shared lists only grow (invariant 10), and a person who replied to a
// deleted agent is not cold-emailed by another (architecture-web §6.3).
func TestDeleteAgentKeepsSuppressionsAndHolds(t *testing.T) {
	s, _ := newStore(t)
	a, b := createAgent(t, s, "Job 1"), createAgent(t, s, "Job 2")
	if _, err := s.Suppress(t.Context(), fleetclient.Suppression{AgentID: a.ID, Kind: "email",
		Value: "stop@example.com", Reason: "opt_out"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	claim(t, s, fleetclient.Claim{AgentID: a.ID, Email: "info@example.org", Domain: "example.org", At: start, Replied: true})

	if err := s.DeleteAgent(t.Context(), a.ID); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}

	if res := check(t, s, fleetclient.CheckRequest{AgentID: b.ID, To: "stop@example.com"}); res.Reason != "suppressed" {
		t.Errorf("after the delete, the check for a suppressed address = %+v, want suppressed", res)
	}
	res := check(t, s, fleetclient.CheckRequest{AgentID: b.ID, To: "info@example.org", Domain: "example.org"})
	if res.Reason != "held" || res.HolderAgentID != a.ID {
		t.Errorf("after the delete, the check for a person who replied = %+v, want held by %s", res, a.ID)
	}
}

func TestRenameAgentChangesOnlyItsName(t *testing.T) {
	s, _ := newStore(t)
	a := createAgent(t, s, "Web clients, Austin")

	if err := s.RenameAgent(t.Context(), a.ID, "Web clients, Dallas"); err != nil {
		t.Fatalf("RenameAgent: %v", err)
	}
	got, err := s.GetAgent(t.Context(), a.ID)
	if err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	a.Name = "Web clients, Dallas"
	if got != a {
		t.Errorf("after RenameAgent the agent is %+v, want %+v", got, a)
	}
	for _, c := range []struct{ id, name string }{{a.ID, ""}, {"ag_7k2m9x4qpz3c", "Somebody"}} {
		if err := s.RenameAgent(t.Context(), c.id, c.name); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("RenameAgent(%q, %q) = %v, want ErrInvalid", c.id, c.name, err)
		}
	}
}
