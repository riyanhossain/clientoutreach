// Package sampler reads every labelled container's resource use every 15
// seconds, stores it in fleet.db for the history, and keeps the newest reading
// in memory so the fleet screen never queries the database for "now".
package sampler

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
)

const (
	interval   = 15 * time.Second
	keep       = 7 * 24 * time.Hour
	pruneEvery = time.Hour
	logEvery   = time.Minute
)

// Sampler reads container stats and stores them.
type Sampler struct {
	store  *fleet.Store
	docker *docker.Client
	clock  clock.Clock

	mu     sync.Mutex
	latest map[string]fleet.Sample

	// Touched only by the goroutine running rounds.
	prunedAt time.Time
	loggedAt map[string]time.Time
}

// New returns a sampler that stores readings from dc in st, timed by c.
func New(st *fleet.Store, dc *docker.Client, c clock.Clock) *Sampler {
	return &Sampler{
		store:    st,
		docker:   dc,
		clock:    c,
		latest:   map[string]fleet.Sample{},
		loggedAt: map[string]time.Time{},
	}
}

// Run takes a reading now and every 15 seconds until ctx is cancelled. A
// failure is logged and never stops the loop.
func (s *Sampler) Run(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		s.round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Latest returns the newest reading of each container read since start. A
// container whose latest reading failed keeps its previous one.
func (s *Sampler) Latest() map[string]fleet.Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.latest)
}

// RunOnce takes one reading, as Run does every 15 seconds, so a test can
// drive the sampler without waiting for its ticker.
func (s *Sampler) RunOnce(ctx context.Context) { s.round(ctx) }

// round lists the containers, reads each running one, stores the readings,
// and prunes old samples once an hour.
func (s *Sampler) round(ctx context.Context) {
	now := s.clock.Now()
	containers, err := s.docker.List(ctx)
	if err != nil {
		s.logFailure(ctx, now, "", err)
	}
	var samples []fleet.Sample
	for _, ct := range containers {
		if ct.State != "running" {
			continue
		}
		st, err := s.docker.Stats(ctx, ct.Name)
		if err != nil {
			s.logFailure(ctx, now, ct.Name, err)
			continue
		}
		samples = append(samples, fleet.Sample{
			At: now, Container: ct.Name, CPUMilli: st.CPUMilli,
			MemBytes: st.MemBytes, RxBytes: st.RxBytes, TxBytes: st.TxBytes,
		})
	}
	if len(samples) > 0 {
		if err := s.store.AddSamples(ctx, samples); err != nil {
			slog.ErrorContext(ctx, "storing container samples", "err", err)
		}
		s.mu.Lock()
		for _, sm := range samples {
			s.latest[sm.Container] = sm
		}
		s.mu.Unlock()
	}
	if s.prunedAt.IsZero() || now.Sub(s.prunedAt) >= pruneEvery {
		s.prunedAt = now
		if _, err := s.store.PruneSamples(ctx, now.Add(-keep)); err != nil {
			slog.ErrorContext(ctx, "pruning container samples", "err", err)
		}
	}
}

// logFailure logs a failed reading at most once a minute per container; an
// empty container is the list itself.
func (s *Sampler) logFailure(ctx context.Context, now time.Time, container string, err error) {
	if last, ok := s.loggedAt[container]; ok && now.Sub(last) < logEvery {
		return
	}
	s.loggedAt[container] = now
	if container == "" {
		slog.WarnContext(ctx, "listing containers", "err", err)
		return
	}
	slog.WarnContext(ctx, "reading container stats", "container", container, "err", err)
}
