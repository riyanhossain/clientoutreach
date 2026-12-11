package api

import (
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

type agentList struct {
	Agents []agentJSON `json:"agents"`
}

func TestCreateAgentReturnsANewID(t *testing.T) {
	f := newFixture(t)
	wellFormed := regexp.MustCompile(`^ag_[a-z2-7]{12}$`)
	var ids []string
	for _, body := range []string{`{"name":"Web clients, Austin","goal":"book_calls"}`, `{"name":"Web clients, Austin","goal":"get_signups"}`} {
		rec := f.do(http.MethodPost, "/api/agents", body)
		var a agentJSON
		apitest.JSON(t, rec, &a)
		if rec.Code != http.StatusCreated || !wellFormed.MatchString(a.ID) || a.Name != "Web clients, Austin" || a.State != "running" {
			t.Fatalf("POST /api/agents = %d %+v, want 201 and a running agent with a new ID", rec.Code, a)
		}
		if _, ok := f.host.Agent(a.ID); !ok {
			t.Errorf("agent %s was created but does not run", a.ID)
		}
		ids = append(ids, a.ID)
	}
	if ids[0] == ids[1] {
		t.Errorf("two agents share the ID %s", ids[0])
	}
	var list agentList
	f.getJSON("/api/agents", &list)
	if len(list.Agents) != 2 || list.Agents[0].ID != ids[0] || list.Agents[1].ID != ids[1] {
		t.Errorf("GET /api/agents = %+v, want both agents, oldest first", list.Agents)
	}
}

func TestCreateAgentNeedsANameAndAGoal(t *testing.T) {
	f := newFixture(t)
	rec := f.do(http.MethodPost, "/api/agents", `{"name":"  ","goal":"sell_boats"}`)
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusUnprocessableEntity || body.Error.Fields["name"] == "" || body.Error.Fields["goal"] == "" {
		t.Errorf("POST /api/agents without a name or goal = %d %+v, want 422 naming both", rec.Code, body.Error)
	}
	if agents, _ := f.reg.ListAgents(t.Context()); len(agents) != 0 {
		t.Errorf("a refused agent was created: %+v", agents)
	}
}

func TestRenameAgentChangesTheName(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")

	rec := f.do(http.MethodPatch, "/api/agents/"+a.ID, `{"name":"Web clients, Dallas"}`)
	var got agentJSON
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.Name != "Web clients, Dallas" {
		t.Errorf("PATCH = %d %+v, want 200 and the new name", rec.Code, got)
	}
	if rec := f.do(http.MethodPatch, "/api/agents/"+a.ID, `{"name":""}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("PATCH with no name = %d, want 422", rec.Code)
	}
	if rec := f.do(http.MethodPatch, "/api/agents/ag_7k2m9x4qpz3c", `{"name":"Somebody"}`); rec.Code != http.StatusNotFound {
		t.Errorf("PATCH an unknown agent = %d, want 404", rec.Code)
	}
}

func TestDeleteNeedsTheExactName(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	dir := f.dir + "/agents/" + a.ID

	for _, typed := range []string{"web clients, austin", "Web clients", ""} {
		rec := f.do(http.MethodDelete, "/api/agents/"+a.ID, `{"confirm_name":"`+typed+`"}`)
		var body errorBody
		apitest.JSON(t, rec, &body)
		if rec.Code != http.StatusUnprocessableEntity || body.Error.Fields["confirm_name"] == "" {
			t.Errorf("DELETE with %q typed = %d %+v, want 422 on confirm_name", typed, rec.Code, body.Error)
		}
	}
	if _, ok := f.host.Agent(a.ID); !ok {
		t.Fatal("a refused delete stopped the agent")
	}

	if rec := f.do(http.MethodDelete, "/api/agents/"+a.ID, `{"confirm_name":"Web clients, Austin"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE with the exact name = %d %s, want 204", rec.Code, rec.Body)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the agent's data directory is still there: %v", err)
	}
	var list agentList
	if f.getJSON("/api/agents", &list); len(list.Agents) != 0 {
		t.Errorf("GET /api/agents after delete = %+v, want none", list.Agents)
	}
	if rec := f.do(http.MethodDelete, "/api/agents/"+a.ID, `{"confirm_name":"Web clients, Austin"}`); rec.Code != http.StatusNotFound {
		t.Errorf("DELETE a deleted agent = %d, want 404", rec.Code)
	}
}

func TestPauseKeepsTheAgentReadable(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	f.flight(a.ID, "Harbour Dental Studio")

	rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/pause", "")
	var got agentJSON
	apitest.JSON(t, rec, &got)
	if rec.Code != http.StatusOK || got.State != "paused" {
		t.Fatalf("POST pause = %d %+v, want 200 and paused", rec.Code, got)
	}
	var v agentOverviewJSON
	f.getJSON("/api/agents/"+a.ID+"/overview", &v)
	if len(v.Flights) != 1 || v.Flights[0].Name != "Harbour Dental Studio" {
		t.Errorf("a paused agent's overview shows flights %+v, want its sequence", v.Flights)
	}
	var o overviewJSON
	if f.getJSON("/api/overview", &o); o.Agents[0].State != "paused" {
		t.Errorf("the Overview shows the paused agent as %q", o.Agents[0].State)
	}

	rec = f.do(http.MethodPost, "/api/agents/"+a.ID+"/resume", "")
	if apitest.JSON(t, rec, &got); rec.Code != http.StatusOK || got.State != "running" {
		t.Errorf("POST resume = %d %+v, want 200 and running", rec.Code, got)
	}
}

func TestPauseTouchesOnlyThatAgent(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Agent A"), f.create("Agent B")
	if rec := f.do(http.MethodPost, "/api/agents/"+b.ID+"/pause", ""); rec.Code != http.StatusOK {
		t.Fatalf("POST pause = %d %s", rec.Code, rec.Body)
	}
	paused, err := f.svc(a.ID).Settings.Paused(t.Context())
	if err != nil || paused {
		t.Errorf("pausing agent B paused agent A: %v %v", paused, err)
	}
	if rec := f.do(http.MethodPost, "/api/agents/ag_7k2m9x4qpz3c/pause", ""); rec.Code != http.StatusNotFound {
		t.Errorf("pausing an unknown agent = %d, want 404", rec.Code)
	}
}

func TestPauseAllPausesEveryAgent(t *testing.T) {
	f := newFixture(t)
	f.create("Agent A")
	f.create("Agent B")

	for _, step := range []struct{ path, want string }{{"/api/pause-all", "paused"}, {"/api/resume-all", "running"}} {
		path, want := step.path, step.want
		rec := f.do(http.MethodPost, path, "")
		var list agentList
		apitest.JSON(t, rec, &list)
		if rec.Code != http.StatusOK || len(list.Agents) != 2 {
			t.Fatalf("POST %s = %d %s", path, rec.Code, rec.Body)
		}
		for _, a := range list.Agents {
			paused, err := f.svc(a.ID).Settings.Paused(t.Context())
			if a.State != want || err != nil || paused != (want == "paused") {
				t.Errorf("after %s agent %s is %q (pause switch %v, %v), want %s", path, a.Name, a.State, paused, err, want)
			}
		}
	}
}
