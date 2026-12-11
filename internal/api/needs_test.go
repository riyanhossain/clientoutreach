package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// stopBrowser puts agent id in a browser environment whose LinkedIn account
// asked to sign in again.
func (f *fixture) stopBrowser(id string) {
	f.t.Helper()
	ctx := f.t.Context()
	steps := []error{
		f.reg.SaveEnvironment(ctx, fleet.Environment{Slot: 1, Name: "Founder browser"}),
		f.reg.UseEnvironment(ctx, id, 1),
		f.reg.AddAccount(ctx, 1, "linkedin", t0.Add(-72*time.Hour)),
		f.reg.SetAccountState(ctx, 1, "linkedin", "read_only", ""),
		f.reg.SetAccountState(ctx, 1, "linkedin", "stopped", "login"),
	}
	for _, err := range steps {
		if err != nil {
			f.t.Fatalf("stopping a browser account: %v", err)
		}
	}
}

// postDraft adds a post draft for this week.
func (f *fixture) postDraft(id string) {
	f.t.Helper()
	f.exec(id, `INSERT INTO posts (week_of, body, status, scheduled_at, missing_json, prompt_id, prompt_version, model,
		created_at) VALUES ('2026-12-07', 'A post', 'draft', ?, '[]', 'post_batch', 1, 'example/draft', ?)`,
		store.Ms(t0.Add(24*time.Hour)), store.Ms(t0.Add(-time.Hour)))
}

func TestNeedsYouMostUrgentFirst(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Web clients, Austin"), f.create("Clients for the pet clinic")
	// Seeded least urgent first, so the order cannot come from insertion.
	f.strategy(b.ID, 1, "proposed")
	f.postDraft(a.ID)
	lead := f.lead(a.ID, "Brightside Physio")
	f.item(a.ID, lead, "sequence")
	f.item(a.ID, lead, "spot_check")
	f.item(b.ID, f.lead(b.ID, "Mesa Verde Landscaping"), "reply")
	f.stopBrowser(a.ID)

	var got struct {
		Needs []needJSON `json:"needs"`
	}
	f.getJSON("/api/needs", &got)
	var whats []string
	for _, n := range got.Needs {
		whats = append(whats, n.What+" · "+n.Where)
	}
	want := []string{
		"LinkedIn asked to sign in again · Founder browser · Web clients, Austin",
		"1 reply to answer · Clients for the pet clinic",
		"1 spot check · Web clients, Austin",
		"1 sequence to approve · Web clients, Austin",
		"1 post to approve · Web clients, Austin",
		"1 strategy to approve · Clients for the pet clinic",
	}
	if !slices.Equal(whats, want) {
		t.Errorf("GET /api/needs =\n%q\nwant\n%q", whats, want)
	}
	if n := got.Needs[1]; n.AgentID != b.ID || n.Href != "/agents/"+b.ID+"/approvals" {
		t.Errorf("the reply links to %q for %q, want agent B's approvals", n.Href, n.AgentID)
	}
}

func TestNeedsYouNamesAnAgentThatDidNotStart(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	f.postDraft(a.ID)
	if err := f.host.Stop(t.Context(), a.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	var got struct {
		Needs []needJSON `json:"needs"`
	}
	f.getJSON("/api/needs", &got)
	if len(got.Needs) != 1 || got.Needs[0].What != "Web clients, Austin is not running" {
		t.Errorf("GET /api/needs with a stopped agent = %+v, want one item naming it", got.Needs)
	}
}

func TestNeedsIsAnEmptyListWhenNothingNeedsYou(t *testing.T) {
	for _, agents := range []int{0, 1} {
		f := newFixture(t)
		for range agents {
			f.create("Web clients, Austin")
		}
		if body := strings.TrimSpace(f.do(http.MethodGet, "/api/needs", "").Body.String()); body != `{"needs":[]}` {
			t.Errorf("with %d agents GET /api/needs = %s, want {\"needs\":[]}", agents, body)
		}
		var v struct {
			Needs json.RawMessage `json:"needs"`
		}
		f.getJSON("/api/overview", &v)
		if string(v.Needs) != "[]" {
			t.Errorf("with %d agents the overview's needs = %s, want []", agents, v.Needs)
		}
	}
}

// verdictOf stores lead.verify's verdict on lead in agent id.
func (f *fixture) verdictOf(id string, lead int64, verdict string, at time.Time) {
	f.t.Helper()
	f.exec(id, `INSERT INTO verifications (lead_id, verdict, decided_by, reason, signals_json, sources_json, model,
		checked_at) VALUES (?, ?, 'agent', 'A reason.', '{}', '[]', '', ?)`, lead, verdict, store.Ms(at))
}

func TestNeedsListsUnsureLeads(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Web clients, Austin"), f.create("Clients for the pet clinic")
	found := func(id, name string) int64 {
		lead := f.lead(id, name)
		f.exec(id, `UPDATE leads SET stage = 'found' WHERE id = ?`, lead)
		return lead
	}
	// None of these waits on the owner: decided since, moved on by hand, or verified.
	decided := found(a.ID, "Mesa Verde Landscaping")
	f.verdictOf(a.ID, decided, "unsure", t0.Add(-3*time.Hour))
	f.verdictOf(a.ID, decided, "verified", t0.Add(-time.Hour))
	f.verdictOf(a.ID, f.lead(a.ID, "Brightside Physio"), "unsure", t0.Add(-time.Hour))
	f.verdictOf(b.ID, found(b.ID, "Paws and Claws"), "verified", t0.Add(-time.Hour))
	if body := strings.TrimSpace(f.do(http.MethodGet, "/api/needs", "").Body.String()); body != `{"needs":[]}` {
		t.Fatalf("with no lead to check GET /api/needs = %s, want {\"needs\":[]}", body)
	}

	lakeside, harbour := found(a.ID, "Lakeside Bakery"), found(a.ID, "Harbour Dental")
	f.verdictOf(a.ID, lakeside, "unsure", t0.Add(-time.Hour))
	f.verdictOf(a.ID, harbour, "unsure", t0.Add(-2*time.Hour))

	var got struct {
		Needs []needJSON `json:"needs"`
	}
	f.getJSON("/api/needs", &got)
	if len(got.Needs) != 1 {
		t.Fatalf("GET /api/needs = %+v, want one item", got.Needs)
	}
	n, lead := got.Needs[0], func(id int64) string { return fmt.Sprintf("/agents/%s/leads/%d", a.ID, id) }
	if n.What != "2 leads to check" || n.Count != 2 || n.AgentID != a.ID || n.Where != "Web clients, Austin" ||
		n.Href != lead(harbour) {
		t.Errorf("need = %+v, want 2 leads to check in agent A, opening the oldest", n)
	}
	want := []needLead{{Name: "Harbour Dental", Href: lead(harbour)}, {Name: "Lakeside Bakery", Href: lead(lakeside)}}
	if !slices.Equal(n.Leads, want) {
		t.Errorf("leads = %+v, want a link to each, oldest verdict first: %+v", n.Leads, want)
	}
}
