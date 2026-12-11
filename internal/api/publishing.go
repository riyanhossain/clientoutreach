package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

// Publishing is the install-wide publishing controller (architecture-fleet §15.6).
type Publishing interface {
	Publisher() *publish.Service
}

func (s *server) getPublishing(w http.ResponseWriter, r *http.Request) {
	publisher, ok := s.publisher(w, r)
	if !ok {
		return
	}
	s.writePublishing(w, r, publisher)
}

func (s *server) publishingOn(w http.ResponseWriter, r *http.Request) {
	s.changePublishing(w, r, func(ctx context.Context, publisher *publish.Service) error {
		return publisher.On(ctx)
	})
}

func (s *server) publishingOff(w http.ResponseWriter, r *http.Request) {
	s.changePublishing(w, r, func(ctx context.Context, publisher *publish.Service) error {
		return publisher.Off(ctx)
	})
}

func (s *server) changePublishing(w http.ResponseWriter, r *http.Request, change func(context.Context, *publish.Service) error) {
	publisher, ok := s.publisher(w, r)
	if !ok {
		return
	}
	if err := change(r.Context(), publisher); err != nil {
		internalError(w, r, err)
		return
	}
	s.writePublishing(w, r, publisher)
}

func (s *server) setPublishingNetwork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Server       string `json:"server"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", "The body is not valid network settings.")
		return
	}
	network := strings.TrimSpace(r.PathValue("network"))
	if network != "mastodon" && network != "linkedin" {
		invalid(w, map[string]string{"network": "Choose Mastodon or LinkedIn."})
		return
	}
	publisher, ok := s.publisher(w, r)
	if !ok {
		return
	}
	err := publisher.SetNetwork(r.Context(), publish.Network{
		Name: network, Server: strings.TrimSpace(in.Server),
		ClientID: in.ClientID, ClientSecret: in.ClientSecret,
	})
	if err != nil {
		internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) publisher(w http.ResponseWriter, r *http.Request) (*publish.Service, bool) {
	if s.Publishing == nil || s.Publishing.Publisher() == nil {
		internalError(w, r, errors.New("publishing controller is unavailable"))
		return nil, false
	}
	return s.Publishing.Publisher(), true
}

func (s *server) writePublishing(w http.ResponseWriter, r *http.Request, publisher *publish.Service) {
	state, err := publisher.State(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	out := publishingJSON{Installed: state.Installed, On: state.On, Networks: []publishingNetworkJSON{}, Containers: []publishingContainerJSON{}}
	for _, network := range state.Networks {
		var setAt *time.Time
		if !network.SetAt.IsZero() {
			setAt = &network.SetAt
		}
		out.Networks = append(out.Networks, publishingNetworkJSON{
			Name: network.Name, Server: network.Server, Set: network.Set, SetAt: setAt,
		})
	}
	for _, container := range state.Containers {
		var current *resourceSampleJSON
		if container.State == "running" || container.State == "restarting" {
			samples, err := s.Registry.Samples(r.Context(), container.Name, s.Clock.Now().Add(-resourceFresh))
			if err != nil {
				internalError(w, r, err)
				return
			}
			current = currentSample(samples, s.Clock.Now().Add(-resourceFresh))
		}
		out.Containers = append(out.Containers, publishingContainerJSON{
			Name: container.Name, State: container.State,
			CPUMilli: currentCPU(current), MemBytes: currentMemory(current),
		})
	}
	agents, err := s.Registry.ListAgents(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	out.AgentCount = len(agents)
	for _, agent := range agents {
		inst, ok := s.Agents.Agent(agent.ID)
		if !ok {
			continue
		}
		networks, err := inst.Services().Settings.PublishNetworks(r.Context())
		if err != nil {
			internalError(w, r, err)
			return
		}
		if len(networks) > 0 {
			out.AgentsPublishing++
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func currentCPU(sample *resourceSampleJSON) int {
	if sample == nil {
		return 0
	}
	return sample.CPUMilli
}

func currentMemory(sample *resourceSampleJSON) int64 {
	if sample == nil {
		return 0
	}
	return sample.MemBytes
}
