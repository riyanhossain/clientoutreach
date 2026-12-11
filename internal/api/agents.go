package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// Lifecycle creates, pauses, resumes and deletes agents; host.Host
// satisfies it (architecture-web §6.3).
type Lifecycle interface {
	Create(ctx context.Context, name, goal string) (fleet.Agent, error)
	Pause(ctx context.Context, id string) error
	Resume(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
}

// goals are what an agent can work towards (architecture-fleet §4.1).
var goals = []string{"book_calls", "get_signups", "grow_audience"}

// agentJSON is an agent as the switcher and the Agents screen list it.
type agentJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Goal      string    `json:"goal"`
	State     string    `json:"state"` // "running" or "paused"
	CreatedAt time.Time `json:"created_at"`
}

func agentOf(a fleet.Agent) agentJSON {
	return agentJSON{ID: a.ID, Name: a.Name, Goal: a.Goal, State: a.State, CreatedAt: a.CreatedAt}
}

// listAgents answers every agent, oldest first.
func (s *server) listAgents(w http.ResponseWriter, r *http.Request) {
	agents, err := s.Registry.ListAgents(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	out := make([]agentJSON, len(agents))
	for i, a := range agents {
		out[i] = agentOf(a)
	}
	writeJSON(w, http.StatusOK, struct {
		Agents []agentJSON `json:"agents"`
	}{out})
}

// createAgent adds and starts an agent; the full first run is CO-168.
func (s *server) createAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Goal string `json:"goal"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	fields := map[string]string{}
	if in.Name == "" {
		fields["name"] = "Say what this agent is for."
	}
	if !slices.Contains(goals, in.Goal) {
		fields["goal"] = "Choose book calls, get signups or grow an audience."
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	a, err := s.Host.Create(r.Context(), in.Name, in.Goal)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, agentOf(a))
}

// renameAgent changes an agent's name, which need not be unique.
func (s *server) renameAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	id := r.PathValue("id")
	if _, ok := s.findAgent(w, r, id); !ok {
		return
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		invalid(w, map[string]string{"name": "Say what this agent is for."})
		return
	}
	if err := s.Registry.RenameAgent(r.Context(), id, in.Name); err != nil {
		internalError(w, r, err)
		return
	}
	s.writeAgent(w, r, id)
}

// deleteAgent stops an agent and removes its data once the owner has typed
// its name exactly.
func (s *server) deleteAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ConfirmName string `json:"confirm_name"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	a, ok := s.findAgent(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	if in.ConfirmName != a.Name {
		invalid(w, map[string]string{"confirm_name": "Type the agent's name exactly as it is shown to delete it."})
		return
	}
	if err := s.Host.Delete(r.Context(), a.ID); err != nil {
		internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pauseAgent and resumeAgent flip one agent's pause switch: paused, it
// keeps running and reading replies but sends nothing new.
func (s *server) pauseAgent(w http.ResponseWriter, r *http.Request, _ *app.App, _ app.Services) {
	s.setPaused(w, r, s.Host.Pause)
}

func (s *server) resumeAgent(w http.ResponseWriter, r *http.Request, _ *app.App, _ app.Services) {
	s.setPaused(w, r, s.Host.Resume)
}

func (s *server) setPaused(w http.ResponseWriter, r *http.Request, act func(context.Context, string) error) {
	id := r.PathValue("id")
	if err := act(r.Context(), id); err != nil {
		internalError(w, r, err)
		return
	}
	s.writeAgent(w, r, id)
}

func (s *server) pauseAll(w http.ResponseWriter, r *http.Request) { s.setAllPaused(w, r, s.Host.Pause) }
func (s *server) resumeAll(w http.ResponseWriter, r *http.Request) {
	s.setAllPaused(w, r, s.Host.Resume)
}

// setAllPaused acts on every running agent, going on past one that fails,
// and answers the agents as they now stand. An agent that did not start
// has no switch to flip and is left out.
func (s *server) setAllPaused(w http.ResponseWriter, r *http.Request, act func(context.Context, string) error) {
	agents, err := s.Registry.ListAgents(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	var errs []error
	for _, a := range agents {
		if _, ok := s.Agents.Agent(a.ID); ok {
			errs = append(errs, act(r.Context(), a.ID))
		}
	}
	if err := errors.Join(errs...); err != nil {
		internalError(w, r, err)
		return
	}
	s.listAgents(w, r)
}

// findAgent reads the agent id from the registry, answering 404 when there
// is none.
func (s *server) findAgent(w http.ResponseWriter, r *http.Request, id string) (fleet.Agent, bool) {
	a, err := s.Registry.GetAgent(r.Context(), id)
	if errors.Is(err, fleet.ErrInvalid) {
		notFound(w, "no_such_agent", "There is no agent with this ID.")
		return fleet.Agent{}, false
	}
	if err != nil {
		internalError(w, r, err)
		return fleet.Agent{}, false
	}
	return a, true
}

func (s *server) writeAgent(w http.ResponseWriter, r *http.Request, id string) {
	if a, ok := s.findAgent(w, r, id); ok {
		writeJSON(w, http.StatusOK, agentOf(a))
	}
}
