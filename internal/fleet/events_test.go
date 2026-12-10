package fleet_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestRecordEventStoresKindAgentAndDetail(t *testing.T) {
	s, _ := newStore(t)

	if err := s.RecordEvent(t.Context(), "lease.granted", agent(4), map[string]any{"env": 3}); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}
	if err := s.RecordEvent(t.Context(), "view.opened", "", nil); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}

	got := events(t, s)
	if len(got) != 2 {
		t.Fatalf("events = %+v, want 2", got)
	}
	if e := got[0]; e.kind != "lease.granted" || e.agentID == nil || *e.agentID != agent(4) || e.detail != `{"env":3}` {
		t.Errorf("first event = %s agent %v %s, want lease.granted for agent 4 with its detail", e.kind, e.agentID, e.detail)
	}
	if e := got[1]; e.agentID != nil || e.detail != "{}" {
		t.Errorf("second event agent = %v, detail = %s; want the fleet's stored as NULL and no detail as {}", e.agentID, e.detail)
	}
}

func TestEventsNeverContainAddresses(t *testing.T) {
	s, clk := newStore(t)
	ctx := t.Context()
	const leadName = "Example Dental"

	// Every store method that records an event, fed addresses and a lead's name.
	deleted := createAgent(t, s, "Job 2").ID
	for _, e := range []fleetclient.Suppression{
		{AgentID: agent(1), Kind: "email", Value: "stop@example.com", Reason: "stop"},
		{AgentID: agent(1), Kind: "domain", Value: "example.net", Reason: "stop"},
	} {
		if _, err := s.Suppress(ctx, e); err != nil {
			t.Fatalf("Suppress: %v", err)
		}
	}
	claim(t, s, fleetclient.Claim{AgentID: agent(2), Email: "info@example.org", Domain: "example.org", At: clk.Now()})
	claim(t, s, fleetclient.Claim{AgentID: agent(1), Email: "info@example.org", Domain: "example.org", At: clk.Now()})
	for _, r := range []fleetclient.CheckRequest{
		{AgentID: agent(1), To: "stop@example.com", Name: leadName},
		{AgentID: agent(1), To: "sales@example.net", Name: leadName},
		{AgentID: agent(1), To: "owner@example.org", Domain: "example.org", Name: leadName},
	} {
		if res, err := s.Check(ctx, r); err != nil || res.Allowed {
			t.Fatalf("Check = %+v, %v, want a refusal", res, err)
		}
	}
	if err := s.DeleteAgent(ctx, deleted); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}

	kinds := map[string]bool{}
	for _, e := range events(t, s) {
		kinds[e.kind] = true
		for _, leak := range []string{"@", "example.com", "example.net", "example.org", leadName} {
			if strings.Contains(e.detail, leak) {
				t.Errorf("%s event detail %s contains %q", e.kind, e.detail, leak)
			}
		}
	}
	for _, k := range []string{"agent.created", "suppression.added", "contact.claimed", "send.refused", "agent.deleted"} {
		if !kinds[k] {
			t.Errorf("no %s event was recorded, so it was not checked", k)
		}
	}
}
