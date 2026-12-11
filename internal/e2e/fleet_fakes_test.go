package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// engine plays the Docker Engine API for the containers it is told of, each
// labelled with its outreach.role, without which the fleet controls none.
type engine struct {
	mu     sync.Mutex
	states map[string]string
	calls  []string // "start browser-1", in order
}

func newEngine() *engine { return &engine{states: map[string]string{"fleet": "running"}} }

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", e.list)
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"State": {"StartedAt": "2026-11-16T06:00:00Z"}}`)
	})
	mux.HandleFunc("POST /v1.44/containers/{name}/{action}", e.control)
	mux.ServeHTTP(w, r)
}

func (e *engine) list(w http.ResponseWriter, _ *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	type container struct {
		Names  []string
		State  string
		Labels map[string]string
	}
	var out []container
	for name, state := range e.states {
		labels := map[string]string{"outreach.role": "fleet"}
		if env, ok := strings.CutPrefix(name, "browser-"); ok {
			labels = map[string]string{"outreach.role": "env", "outreach.env": env}
		}
		out = append(out, container{Names: []string{"/" + name}, State: state, Labels: labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Names[0] < out[j].Names[0] })
	_ = json.NewEncoder(w).Encode(out)
}

func (e *engine) control(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, action+" "+name)
	switch action {
	case "start", "restart":
		e.states[name] = "running"
	case "stop":
		e.states[name] = "exited"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *engine) set(name, state string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.states[name] = state
}

// errDown is every answer of a registry that is down.
var errDown = errors.New("the registry is down")

// registry is the fleet's store as agents reach it, with two things added for
// the suite: a switch that stops it answering, and the log of every check it
// answered.
type registry struct {
	store *fleet.Store

	mu      sync.Mutex
	down    bool
	answers []checkAnswer
}

// checkAnswer is one answered check.
type checkAnswer struct {
	AgentID, To string
	Allowed     bool
	Reason      string
}

func (r *registry) setDown(down bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.down = down
}

func (r *registry) checks() []checkAnswer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]checkAnswer(nil), r.answers...)
}

func (r *registry) err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.down {
		return errDown
	}
	return nil
}

func (r *registry) Check(ctx context.Context, req fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	if err := r.err(); err != nil {
		return fleetclient.CheckResult{}, err
	}
	res, err := r.store.Check(ctx, req)
	if err == nil {
		r.mu.Lock()
		r.answers = append(r.answers, checkAnswer{AgentID: req.AgentID, To: req.To, Allowed: res.Allowed, Reason: res.Reason})
		r.mu.Unlock()
	}
	return res, err
}

func (r *registry) Suppress(ctx context.Context, s fleetclient.Suppression) (bool, error) {
	if err := r.err(); err != nil {
		return false, err
	}
	return r.store.Suppress(ctx, s)
}

func (r *registry) Claim(ctx context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error) {
	if err := r.err(); err != nil {
		return fleetclient.CheckResult{}, err
	}
	return r.store.Claim(ctx, c)
}

func (r *registry) PauseServer(ctx context.Context, p fleetclient.ServerPause) error {
	if err := r.err(); err != nil {
		return err
	}
	return r.store.PauseServer(ctx, p)
}

func (r *registry) ResumeServer(ctx context.Context, p fleetclient.ServerPause) error {
	if err := r.err(); err != nil {
		return err
	}
	return r.store.ResumeServer(ctx, p)
}

// serveModel is a model provider speaking the chat-completions interface.
// It answers each of botModels' tasks as the version 1 suite's fakes do,
// anything else (a connection test) with "OK", and reports a small usage
// and cost, so every bot has tokens and spend to show.
func serveModel(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+modelKey {
		http.Error(w, `{"error": {"message": "unknown key"}}`, http.StatusUnauthorized)
		return
	}
	var req struct{ Model string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": {"message": "bad request"}}`, http.StatusBadRequest)
		return
	}
	text := map[string]string{"example/score": scoreReply, "example/draft": draftReply,
		"example/classify": interestedReply, "example/reply": replyDraft, "example/review": verifyReply}[req.Model]
	if text == "" {
		text = "OK"
	}
	reply := map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}},
		"usage": map[string]any{"prompt_tokens": 40, "completion_tokens": 10, "cost": 0.01}}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}
