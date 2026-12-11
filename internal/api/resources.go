package api

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

const resourceFresh = 5 * time.Minute

func (s *server) resources(w http.ResponseWriter, r *http.Request) {
	now := s.Clock.Now()
	window := r.URL.Query().Get("window")
	duration := 24 * time.Hour
	buckets := 24
	if window == "7d" {
		duration = 7 * 24 * time.Hour
		buckets = 42
	} else {
		window = "24h"
	}
	since := now.Add(-duration)
	containers, err := s.resourceContainers(r, now, since, duration, buckets)
	if err != nil {
		internalError(w, r, err)
		return
	}
	agents, err := s.resourceAgents(r, now)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resourcesJSON{
		Window: window, Since: since, UpdatedAt: now, Containers: containers, Agents: agents,
	})
}

func (s *server) resourceContainers(r *http.Request, now, since time.Time, duration time.Duration, buckets int) ([]resourceContainerJSON, error) {
	states := map[string]string{}
	names := []string{"outreach"}
	for slot := 1; slot <= 5; slot++ {
		names = append(names, "browser-"+strconv.Itoa(slot))
	}
	if s.Publishing != nil && s.Publishing.Publisher() != nil {
		state, err := s.Publishing.Publisher().State(r.Context())
		if err != nil {
			return nil, fmt.Errorf("reading publishing containers: %w", err)
		}
		for _, container := range state.Containers {
			if !slices.Contains(names, container.Name) {
				names = append(names, container.Name)
			}
			states[container.Name] = container.State
		}
	}
	containers := make([]resourceContainerJSON, 0, len(names))
	for _, name := range names {
		samples, err := s.Registry.Samples(r.Context(), name, since)
		if err != nil {
			return nil, fmt.Errorf("reading resources for %s: %w", name, err)
		}
		containers = append(containers, resourceContainerJSON{
			Container: name, Name: resourceContainerName(name), State: states[name],
			Samples: sampleBuckets(samples, since, duration, buckets),
			Current: currentSample(samples, now.Add(-resourceFresh)),
		})
	}
	return containers, nil
}

func (s *server) resourceAgents(r *http.Request, now time.Time) ([]resourceAgentJSON, error) {
	agents, err := s.Registry.ListAgents(r.Context())
	if err != nil {
		return nil, err
	}
	out := make([]resourceAgentJSON, 0, len(agents))
	for _, agent := range agents {
		row := resourceAgentJSON{ID: agent.ID, Name: agent.Name, State: "stopped"}
		inst, ok := s.Agents.Agent(agent.ID)
		if ok {
			row.State = agent.State
			services := inst.Services()
			summary, err := services.Summary.Now(r.Context())
			if err != nil {
				return nil, fmt.Errorf("reading resources for agent %s: %w", agent.ID, err)
			}
			row.SpendMicros = summary.CostTodayMicros
			row.TokensIn, row.TokensOut = summary.TokensToday.In, summary.TokensToday.Out
			stats, err := services.Jobs.Stats(r.Context())
			if err != nil {
				return nil, fmt.Errorf("reading jobs for agent %s: %w", agent.ID, err)
			}
			row.JobsRun = jobsRun(stats.ByStatus)
		}
		out = append(out, row)
	}
	return out, nil
}

func jobsRun(byStatus map[string]int) int {
	return byStatus["running"] + byStatus["done"] + byStatus["failed"] + byStatus["dead"]
}

func resourceContainerName(name string) string {
	if name == "outreach" {
		return "Outreach service"
	}
	if strings.HasPrefix(name, "browser-") {
		return "Browser " + strings.TrimPrefix(name, "browser-")
	}
	return strings.ReplaceAll(name, "-", " ")
}

func sampleBuckets(samples []fleet.Sample, since time.Time, duration time.Duration, buckets int) []resourceSampleJSON {
	byBucket := make([]*fleet.Sample, buckets)
	for _, sample := range samples {
		index := min(int(sample.At.Sub(since)*time.Duration(buckets)/duration), buckets-1)
		if index >= 0 {
			copy := sample
			byBucket[index] = &copy
		}
	}
	out := make([]resourceSampleJSON, 0, buckets)
	for _, sample := range byBucket {
		if sample == nil {
			continue
		}
		out = append(out, resourceSampleJSON{
			At: sample.At, CPUMilli: sample.CPUMilli, MemBytes: sample.MemBytes,
			RxBytes: sample.RxBytes, TxBytes: sample.TxBytes,
		})
	}
	return out
}

func currentSample(samples []fleet.Sample, freshAfter time.Time) *resourceSampleJSON {
	for i := len(samples) - 1; i >= 0; i-- {
		if !samples[i].At.Before(freshAfter) {
			return &resourceSampleJSON{
				At: samples[i].At, CPUMilli: samples[i].CPUMilli, MemBytes: samples[i].MemBytes,
				RxBytes: samples[i].RxBytes, TxBytes: samples[i].TxBytes,
			}
		}
	}
	return nil
}
