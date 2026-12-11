package api

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

func TestAgentOverviewKeepsAgentsApart(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Agent A"), f.create("Agent B")
	f.flight(a.ID, "Harbour Dental Studio")
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/overview", a.ID, b.ID, "Harbour Dental Studio")
}

func TestAgentOverviewShowsTheOldScreensFacts(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	lead := f.flight(a.ID, "Harbour Dental Studio")
	f.message(a.ID, lead, "in", "received", "interested", 0, t0.Add(-time.Hour))
	f.item(a.ID, lead, "reply")
	f.spend(a.ID, 140_000)
	f.exec(a.ID, `INSERT INTO actions (at, type, channel, prompt_id, prompt_version, model, result, reason,
		duration_ms, cost_micros, detail_json, lead_id) VALUES (?, 'lead.found', '', '', 0, '', 'success', '', 0, 0, '{}', ?)`,
		t0.Add(-48*time.Hour).UnixMilli(), lead)

	var v agentOverviewJSON
	f.getJSON("/api/agents/"+a.ID+"/overview?days=7", &v)

	if v.Days != 7 || v.Pending != 1 || v.Spend.TodayMicros != 140_000 || v.Spend.PeriodMicros != 140_000 {
		t.Errorf("overview %+v, want 7 days, 1 pending and $0.14 spent", v)
	}
	if len(v.Funnel) != 6 || v.Funnel[0].Count != 1 || v.Funnel[5].Label != "Call booked" {
		t.Errorf("funnel %+v, want six stages, 1 found", v.Funnel)
	}
	if len(v.Channels) != 1 || v.Channels[0].Channel != "email" || v.Channels[0].Contacted != 1 || v.Channels[0].Positive != 1 {
		t.Errorf("channels %+v, want email with 1 contacted and 1 positive", v.Channels)
	}
	if len(v.Needs) != 1 || v.Needs[0].What != "1 draft to approve" || v.Needs[0].Href != "approvals" {
		t.Errorf("needs %+v, want the draft to approve", v.Needs)
	}
	if len(v.Flights) != 1 {
		t.Fatalf("flights %+v, want one", v.Flights)
	}
	kinds := []string{}
	for _, s := range v.Flights[0].Steps {
		kinds = append(kinds, s.Kind)
	}
	if !slices.Equal(kinds, []string{"sent", "reply"}) || v.Flights[0].Steps[1].Day != 0 {
		t.Errorf("strip %+v, want the email sent and the reply on day 0", v.Flights[0].Steps)
	}
}
