package jobs_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestRunStopsOnContextCancel(t *testing.T) {
	f := newFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	f.q.Register("source.osm.fetch", func(context.Context, json.RawMessage) error {
		close(started)
		<-release
		return nil
	})
	id := f.mustEnqueue(t, "source.osm.fetch")

	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- f.q.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not start the due job")
	}
	cancel()
	close(release)

	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Run returned %v, want nil on cancel", err)
		}
	case <-time.After(35 * time.Second):
		t.Fatal("Run did not return within the 30-second grace period")
	}
	if job := f.mustJob(t, id); job.status != "done" {
		t.Errorf("in-flight job = %+v, want done: Run must wait for running handlers", job)
	}
	stats, err := f.q.Stats(t.Context())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.ByStatus["running"] != 0 {
		t.Errorf("%d jobs left running after Run returned", stats.ByStatus["running"])
	}
}
