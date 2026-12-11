package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestProposeStartsAWritingVersion(t *testing.T) {
	f := newStrategyFixture(t, planReply(t, clinicSection("Owner-run dental clinics in Austin"),
		"Whether Canadian clinics should be included."))

	if body := f.errorCode(f.do(http.MethodPost, agentA, "/strategy/propose", nil), http.StatusConflict); body.Error.Code != "no_brief" {
		t.Errorf("propose without a brief answered %q, want no_brief", body.Error.Code)
	}
	if p := f.page(); p.HasBrief || p.Candidate != nil || p.Lead != "Write the brief first." {
		t.Errorf("page without a brief = %+v, want no brief and no version", p)
	}

	f.setBrief()
	id := f.started("/strategy/propose", nil)
	p := f.page()
	if c := p.Candidate; c == nil || c.ID != id || c.Status != "writing" || c.StatusLabel != "Being written" {
		t.Fatalf("candidate after propose = %+v, want version %d being written", c, id)
	}
	if p.Lead != "Version 1 is being written." || p.WebSearch {
		t.Errorf("lead %q, web search %v; want version 1 being written without web search", p.Lead, p.WebSearch)
	}

	f.runJobs()
	p = f.page()
	c := p.Candidate
	if c == nil || c.Status != "proposed" || c.Section == nil || c.Section.Who != "Owner-run dental clinics in Austin" {
		t.Fatalf("candidate after writing = %+v, want the proposed section", c)
	}
	if !slices.Equal(c.Missing, []string{"Whether Canadian clinics should be included."}) || c.Origin != "Proposed by the agent, 11:42" {
		t.Errorf("missing %q, origin %q", c.Missing, c.Origin)
	}
	if len(p.History) != 1 || p.History[0].Note != "1 missing fact listed; waiting for your decision" || !p.History[0].Editable {
		t.Errorf("history = %+v, want the editable proposal with its missing fact", p.History)
	}
}

func TestApproveSupersedesThePrevious(t *testing.T) {
	f := newStrategyFixture(t, planReply(t, clinicSection("Veterinary clinics")),
		planReply(t, clinicSection("Dental clinics")))
	f.setBrief()
	v1 := f.proposed()
	f.clk.Advance(time.Hour)
	v2 := f.proposed()
	// Approving queues strategy.apply, which these tests never run.
	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/strategy/%d/approve", v1), nil), &struct{}{})

	p := f.page()
	if p.Candidate == nil || p.Candidate.ID != v2 || p.Approved == nil || p.Approved.ID != v1 {
		t.Fatalf("candidate %+v beside approved %+v, want version 2 beside version 1", p.Candidate, p.Approved)
	}
	if p.Lead != "Version 2 is proposed and waiting for your decision," {
		t.Errorf("lead = %q", p.Lead)
	}

	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/strategy/%d/approve", v2), nil), &struct{}{})
	if a, b := f.version(v1).Status, f.version(v2).Status; a != "superseded" || b != "approved" {
		t.Errorf("after approving version 2: version 1 %s, version 2 %s; want superseded and approved", a, b)
	}
	p = f.page()
	if p.Candidate != nil || p.Approved == nil || p.Approved.ID != v2 {
		t.Errorf("page = candidate %+v, approved %+v; want only version 2 approved", p.Candidate, p.Approved)
	}
	var got []string
	for _, r := range p.History {
		got = append(got, fmt.Sprintf("%d %s", r.Version, r.StatusLabel))
	}
	if want := []string{"2 Approved", "1 Superseded"}; !slices.Equal(got, want) {
		t.Errorf("history = %q, want %q", got, want)
	}

	body := f.errorCode(f.do(http.MethodPost, agentA, fmt.Sprintf("/strategy/%d/approve", v1), nil), http.StatusConflict)
	if body.Error.Code != "not_proposed" {
		t.Errorf("approving a superseded version answered %q, want not_proposed", body.Error.Code)
	}
	f.errorCode(f.do(http.MethodPost, agentA, "/strategy/999/approve", nil), http.StatusNotFound)
	f.errorCode(f.do(http.MethodPost, agentA, "/strategy/999/discard", nil), http.StatusNotFound)
}

