package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	// needsOnOverview is how many needs-you items the Overview lists; the
	// rest are on Needs you.
	needsOnOverview = 5
	// chartDays is how many days the emails-sent chart spans, today last.
	chartDays = 14
	// serviceContainer is the one service's container, as the sampler names it.
	serviceContainer = "outreach"
	// sampleFresh is how old the service's latest sample may be and still show.
	sampleFresh = 5 * time.Minute
)

// agentNow is one agent from the registry with its own summary, read from
// its instance in-process. up is false for an agent that did not start.
type agentNow struct {
	agent fleet.Agent
	sum   fleetclient.Summary
	svc   app.Services
	up    bool
}

// agentsNow reads every agent, oldest first, each from its own instance.
// The registry gives names only; every count comes from the agent (R8-1).
func (s *server) agentsNow(ctx context.Context) ([]agentNow, error) {
	agents, err := s.Registry.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentNow, len(agents))
	for i, a := range agents {
		out[i].agent = a
		inst, ok := s.Agents.Agent(a.ID)
		if !ok {
			continue
		}
		out[i].up, out[i].svc = true, inst.Services()
		if out[i].sum, err = out[i].svc.Summary.Now(ctx); err != nil {
			return nil, fmt.Errorf("reading agent %s: %w", a.ID, err)
		}
	}
	return out, nil
}

// overview answers the install-wide Overview.
func (s *server) overview(w http.ResponseWriter, r *http.Request) {
	v, err := s.overviewOf(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) overviewOf(ctx context.Context) (overviewJSON, error) {
	now := s.Clock.Now()
	agents, err := s.agentsNow(ctx)
	if err != nil {
		return overviewJSON{}, err
	}
	needs, err := s.needsOf(ctx, agents)
	if err != nil {
		return overviewJSON{}, err
	}
	v := overviewJSON{UpdatedAt: now, Agents: []agentRowJSON{}, Needs: needs[:min(len(needs), needsOnOverview)],
		NeedsTotal: len(needs), SentPerDay: make([]dayJSON, chartDays)}
	for i := range v.SentPerDay {
		v.SentPerDay[i].Day = now.AddDate(0, 0, i-chartDays+1).Format(time.DateOnly)
	}
	for _, n := range needs {
		v.Totals.NeedsYou += n.Count
	}
	for _, a := range agents {
		row := rowOf(a, needs)
		v.Agents = append(v.Agents, row)
		t := &v.Totals
		t.EmailsSent, t.EmailCap, t.Replies, t.Positive = t.EmailsSent+row.EmailsSent, t.EmailCap+row.EmailCap,
			t.Replies+row.Replies, t.Positive+row.Positive
		t.SpendMicros, t.BudgetMicros = t.SpendMicros+row.SpendMicros, t.BudgetMicros+row.BudgetMicros
		if !a.up {
			continue
		}
		days, err := sentPerDay(ctx, a.svc, now)
		if err != nil {
			return overviewJSON{}, fmt.Errorf("reading agent %s: %w", a.agent.ID, err)
		}
		for i, n := range days {
			v.SentPerDay[i].Emails += n
		}
	}
	samples, err := s.Registry.Samples(ctx, serviceContainer, now.Add(-sampleFresh))
	if err != nil {
		return overviewJSON{}, err
	}
	if len(samples) > 0 {
		last := samples[len(samples)-1]
		v.Service = &serviceJSON{At: last.At, MemBytes: last.MemBytes, CPUMilli: last.CPUMilli}
	}
	return v, nil
}

// rowOf is one agent's row: its figures today, and the needs-you items it
// owns added up.
func rowOf(a agentNow, needs []needJSON) agentRowJSON {
	row := agentRowJSON{ID: a.agent.ID, Name: a.agent.Name, Goal: a.agent.Goal, State: "stopped"}
	for _, n := range needs {
		if n.AgentID == row.ID {
			row.NeedsYou += n.Count
		}
	}
	if !a.up {
		return row
	}
	s := a.sum
	switch {
	case s.State == "paused":
		row.State = "paused"
	case !s.Strategy.Approved:
		row.State = "planning"
	default:
		row.State = "running"
	}
	row.EmailsSent, row.EmailCap, row.LeadsReady = s.Today.EmailsSent, s.Today.EmailCapacity, s.LeadSupply.QualifiedWaiting
	row.Replies, row.Positive = s.Today.Replies, s.Today.Positive
	row.SpendMicros, row.BudgetMicros = s.CostTodayMicros, s.BudgetMicros
	return row
}

// sentPerDay counts the agent's confirmed emails on each of the last
// chartDays days of its owner's day, today last, as its summary counts
// today's.
func sentPerDay(ctx context.Context, svc app.Services, now time.Time) ([]int, error) {
	wh, err := svc.Settings.WorkingHours(ctx)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return nil, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	y, m, d := now.In(loc).Date()
	first := time.Date(y, m, d-chartDays+1, 0, 0, 0, 0, loc)
	rows, err := svc.DB.QueryContext(ctx, `SELECT confirmed_at FROM send_ledger
		WHERE channel = 'email' AND confirmed_at >= ?`, store.Ms(first))
	if err != nil {
		return nil, fmt.Errorf("counting emails sent per day: %w", err)
	}
	defer rows.Close()
	out := make([]int, chartDays)
	for rows.Next() {
		var at int64
		if err := rows.Scan(&at); err != nil {
			return nil, fmt.Errorf("counting emails sent per day: %w", err)
		}
		t := store.FromMs(at)
		for i := chartDays - 1; i >= 0; i-- {
			if !t.Before(first.AddDate(0, 0, i)) {
				out[i]++
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting emails sent per day: %w", err)
	}
	return out, nil
}
