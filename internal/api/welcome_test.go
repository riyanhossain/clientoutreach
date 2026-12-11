package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

// doneSteps is the numbers of v's steps shown as done.
func doneSteps(v welcomeView) []int {
	var done []int
	for _, s := range v.Steps {
		if s.Done {
			done = append(done, s.N)
		}
	}
	return done
}

func TestWelcomeStepsAsToday(t *testing.T) {
	f := newWelcomeFixture(t)

	first := f.welcome("/api/welcome/0")
	if first.Title != "Set up your first agent" || first.Step != 1 || first.Back != 0 || first.Next != 2 ||
		first.Agent != nil || len(doneSteps(first)) != 0 {
		t.Errorf("a fresh install opens on %+v, want step 1 of the first agent with nothing done", first)
	}
	if len(first.Steps) != 5 || first.Steps[0].Title != "The rules every agent follows" || !first.Steps[0].Now {
		t.Errorf("steps = %+v", first.Steps)
	}
	if len(first.Rules) != 4 || first.Rules[1] != "Anyone who says stop is never contacted again, by any agent." {
		t.Errorf("rules = %q", first.Rules)
	}
	if v := f.welcome("/api/welcome/4"); v.Step != 2 {
		t.Errorf("step 4 with no agent answers step %d, want the job first", v.Step)
	}
	jobStep := f.welcome("/api/welcome/2")
	if len(jobStep.Goals) != 3 || len(jobStep.Countries) == 0 || !slices.ContainsFunc(jobStep.Countries,
		func(c welcomeCountry) bool { return c.Code == "US" && c.Chosen }) {
		t.Errorf("the job step offers goals %+v and countries %+v", jobStep.Goals, jobStep.Countries)
	}

	id := f.createJob(job("Web clients, Austin"))
	v := f.welcome("/api/welcome/0?agent=" + id)
	if v.Step != 3 || v.Back != 1 || v.Next != 4 || !slices.Equal(doneSteps(v), []int{1, 2}) {
		t.Errorf("a new agent opens on step %d (back %d, next %d, done %v), want 3, 1, 4 and 1-2 done",
			v.Step, v.Back, v.Next, doneSteps(v))
	}
	if v.Agent == nil || v.Agent.ID != id || v.Agent.BudgetMicros != 2_500_000 || v.Title != "Set up your first agent" {
		t.Errorf("agent = %+v, title %q", v.Agent, v.Title)
	}
	if v := f.welcome("/api/welcome/2?agent=" + id); v.Step != 3 {
		t.Errorf("the job step of a created agent answers step %d, want 3", v.Step)
	}
	if v := f.welcome("/api/welcome/1?agent=" + id); v.Next != 3 {
		t.Errorf("the rules lead to step %d, want 3: the job is done", v.Next)
	}
	if v := f.welcome("/api/welcome/5?agent=" + id); v.Next != 0 || v.Back != 4 {
		t.Errorf("the last step answers back %d, next %d, want 4 and none", v.Back, v.Next)
	}
	if v := f.welcome("/api/welcome/2"); v.Title != "Add an agent" {
		t.Errorf("a second agent's job step is titled %q", v.Title)
	}
	second := f.createJob(job("Clinics, Leeds"))
	if v := f.welcome("/api/welcome/3?agent=" + second); v.Title != "Set up Clinics, Leeds" {
		t.Errorf("a second agent's setup is titled %q", v.Title)
	}
	if rec := f.do(http.MethodGet, "/api/welcome/3?agent=ag_bbbbbbbbbbbb", ""); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown agent answers %d, want 404", rec.Code)
	}
	for _, step := range []string{"1", "3", "4", "5"} {
		if rec := f.send(http.MethodPost, "/api/welcome/"+step, map[string]any{}); rec.Code != http.StatusNotFound {
			t.Errorf("POST step %s = %d, want 404", step, rec.Code)
		}
	}
}

func TestStartingPointFillsTheBrief(t *testing.T) {
	f := newWelcomeFixture(t)
	var starts struct{ Starts []startJSON }
	f.getJSON("/api/starts", &starts)
	if len(starts.Starts) != 6 || starts.Starts[0].ID != "freelancer" || starts.Starts[0].Goal != "book_calls" ||
		starts.Starts[0].BudgetMicros != 1_000_000 || starts.Starts[0].Questions[1] != "Who hires you" {
		t.Fatalf("starts = %+v", starts.Starts)
	}

	id := f.createJob(job("Web clients, Austin"))

	var brief briefView
	f.getJSON("/api/agents/"+id+"/brief", &brief)
	want := "What you do: Brand identities for clinics.\n\nWho hires you: Clinic owners.\n\nWhere they are: Austin, Texas."
	if brief.Brief != want || brief.StartHint != starts.Starts[0].Hint {
		t.Errorf("brief = %q, hint %q; want %q and the freelancer's hint", brief.Brief, brief.StartHint, want)
	}
	if !strings.Contains(brief.SpeaksAs, "Sam Example") || brief.BookingURL != "https://example.com/book" {
		t.Errorf("speaks as %q, booking %q", brief.SpeaksAs, brief.BookingURL)
	}
	goal, err := f.svc(id).Settings.BotGoal(t.Context())
	if err != nil || goal != "book_calls" {
		t.Errorf("bot_goal = %q, %v", goal, err)
	}
}

func TestSkippedStepIsOfferedAgain(t *testing.T) {
	f := newWelcomeFixture(t)
	id := f.createJob(job("Web clients, Austin"))
	agent := "/api/agents/" + id
	if rec := f.send(http.MethodPatch, agent+"/settings", map[string]any{
		"llm_models": map[string]string{"score": "example/small", "draft": "example/large"}}); rec.Code != http.StatusOK {
		t.Fatalf("choosing the models = %d %s", rec.Code, rec.Body)
	}
	var res testResult
	rec := f.send(http.MethodPost, agent+"/connections/model", modelBody(f.provider, knownKey))
	if apitest.JSON(t, rec, &res); !res.OK {
		t.Fatalf("connecting the model: %s", rec.Body)
	}

	// The owner skipped the mailbox step and went on to the strategy.
	last := f.welcome("/api/welcome/5?agent=" + id)
	if last.Agent == nil || !last.Agent.HasModel || last.Agent.HasSender {
		t.Errorf("the last step says the agent is %+v, want a model and no sender", last.Agent)
	}
	if !slices.Equal(doneSteps(last), []int{1, 2, 3}) {
		t.Errorf("done = %v, want 1-3: the skipped mailbox is not done", doneSteps(last))
	}
	if again := f.welcome("/api/welcome/0?agent=" + id); again.Step != 4 || again.Next != 5 {
		t.Errorf("coming back opens step %d (skip to %d), want the skipped step 4 again", again.Step, again.Next)
	}
}

func TestWelcomeKeepsAgentsApart(t *testing.T) {
	f := newWelcomeFixture(t)
	a, b := f.createJob(job("Web clients, Austin")), f.createJob(job("Clinics, Leeds"))

	apitest.CrossAgent(t, f.h, "/api/welcome/3?agent={id}", a, b, "Web clients, Austin")
	apitest.CrossAgent(t, f.h, "/api/welcome/5?agent={id}", a, b, `"id":"`+a+`"`)
}
