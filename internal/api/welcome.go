package api

import (
	"net/http"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// The first run (PRD-v2 §12.2): the rules, the job, a model, a way to send,
// and what happens next. Which steps are done is read from the agent's
// summary (Summary.Setup), never kept here. Steps 3 and 4 post to the
// agent's settings and connections routes, so no key or password passes
// through this file.

const welcomeSteps = 5

func welcomeTitles() []string {
	return []string{"The rules every agent follows", "Describe the job", "Connect a model",
		"Connect a way to send", "Read the proposed strategy"}
}

func welcomeRules() []string {
	return []string{
		"Every email says who it is from and how to stop it.",
		"Anyone who says stop is never contacted again, by any agent.",
		"Daily caps and each country's rule are built in.",
		"Nothing is sent until you approve it.",
	}
}

// welcomeOf is step of the first run for agent a, nil before step 2 creates
// it; agents is how many the install has. A step out of range is the first
// one still to do. Steps 3 to 5 need an agent, and an agent's job is on its
// own screens, so those ask for step 2 instead.
func welcomeOf(step int, a *welcomeAgent, agents int) welcomeView {
	v := welcomeView{Title: "Set up your first agent", Agent: a, Rules: welcomeRules()}
	switch {
	case a == nil && agents > 0:
		v.Title = "Add an agent"
	case a != nil && agents > 1:
		v.Title = "Set up " + a.Name
	}
	if step < 1 || step > welcomeSteps {
		switch {
		case a == nil:
			step = 1
		case !a.HasModel:
			step = 3
		case !a.HasSender:
			step = 4
		default:
			step = 5
		}
	}
	switch {
	case a == nil && step > 2:
		step = 2
	case a != nil && step == 2:
		step = 3
	}
	v.Step = step
	done := []bool{a != nil, a != nil, a != nil && a.HasModel, a != nil && a.HasSender, false}
	for i, title := range welcomeTitles() {
		v.Steps = append(v.Steps, welcomeStep{N: i + 1, Title: title, Done: done[i], Now: i+1 == step})
	}
	v.Back, v.Next = step-1, step+1
	if a != nil && v.Back == 2 {
		v.Back = 1
	}
	if a != nil && v.Next == 2 {
		v.Next = 3
	}
	if v.Next > welcomeSteps {
		v.Next = 0
	}
	return v
}

// getWelcome answers one step of the first run, for the agent named by
// ?agent= or, without one, for the agent step 2 is about to create.
func (s *server) getWelcome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	step, _ := strconv.Atoi(r.PathValue("step")) // anything else is out of range: the first step to do
	agents, err := s.Registry.ListAgents(ctx)
	if err != nil {
		internalError(w, r, err)
		return
	}
	var a *welcomeAgent
	if id := r.URL.Query().Get("agent"); id != "" {
		inst, ok := s.Agents.Agent(id)
		if !ok {
			notFound(w, "no_such_agent", "There is no agent with this ID.")
			return
		}
		reg, ok := s.findAgent(w, r, id)
		if !ok {
			return
		}
		svc := inst.Services()
		sum, err := svc.Summary.Now(ctx)
		if err != nil {
			internalError(w, r, err)
			return
		}
		a = &welcomeAgent{ID: id, Name: reg.Name, HasModel: sum.Setup.Model, HasSender: sum.Setup.Sender}
		if a.BudgetMicros, err = svc.Settings.DailyBudgetMicros(ctx); err != nil {
			internalError(w, r, err)
			return
		}
	}
	v := welcomeOf(step, a, len(agents))
	v.Goals, v.ModelJobs, v.Ways = welcomeGoals(), welcomeModelJobs(), welcomeWays()
	for _, c := range settings.TargetCountries() {
		v.Countries = append(v.Countries, welcomeCountry{Code: c.Code, Name: c.Name, Chosen: c.Code == "US"})
	}
	writeJSON(w, http.StatusOK, v)
}

func welcomeGoals() []welcomeGoal {
	return []welcomeGoal{
		{"book_calls", "Book calls", "A lead agrees to talk. For finding clients."},
		{"get_signups", "Get signups", "A lead tries or buys the product. You mark who did."},
		{"grow_audience", "Grow audience", "Posts and replies only. No cold email."},
	}
}

// welcomeModelJobs are step 3's two models and the tasks each one does.
func welcomeModelJobs() []welcomeModelJob {
	return []welcomeModelJob{
		{"For sorting and scoring", "Sorts leads, classifies replies and picks quotes from a lead's site.",
			[]string{"score", "classify", "extract"}},
		{"For planning and writing", "Proposes strategies, writes emails and checks facts.",
			[]string{"draft", "reply", "review", "plan"}},
	}
}

// welcomeWays are step 4's ways to send. A mailbox on the owner's own
// server needs the mail server and its domain checks first, which live on
// Connections.
func welcomeWays() []welcomeWay {
	return []welcomeWay{
		{Way: "gmail", Title: "Gmail or Google Workspace",
			Note:  "Works in two minutes. About 20 to 30 new contacts a day; Google may suspend a mailbox used for more.",
			Needs: "Needs an app password"},
		{Way: "other", Title: "Another mailbox", Note: "Business email you already have elsewhere. The same daily cap applies.",
			Needs: "Needs its IMAP and SMTP details"},
		{Way: "own_server", Title: "Your own mail server", Note: "For volume: about 30 a day per mailbox, across many.",
			Needs: "Set up on Connections, from the mail server guide", OnConnections: true},
	}
}