func TestEditMakesAProposedOwnerVersion(t *testing.T) {
	f := newStrategyFixture(t, planReply(t, clinicSection("Dental clinics")))
	f.setBrief()
	v1 := f.proposed()

	var page strategyVersionPage
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/strategy/%d", v1), nil), &page)
	if page.NextVersion != 2 || page.ApprovedVersion != 0 || page.BasedOn != "Version 1 (proposed 11:42)" {
		t.Errorf("editor = next %d, approved %d, based on %q", page.NextVersion, page.ApprovedVersion, page.BasedOn)
	}

	bad := clinicSection("Dental clinics")
	bad.Where.Places[0].Country = ""
	bad.DailyVolume = 80
	bad.Angles = []string{"Same.", "Same."}
	body := f.errorCode(f.do(http.MethodPost, agentA, fmt.Sprintf("/strategy/%d/edit", v1),
		map[string]any{"sections": []strategy.Section{bad}}), http.StatusUnprocessableEntity)
	want := map[string]string{
		"places":       "Write each place with its country, such as Austin, Texas, US.",
		"daily_volume": "The daily volume 80 is not from 1 to 50.",
		"angle_2":      "The two angles are the same.",
	}
	for k, msg := range want {
		if body.Error.Fields[k] != msg {
			t.Errorf("field %s = %q, want %q", k, body.Error.Fields[k], msg)
		}
	}
	if vs, _ := f.svc.Strategy.List(t.Context()); len(vs) != 1 {
		t.Fatalf("a refused edit stored a version: %d versions", len(vs))
	}

	good := clinicSection("Owner-run dental and optometry clinics")
	good.Channel = ""
	good.Where.Places[0].Country = "united states"
	id := f.started(fmt.Sprintf("/strategy/%d/edit", v1), map[string]any{"sections": []strategy.Section{good}})
	v := f.version(id)
	if v.Status != "proposed" || v.Origin != "owner" || v.BasedOn != v1 || v.Version != 2 {
		t.Fatalf("edited version = %+v, want version 2 proposed by the owner from version 1", v)
	}
	if sec := v.Sections[0]; sec.Channel != "email" || sec.Where.Places[0].Country != "US" || sec.Who != good.Who {
		t.Errorf("stored section = %+v, want email to Austin, US", sec)
	}
	if c := f.page().Candidate; c == nil || c.ID != id || c.Origin != "Edited by you, from version 1, 11:42" {
		t.Errorf("candidate = %+v, want the owner's version 2", c)
	}
	f.errorCode(f.do(http.MethodPost, agentA, "/strategy/999/edit", map[string]any{"sections": []strategy.Section{good}}),
		http.StatusNotFound)
}

func TestDictateFilesSections(t *testing.T) {
	f := newStrategyFixture(t, planReply(t, clinicSection("Austin dental practices")))
	f.setBrief()

	body := f.errorCode(f.do(http.MethodPost, agentA, "/strategy/dictate", map[string]string{"text": "  "}),
		http.StatusUnprocessableEntity)
	if body.Error.Fields["text"] != "Write the strategy in your own words first." {
		t.Errorf("empty dictation answered %+v", body.Error)
	}

	words := "Contact Austin dental practices, up to 20 a day."
	id := f.started("/strategy/dictate", map[string]string{"text": words})
	if c := f.page().Candidate; c == nil || c.Status != "writing" || c.DictatedText != words {
		t.Fatalf("candidate = %+v, want the dictation being written", c)
	}
	f.runJobs()

	var v strategyVersionPage
	f.ok(f.do(http.MethodGet, agentA, fmt.Sprintf("/strategy/%d", id), nil), &v)
	if v.Status != "proposed" || v.Section == nil || v.Section.Who != "Austin dental practices" || v.DictatedText != words {
		t.Errorf("filed version = %+v, want the sections filed from the owner's words", v.strategyVersion)
	}
	if v.Origin != "From your own words, 11:42" {
		t.Errorf("origin = %q", v.Origin)
	}

	f.ok(f.do(http.MethodPost, agentA, fmt.Sprintf("/strategy/%d/discard", id), nil), &struct{}{})
	if got := f.version(id).Status; got != "discarded" {
		t.Errorf("status after discard = %q", got)
	}
}

func TestStrategyRoutesStayInsideTheirAgent(t *testing.T) {
	f := newStrategyFixture(t, planReply(t, clinicSection("Clinics only agent A reaches")))
	f.setBrief()
	id := f.proposed()

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/brief", agentA, agentB, "Rebuild online booking")
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/strategy", agentA, agentB, "Clinics only agent A reaches")
	apitest.CrossAgent(t, f.h, fmt.Sprintf("/api/agents/{id}/strategy/%d", id), agentA, agentB,
		"Clinics only agent A reaches")

	sec := map[string]any{"sections": []strategy.Section{clinicSection("Changed through agent B")}}
	for _, p := range []string{"/approve", "/discard", "/edit"} {
		if rec := f.do(http.MethodPost, agentB, fmt.Sprintf("/strategy/%d%s", id, p), sec); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s with agent B's ID answered %d, want 404", p, rec.Code)
		}
	}
	// B has no brief, so starting a version there is refused, and A's queue is untouched.
	f.errorCode(f.do(http.MethodPost, agentB, "/strategy/propose", nil), http.StatusConflict)
	f.errorCode(f.do(http.MethodPost, agentB, "/strategy/dictate", map[string]string{"text": "Agent B's words."}),
		http.StatusConflict)
	f.ok(f.do(http.MethodPut, agentB, "/brief", map[string]string{"brief": "Agent B's brief."}), &briefView{})

	if vs, _ := f.svc.Strategy.List(t.Context()); len(vs) != 1 || vs[0].Status != "proposed" {
		t.Errorf("agent A's versions after B's requests = %+v, want its one proposal unchanged", vs)
	}
	if b, _ := f.svc.Settings.BotBrief(t.Context()); b != "Rebuild online booking for independent clinics." {
		t.Errorf("agent A's brief = %q after B saved its own", b)
	}
}
