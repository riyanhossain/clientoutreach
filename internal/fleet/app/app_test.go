package app_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestEmptySlotsAreStoppedAtStart(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"bot-1", "bot-2", "bot-3"} {
		w.engine.set(name, "running")
	}
	a := w.newApp()
	w.saveBot(a, 2)

	if err := app.Prepare(context.Background(), a); err != nil {
		t.Fatalf("start steps: %v", err)
	}

	if got := w.engine.controlCalls(); !slices.Equal(got, []string{"stop bot-1", "stop bot-3"}) {
		t.Errorf("Docker calls = %v, want bot-1 and bot-3 stopped and nothing else", got)
	}
	if w.engine.state("fleet") != "running" || w.engine.state("bot-2") != "running" {
		t.Error("the fleet's own container or a registered bot was stopped")
	}
}

func TestExistingBotOneIsRegisteredOnFirstStart(t *testing.T) {
	tests := []struct {
		name               string
		summary            fleetclient.Summary
		wantName, wantGoal string
	}{
		{"named", fleetclient.Summary{Slot: 1, Name: "Dentist leads", Goal: "get_signups"}, "Dentist leads", "get_signups"},
		{"unnamed", fleetclient.Summary{Slot: 1}, "Bot 1", "book_calls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			w := newWorld(t)
			w.bot(1).setSummary(tt.summary)
			w.engine.set("bot-1", "running")

			a := w.started()

			b, ok, err := app.Store(a).Bot(ctx, 1)
			if err != nil || !ok {
				t.Fatalf("Bot(1) = %v, %v; want bot 1 registered", ok, err)
			}
			if b.Name != tt.wantName || string(b.Goal) != tt.wantGoal {
				t.Errorf("bot 1 = %q, %q; want %q, %q", b.Name, b.Goal, tt.wantName, tt.wantGoal)
			}
			if w.engine.state("bot-1") != "running" {
				t.Error("bot-1 was stopped as an empty slot")
			}
		})
	}
}

func TestBotOneIsNotRegisteredWhenItDoesNotAnswer(t *testing.T) {
	w := newWorld(t)
	w.engine.set("bot-1", "running")

	a := w.started()

	if n := len(snapshot(t, a)); n != 0 {
		t.Errorf("snapshot has %d bots, want none", n)
	}
	if w.engine.state("bot-1") != "exited" {
		t.Error("bot-1 was not stopped as an empty slot")
	}
}

func TestNewRefusesMainScreenOffLoopbackOutsideAContainer(t *testing.T) {
	w := newWorld(t)
	cfg := w.config()
	cfg.Addr = "0.0.0.0:7878"
	if a, err := app.New(context.Background(), cfg, w.clk, w.client()); err == nil {
		_ = a.Close()
		t.Fatal("New accepted 0.0.0.0 outside a container")
	}

	cfg.Container = true
	a, err := app.New(context.Background(), cfg, w.clk, w.client())
	if err != nil {
		t.Fatalf("New in a container: %v", err)
	}
	_ = a.Close()
}

func TestRunStopsOnContextCancel(t *testing.T) {
	w := newWorld(t)
	w.bot(1)
	w.engine.set("bot-1", "running")
	w.engine.mu.Lock()
	w.engine.cpu["bot-1"] = 125
	w.engine.mu.Unlock()
	a := w.newApp()
	w.saveBot(a, 1)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, http.NotFoundHandler()) }()

	// The sampler reads stats as Run starts; wait for its reading to show.
	eventually(t, func() bool {
		r := slotOf(t, snapshot(t, a), 1).Resources
		return r != nil && r.CPUMilli == 125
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

func TestSamplesReadsTheStoredHistoryOfAContainer(t *testing.T) {
	w := newWorld(t)
	a := w.newApp()
	ctx := context.Background()
	stored := []fleet.Sample{
		{At: start.Add(-2 * time.Hour), Container: "bot-1", MemBytes: 1},
		{At: start.Add(-time.Minute), Container: "bot-1", MemBytes: 2},
		{At: start.Add(-time.Minute), Container: "bot-2", MemBytes: 3},
	}
	if err := app.Store(a).AddSamples(ctx, stored); err != nil {
		t.Fatalf("AddSamples: %v", err)
	}

	got, err := a.Samples(ctx, "bot-1", start.Add(-time.Hour))

	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	if len(got) != 1 || got[0].MemBytes != 2 {
		t.Errorf("Samples = %+v, want bot-1's one sample in the last hour", got)
	}
}
