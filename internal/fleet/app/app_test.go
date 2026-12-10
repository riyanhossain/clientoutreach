package app_test

import (
	"context"
	"testing"
	"time"
)

func TestRunStopsOnContextCancel(t *testing.T) {
	w := newWorld(t)
	w.engine.mu.Lock()
	w.engine.cpu["fleet"] = 125
	w.engine.mu.Unlock()
	a := w.newApp()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()

	// The sampler reads stats as Run starts; wait for its reading to be stored.
	eventually(t, func() bool {
		got, err := w.store.Samples(context.Background(), "fleet", start.Add(-time.Hour))
		return err == nil && len(got) > 0 && got[0].CPUMilli == 125
	})
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v, want nil after cancel", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
}

// eventually waits up to five seconds for cond, for work Run does on its own
// goroutines.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
