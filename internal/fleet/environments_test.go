package fleet_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

func saveEnv(t *testing.T, s *fleet.Store, slot int) {
	t.Helper()
	if err := s.SaveEnvironment(t.Context(), fleet.Environment{Slot: slot, Name: fmt.Sprintf("Browser %d", slot)}); err != nil {
		t.Fatalf("SaveEnvironment(slot %d): %v", slot, err)
	}
}

// useEnv makes agent(n) use environment env.
func useEnv(t *testing.T, s *fleet.Store, n, env int) {
	t.Helper()
	if err := s.UseEnvironment(t.Context(), agent(n), env); err != nil {
		t.Fatalf("UseEnvironment(agent %d, environment %d): %v", n, env, err)
	}
}

func freeEnvSlot(t *testing.T, s *fleet.Store) (int, bool) {
	t.Helper()
	slot, ok, err := s.FreeEnvironmentSlot(t.Context())
	if err != nil {
		t.Fatalf("FreeEnvironmentSlot: %v", err)
	}
	return slot, ok
}

func TestEnvironmentSlotsAndArchive(t *testing.T) {
	s, _ := newStore(t)
	for slot := 1; slot <= 5; slot++ {
		if got, ok := freeEnvSlot(t, s); !ok || got != slot {
			t.Fatalf("FreeEnvironmentSlot = %d, %v, want %d", got, ok, slot)
		}
		saveEnv(t, s, slot)
	}
	if got, ok := freeEnvSlot(t, s); ok {
		t.Errorf("FreeEnvironmentSlot = %d with five environments, want none", got)
	}
	addAgent(t, s, 1)
	useEnv(t, s, 1, 2)

	if err := s.ArchiveEnvironment(t.Context(), 2); !errors.Is(err, fleet.ErrInUse) {
		t.Errorf("ArchiveEnvironment(2) while agent 1 uses it = %v, want ErrInUse", err)
	}
	if err := s.ArchiveEnvironment(t.Context(), 4); err != nil {
		t.Fatalf("ArchiveEnvironment(4): %v", err)
	}
	if got, ok := freeEnvSlot(t, s); !ok || got != 4 {
		t.Errorf("FreeEnvironmentSlot = %d, %v, want 4, the archived slot", got, ok)
	}

	// A deleted agent uses nothing.
	if err := s.DeleteAgent(t.Context(), agent(1)); err != nil {
		t.Fatalf("DeleteAgent(1): %v", err)
	}
	if err := s.ArchiveEnvironment(t.Context(), 2); err != nil {
		t.Fatalf("ArchiveEnvironment(2) once its agent is deleted: %v", err)
	}
	if got, ok := freeEnvSlot(t, s); !ok || got != 2 {
		t.Errorf("FreeEnvironmentSlot = %d, %v, want 2, the lowest free slot", got, ok)
	}
	envs, err := s.Environments(t.Context())
	if err != nil || len(envs) != 3 || envs[0].Slot != 1 || envs[1].Slot != 3 || envs[2].Slot != 5 {
		t.Errorf("Environments = %+v, %v, want slots 1, 3 and 5", envs, err)
	}
	if _, ok, err := s.Environment(t.Context(), 2); ok || err != nil {
		t.Errorf("Environment(2) = %v, %v after archiving, want none", ok, err)
	}
	want := fleet.Environment{Slot: 1, Name: "Browser 1", Container: "browser-1", CreatedAt: start}
	if got, ok, err := s.Environment(t.Context(), 1); !ok || err != nil || got != want {
		t.Errorf("Environment(1) = %+v, %v, %v, want %+v", got, ok, err, want)
	}
}

func TestSaveEnvironmentRefusesATakenSlotOrName(t *testing.T) {
	s, _ := newStore(t)
	saveEnv(t, s, 1)

	for _, e := range []fleet.Environment{
		{Slot: 1, Name: "Another"},
		{Slot: 2, Name: "Browser 1"},
		{Slot: 2, Name: ""},
		{Slot: 0, Name: "Zero"},
		{Slot: 6, Name: "Sixth"},
	} {
		if err := s.SaveEnvironment(t.Context(), e); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("SaveEnvironment(%+v) = %v, want ErrInvalid", e, err)
		}
	}
	if n := count(t, s, "environments"); n != 1 {
		t.Errorf("%d environments after refused saves, want 1", n)
	}
}

func TestEnvironmentInAnArchivedSlotStartsWithNoAccounts(t *testing.T) {
	s, clk := newStore(t)
	saveEnv(t, s, 1)
	addAccount(t, s, 1)
	if err := s.ArchiveEnvironment(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveEnvironment(1): %v", err)
	}
	clk.Advance(day)

	saveEnv(t, s, 1)

	if got, _, _ := s.Environment(t.Context(), 1); !got.CreatedAt.Equal(clk.Now()) {
		t.Errorf("Environment(1).CreatedAt = %v, want %v", got.CreatedAt, clk.Now())
	}
	if accounts, err := s.Accounts(t.Context(), 1); err != nil || len(accounts) != 0 {
		t.Errorf("Accounts(1) = %+v, %v, want none in the new environment", accounts, err)
	}
}

func TestUseEnvironmentNeedsAnAgentAndAnActiveEnvironment(t *testing.T) {
	s, _ := newStore(t)
	addAgent(t, s, 1)
	saveEnv(t, s, 1)
	saveEnv(t, s, 2)
	if err := s.ArchiveEnvironment(t.Context(), 2); err != nil {
		t.Fatalf("ArchiveEnvironment(2): %v", err)
	}

	for _, c := range []struct{ agent, env int }{{1, 2}, {1, 3}, {1, 6}, {2, 1}} {
		if err := s.UseEnvironment(t.Context(), agent(c.agent), c.env); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("UseEnvironment(agent %d, environment %d) = %v, want ErrInvalid", c.agent, c.env, err)
		}
	}
	if env, ok, err := s.EnvironmentOf(t.Context(), agent(1)); ok || err != nil {
		t.Errorf("EnvironmentOf(1) = %d, %v, %v after refused changes, want none", env, ok, err)
	}
}

func TestEnvironmentChangesRecordEvents(t *testing.T) {
	s, _ := newStore(t)
	addAgent(t, s, 3)
	saveEnv(t, s, 1)
	useEnv(t, s, 3, 1)
	useEnv(t, s, 3, 0)
	if err := s.ArchiveEnvironment(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveEnvironment(1): %v", err)
	}

	want := []string{
		`environment.created fleet {"env":1}`,
		`environment.used ` + agent(3) + ` {"env":1}`,
		`environment.used ` + agent(3) + ` {"env":0}`,
		`environment.archived fleet {"env":1}`,
	}
	if got := describeEvents(t, s); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events:\n got %v\nwant %v", got, want)
	}
}

// describeEvents returns each event as "kind agent detail", with "fleet" for
// the fleet's own.
func describeEvents(t *testing.T, s *fleet.Store) []string {
	t.Helper()
	var got []string
	for _, e := range events(t, s) {
		who := "fleet"
		if e.agentID != nil {
			who = *e.agentID
		}
		got = append(got, fmt.Sprintf("%s %s %s", e.kind, who, e.detail))
	}
	return got
}
