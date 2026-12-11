package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

// Browsers is the browser environments service; *fleetapp.App satisfies it
// (architecture-fleet §16).
type Browsers interface {
	Environments(ctx context.Context) ([]fleetapp.EnvironmentState, error)
	CreateEnvironment(ctx context.Context, name string) (fleet.Environment, error)
	ArchiveEnvironment(ctx context.Context, env int) error
	UseEnvironment(ctx context.Context, agentID string, env int) error
	Networks() []string
	AddAccount(ctx context.Context, env int, network string, termsAccepted bool) error
	CheckSignIn(ctx context.Context, env int, network string) (signedIn bool, err error)
	GoLive(ctx context.Context, env int, network string) error
	OpenView(ctx context.Context, env int) (release func(), err error)
}

const (
	maxEnvironments = 5
	// accountRampDays is the fleet's account ramp: full caps 14 days after
	// going live (fleet.AccountCap).
	accountRampDays = 14
)

// listEnvironments answers every active environment, in slot order, and
// which environment each agent uses.
func (s *server) listEnvironments(w http.ResponseWriter, r *http.Request) {
	envs, agents, err := s.loadEnvironments(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	now := s.Clock.Now()
	out := environmentsJSON{UpdatedAt: now, Max: maxEnvironments, Environments: []envJSON{}, Agents: []envUserJSON{}}
	for _, e := range envs {
		j, err := s.envOf(r.Context(), e, agents, now)
		if err != nil {
			internalError(w, r, err)
			return
		}
		out.Environments = append(out.Environments, j)
	}
	for _, a := range agents {
		out.Agents = append(out.Agents, envUserJSON{ID: a.ID, Name: a.Name, EnvSlot: a.EnvSlot})
	}
	writeJSON(w, http.StatusOK, out)
}

// getEnvironment answers one environment and the networks it can still add.
func (s *server) getEnvironment(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	envs, agents, err := s.loadEnvironments(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	for _, e := range envs {
		if e.Slot != slot {
			continue
		}
		now := s.Clock.Now()
		j, err := s.envOf(r.Context(), e, agents, now)
		if err != nil {
			internalError(w, r, err)
			return
		}
		out := envDetailJSON{UpdatedAt: now, Environment: j, AddNetworks: []networkJSON{}}
		for _, nw := range s.Browsers.Networks() {
			if !slices.ContainsFunc(e.Accounts, func(a fleet.Account) bool { return a.Network == nw }) {
				out.AddNetworks = append(out.AddNetworks, networkJSON{Name: nw, Label: networkLabel(nw)})
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	noSuchEnvironment(w)
}

// createEnvironment takes the lowest free place and starts its browser. A
// saved environment whose browser did not start is still created.
func (s *server) createEnvironment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		invalid(w, map[string]string{"name": "Give the environment a name."})
		return
	}
	envs, err := s.Registry.Environments(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	if len(envs) >= maxEnvironments {
		conflict(w, "full", "All 5 places are in use. Archive an unused environment first.")
		return
	}
	e, err := s.Browsers.CreateEnvironment(r.Context(), in.Name)
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, createdEnvJSON{Slot: e.Slot, Started: true})
	case e.Slot > 0:
		slog.ErrorContext(r.Context(), "starting a new environment's browser", "env", e.Slot, "err", err)
		writeJSON(w, http.StatusCreated, createdEnvJSON{Slot: e.Slot})
	case errors.Is(err, fleet.ErrInvalid):
		invalid(w, map[string]string{"name": "Choose a name that is not already used by another environment."})
	default:
		internalError(w, r, err)
	}
}

// archiveEnvironment stops an environment's browser and frees its place,
// refused while an agent uses it.
func (s *server) archiveEnvironment(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	err := s.Browsers.ArchiveEnvironment(r.Context(), slot)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, fleet.ErrInUse):
		conflict(w, "in_use", "An agent still uses this environment. Switch it to another browser or none first.")
	case errors.Is(err, fleet.ErrInvalid):
		noSuchEnvironment(w)
	default:
		internalError(w, r, err)
	}
}

