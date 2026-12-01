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

func useEnv(t *testing.T, s *fleet.Store, botSlot, env int) {
	t.Helper()
	if err := s.UseEnvironment(t.Context(), botSlot, env); err != nil {
		t.Fatalf("UseEnvironment(bot %d, environment %d): %v", botSlot, env, err)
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
	saveBot(t, s, botIn(1))
	useEnv(t, s, 1, 2)

	if err := s.ArchiveEnvironment(t.Context(), 2); !errors.Is(err, fleet.ErrInUse) {
		t.Errorf("ArchiveEnvironment(2) while bot 1 uses it = %v, want ErrInUse", err)
	}
	if err := s.ArchiveEnvironment(t.Context(), 4); err != nil {
		t.Fatalf("ArchiveEnvironment(4): %v", err)
	}
	if got, ok := freeEnvSlot(t, s); !ok || got != 4 {
		t.Errorf("FreeEnvironmentSlot = %d, %v, want 4, the archived slot", got, ok)
	}

	// An archived bot uses nothing.
	if err := s.ArchiveBot(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveBot(1): %v", err)
	}
	if err := s.ArchiveEnvironment(t.Context(), 2); err != nil {
		t.Fatalf("ArchiveEnvironment(2) once its bot is archived: %v", err)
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

func TestUseEnvironmentNeedsAnActiveBotAndEnvironment(t *testing.T) {
	s, _ := newStore(t)
	saveBot(t, s, botIn(1))
	saveEnv(t, s, 1)
	saveEnv(t, s, 2)
	if err := s.ArchiveEnvironment(t.Context(), 2); err != nil {
		t.Fatalf("ArchiveEnvironment(2): %v", err)
	}

	for _, c := range []struct{ bot, env int }{{1, 2}, {1, 3}, {1, 6}, {2, 1}} {
		if err := s.UseEnvironment(t.Context(), c.bot, c.env); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("UseEnvironment(bot %d, environment %d) = %v, want ErrInvalid", c.bot, c.env, err)
		}
	}
	if env, ok, err := s.EnvironmentOf(t.Context(), 1); ok || err != nil {
		t.Errorf("EnvironmentOf(1) = %d, %v, %v after refused changes, want none", env, ok, err)
	}
}

func TestEnvironmentChangesRecordEvents(t *testing.T) {
	s, _ := newStore(t)
	saveBot(t, s, botIn(3))
	saveEnv(t, s, 1)
	useEnv(t, s, 3, 1)
	useEnv(t, s, 3, 0)
	if err := s.ArchiveEnvironment(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveEnvironment(1): %v", err)
	}

	want := []string{
		`bot.created 3`,
		`environment.created 0 {"env":1}`,
		`environment.used 3 {"env":1}`,
		`environment.used 3 {"env":0}`,
		`environment.archived 0 {"env":1}`,
	}
	got := describeEvents(t, s)
	got[0] = got[0][:len("bot.created 3")]
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events:\n got %v\nwant %v", got, want)
	}
}

// describeEvents returns each event as "kind slot detail", slot 0 for the
// fleet's own.
func describeEvents(t *testing.T, s *fleet.Store) []string {
	t.Helper()
	var got []string
	for _, e := range events(t, s) {
		slot := 0
		if e.slot != nil {
			slot = *e.slot
		}
		got = append(got, fmt.Sprintf("%s %d %s", e.kind, slot, e.detail))
	}
	return got
}
