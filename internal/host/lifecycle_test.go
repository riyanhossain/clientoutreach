package host_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestDeleteRemovesTheDataDir(t *testing.T) {
	f := newFixture(t)
	gone, other := f.create("Dentists east"), f.create("Dentists west")
	if info, err := os.Stat(f.agentDir(gone.ID)); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("agent's data directory: %v, %v; want one with mode 700", info, err)
	}
	if _, err := f.reg.Suppress(t.Context(), fleetclient.Suppression{AgentID: gone.ID, Kind: "email",
		Value: "stop@example.com", Reason: "stop"}); err != nil {
		t.Fatalf("sharing a suppression: %v", err)
	}

	if err := f.host.Delete(t.Context(), gone.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if _, err := os.Stat(f.agentDir(gone.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the data directory is still there: %v", err)
	}
	if _, ok := f.host.Agent(gone.ID); ok {
		t.Error("the deleted agent is still running")
	}
	if _, err := f.reg.GetAgent(t.Context(), gone.ID); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("the registry still holds the agent: %v", err)
	}
	// Shared lists only grow (invariant 10).
	res, err := f.reg.Check(t.Context(), fleetclient.CheckRequest{AgentID: other.ID, To: "stop@example.com"})
	if err != nil || res.Allowed || res.Reason != "suppressed" {
		t.Errorf("checking the deleted agent's suppression = %+v, %v; want suppressed", res, err)
	}
	if _, ok := f.host.Agent(other.ID); !ok {
		t.Error("the other agent stopped")
	}
}

func TestDeleteRefusesAnIDTheRegistryDoesNotHold(t *testing.T) {
	f := newFixture(t)
	f.create("Agent")
	kept := filepath.Join(f.dir, "kept")
	if err := os.Mkdir(kept, 0o700); err != nil {
		t.Fatal(err)
	}

	err := f.host.Delete(t.Context(), "../kept")

	if !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("Delete(../kept) = %v, want fleet.ErrInvalid", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a directory outside agents/ was removed: %v", err)
	}
}

func TestPausedAgentKeepsRunningAndTheRegistryFollows(t *testing.T) {
	f := newFixture(t)
	ag := f.create("Agent")

	if err := f.host.Pause(t.Context(), ag.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	f.requireState(ag.ID, true, "paused")

	if err := f.host.Resume(t.Context(), ag.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	f.requireState(ag.ID, false, "running")
}

// requireState fails unless agent id still runs, with its own pause switch
// at paused and the registry's state at state.
func (f *fixture) requireState(id string, paused bool, state string) {
	f.t.Helper()
	a, ok := f.host.Agent(id)
	if !ok {
		f.t.Fatal("the agent is not running")
	}
	if got, err := a.Services().Settings.Paused(f.t.Context()); err != nil || got != paused {
		f.t.Errorf("the agent's pause switch = %v, %v; want %v", got, err, paused)
	}
	if got, err := f.reg.GetAgent(f.t.Context(), id); err != nil || got.State != state {
		f.t.Errorf("the registry's state = %q, %v; want %q", got.State, err, state)
	}
}