// loadEnvironments reads the active environments and every agent.
func (s *server) loadEnvironments(ctx context.Context) ([]fleetapp.EnvironmentState, []fleet.Agent, error) {
	envs, err := s.Browsers.Environments(ctx)
	if err != nil {
		return nil, nil, err
	}
	agents, err := s.Registry.ListAgents(ctx)
	return envs, agents, err
}

// envOf is environment e as the screens show it: its latest reading and
// today's traffic while it runs, each agent's browser actions today, whose
// turn it is and its accounts.
func (s *server) envOf(ctx context.Context, e fleetapp.EnvironmentState, agents []fleet.Agent, now time.Time) (envJSON, error) {
	j := envJSON{Slot: e.Slot, Name: e.Name, Running: e.Container == "running", Agents: []envAgentJSON{},
		Accounts: []envAccountJSON{}}
	if j.Running {
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		samples, err := s.Registry.Samples(ctx, e.Environment.Container, midnight)
		if err != nil {
			return envJSON{}, err
		}
		if n := len(samples); n > 0 {
			last := samples[n-1]
			j.Sample = &envSampleJSON{At: last.At, MemBytes: last.MemBytes, CPUMilli: last.CPUMilli}
			j.RxBytes, j.TxBytes = envTrafficToday(samples)
		}
	}
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	for _, id := range e.Agents {
		ja := envAgentJSON{ID: id, Name: names[id]}
		if inst, ok := s.Agents.Agent(id); ok {
			sum, err := inst.Services().Summary.Now(ctx)
			if err != nil {
				return envJSON{}, fmt.Errorf("reading agent %s's browser actions today: %w", id, err)
			}
			ja.Comments, ja.Connects, ja.Messages = sum.SocialToday.Comments, sum.SocialToday.Connects, sum.SocialToday.Messages
		}
		j.Agents = append(j.Agents, ja)
	}
	if e.Held {
		j.Turn = &envTurnJSON{Owner: e.Holder == "", AgentID: e.Holder, AgentName: names[e.Holder]}
	}
	for _, acc := range e.Accounts {
		j.Accounts = append(j.Accounts, envAccountOf(acc, now))
	}
	return j, nil
}

func envAccountOf(acc fleet.Account, now time.Time) envAccountJSON {
	caps := func(liveAt, at time.Time) envActionsJSON {
		return envActionsJSON{Comment: fleet.AccountCap(acc.Network, "comment", liveAt, at),
			Connect: fleet.AccountCap(acc.Network, "connect", liveAt, at),
			Message: fleet.AccountCap(acc.Network, "message", liveAt, at)}
	}
	j := envAccountJSON{Network: acc.Network, Label: networkLabel(acc.Network), State: acc.State,
		StopReason: acc.StopReason, TermsAcceptedAt: timeOrNil(acc.TermsAcceptedAt),
		SignedInAt: timeOrNil(acc.SignedInAt), LiveAt: timeOrNil(acc.LiveAt), StoppedAt: timeOrNil(acc.StoppedAt),
		RampDays: accountRampDays, FullCaps: caps(time.Time{}, time.Time{}.Add(accountRampDays*24*time.Hour)),
		ReadLimits: envReadsJSON{Search: fleet.ReadLimit(acc.Network, "search"), Inbox: fleet.ReadLimit(acc.Network, "inbox")}}
	if acc.State == "live" {
		j.Caps = caps(acc.LiveAt, now)
		j.RampDay = max(int(now.Sub(acc.LiveAt)/(24*time.Hour)), 0) + 1
	}
	return j
}

// envTrafficToday is the traffic between the first and the latest reading;
// the counters restart with the container, so a drop counts from zero.
func envTrafficToday(samples []fleet.Sample) (rx, tx int64) {
	first, last := samples[0], samples[len(samples)-1]
	rx, tx = last.RxBytes-first.RxBytes, last.TxBytes-first.TxBytes
	if rx < 0 || tx < 0 {
		rx, tx = last.RxBytes, last.TxBytes
	}
	return rx, tx
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// envSlot reads the route's {slot}, answering 404 unless it is 1 to 5.
func envSlot(w http.ResponseWriter, r *http.Request) (int, bool) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > maxEnvironments {
		noSuchEnvironment(w)
		return 0, false
	}
	return slot, true
}

func noSuchEnvironment(w http.ResponseWriter) {
	notFound(w, "no_such_environment", "There is no environment in this place.")
}
