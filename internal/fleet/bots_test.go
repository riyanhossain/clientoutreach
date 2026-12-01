package fleet_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// botIn returns a bot for slot whose slug and name are unique to that slot.
func botIn(slot int) fleet.Bot {
	return fleet.Bot{Slot: slot, Slug: fmt.Sprintf("bot-%d-job", slot), Name: fmt.Sprintf("Job %d", slot),
		Goal: "book_calls", Brief: "Dentists in Austin", BudgetMicros: 500_000}
}

func saveBot(t *testing.T, s *fleet.Store, b fleet.Bot) {
	t.Helper()
	if err := s.SaveBot(t.Context(), b); err != nil {
		t.Fatalf("SaveBot(slot %d): %v", b.Slot, err)
	}
}

func mustBot(t *testing.T, s *fleet.Store, slot int) fleet.Bot {
	t.Helper()
	b, ok, err := s.Bot(t.Context(), slot)
	if err != nil || !ok {
		t.Fatalf("Bot(%d) = %v, %v, want a bot", slot, ok, err)
	}
	return b
}

func freeSlot(t *testing.T, s *fleet.Store) (int, bool) {
	t.Helper()
	slot, ok, err := s.FreeSlot(t.Context())
	if err != nil {
		t.Fatalf("FreeSlot: %v", err)
	}
	return slot, ok
}

func TestSaveBotAssignsContainerAndPort(t *testing.T) {
	s, _ := newStore(t)
	b := botIn(3)
	b.Container, b.Port = "someone-else", 9999

	saveBot(t, s, b)

	got := mustBot(t, s, 3)
	want := botIn(3)
	want.Container, want.Port, want.CreatedAt = "bot-3", 7803, start
	if got != want {
		t.Errorf("Bot(3) =\n %+v\nwant\n %+v", got, want)
	}
	if e := events(t, s); len(e) != 1 || e[0].kind != "bot.created" || *e[0].slot != 3 {
		t.Errorf("events = %+v, want one bot.created for slot 3", e)
	}
}

func TestSaveBotUpdatesAnActiveBotAndKeepsCreatedAt(t *testing.T) {
	s, clk := newStore(t)
	saveBot(t, s, botIn(1))
	clk.Advance(day)

	b := botIn(1)
	b.Name, b.BudgetMicros = "Renamed", 2_000_000
	saveBot(t, s, b)

	got := mustBot(t, s, 1)
	if got.Name != "Renamed" || got.BudgetMicros != 2_000_000 || !got.CreatedAt.Equal(start) {
		t.Errorf("Bot(1) = %+v, want the new name and budget and CreatedAt %v", got, start)
	}
	if e := events(t, s); len(e) != 2 || e[1].kind != "bot.updated" {
		t.Errorf("events = %+v, want bot.created then bot.updated", e)
	}
}

func TestSixthBotIsRefused(t *testing.T) {
	s, _ := newStore(t)
	for slot := 1; slot <= 5; slot++ {
		if got, ok := freeSlot(t, s); !ok || got != slot {
			t.Fatalf("FreeSlot = %d, %v, want %d", got, ok, slot)
		}
		saveBot(t, s, botIn(slot))
	}

	if got, ok := freeSlot(t, s); ok {
		t.Errorf("FreeSlot = %d with five bots, want none", got)
	}
	for _, slot := range []int{0, 6} {
		if err := s.SaveBot(t.Context(), botIn(slot)); !errors.Is(err, fleet.ErrNoFreeSlot) {
			t.Errorf("SaveBot(slot %d) = %v, want ErrNoFreeSlot", slot, err)
		}
	}
	if bots, err := s.Bots(t.Context()); err != nil || len(bots) != 5 {
		t.Errorf("Bots = %d bots, %v, want 5", len(bots), err)
	}
}

func TestArchiveFreesSlot(t *testing.T) {
	s, clk := newStore(t)
	for slot := 1; slot <= 3; slot++ {
		saveBot(t, s, botIn(slot))
	}
	clk.Advance(day)

	if err := s.ArchiveBot(t.Context(), 2); err != nil {
		t.Fatalf("ArchiveBot(2): %v", err)
	}

	if _, ok, err := s.Bot(t.Context(), 2); ok || err != nil {
		t.Errorf("Bot(2) = %v, %v after archiving, want none", ok, err)
	}
	bots, err := s.Bots(t.Context())
	if err != nil || len(bots) != 2 || bots[0].Slot != 1 || bots[1].Slot != 3 {
		t.Errorf("Bots = %+v, %v, want slots 1 and 3", bots, err)
	}
	if got, ok := freeSlot(t, s); !ok || got != 2 {
		t.Errorf("FreeSlot = %d, %v, want 2, the lowest free slot", got, ok)
	}

	// The archived row's history is kept in its event.
	e := events(t, s)
	last := e[len(e)-1]
	var detail map[string]any
	if err := json.Unmarshal([]byte(last.detail), &detail); err != nil {
		t.Fatalf("decoding the bot.archived detail: %v", err)
	}
	want := map[string]any{"slug": "bot-2-job", "name": "Job 2", "goal": "book_calls", "brief": "Dentists in Austin",
		"budget_micros": 500_000.0, "created_at": float64(start.UnixMilli())}
	if last.kind != "bot.archived" || *last.slot != 2 || fmt.Sprint(detail) != fmt.Sprint(want) {
		t.Errorf("last event = %s slot %v %s, want bot.archived for slot 2 with %v", last.kind, *last.slot, last.detail, want)
	}

	// A new bot in the freed slot is created fresh.
	saveBot(t, s, fleet.Bot{Slot: 2, Slug: "new-job", Name: "New job", Goal: "get_signups"})
	if got := mustBot(t, s, 2); got.Slug != "new-job" || !got.CreatedAt.Equal(clk.Now()) {
		t.Errorf("Bot(2) = %+v, want the new bot created at %v", got, clk.Now())
	}
}

func TestArchivedBotsNameCanBeReusedInAnotherSlot(t *testing.T) {
	s, _ := newStore(t)
	saveBot(t, s, botIn(1))
	saveBot(t, s, botIn(2))
	if err := s.ArchiveBot(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveBot(1): %v", err)
	}

	again := botIn(1)
	again.Slot = 3
	saveBot(t, s, again)

	if got := mustBot(t, s, 3); got.Slug != "bot-1-job" {
		t.Errorf("Bot(3).Slug = %q, want the archived bot's slug reused", got.Slug)
	}
}

func TestSaveBotRefusesASlugAnotherActiveBotUses(t *testing.T) {
	s, _ := newStore(t)
	saveBot(t, s, botIn(1))

	clash := botIn(1)
	clash.Slot = 2
	err := s.SaveBot(t.Context(), clash)

	if err == nil || !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("SaveBot with slot 1's slug = %v, want ErrInvalid naming the clash", err)
	}
	if _, ok, _ := s.Bot(t.Context(), 2); ok {
		t.Error("slot 2 was saved despite the clash")
	}
}

func TestArchiveBotRefusesAnEmptySlot(t *testing.T) {
	s, _ := newStore(t)

	if err := s.ArchiveBot(t.Context(), 4); err == nil {
		t.Error("ArchiveBot(4) on an empty slot = nil, want an error")
	}
	if n := count(t, s, "events"); n != 0 {
		t.Errorf("%d events after a refused archive, want 0", n)
	}
}

func TestSaveBotKeepsEnvSlot(t *testing.T) {
	s, _ := newStore(t)
	saveBot(t, s, botIn(1))
	saveEnv(t, s, 2)
	useEnv(t, s, 1, 2)

	b := botIn(1)
	b.Name = "Renamed"
	saveBot(t, s, b)

	if got := mustBot(t, s, 1); got.EnvSlot != 2 || got.Name != "Renamed" {
		t.Errorf("Bot(1) = %+v, want the new name and EnvSlot 2 kept", got)
	}
	if bots, err := s.Bots(t.Context()); err != nil || len(bots) != 1 || bots[0].EnvSlot != 2 {
		t.Errorf("Bots = %+v, %v, want bot 1 with EnvSlot 2", bots, err)
	}
	if env, ok, err := s.EnvironmentOf(t.Context(), 1); env != 2 || !ok || err != nil {
		t.Errorf("EnvironmentOf(1) = %d, %v, %v, want 2", env, ok, err)
	}

	// A new bot in an archived bot's slot starts with none.
	if err := s.ArchiveBot(t.Context(), 1); err != nil {
		t.Fatalf("ArchiveBot(1): %v", err)
	}
	saveBot(t, s, botIn(1))
	if got := mustBot(t, s, 1); got.EnvSlot != 0 {
		t.Errorf("a new bot in slot 1 has EnvSlot %d, want 0", got.EnvSlot)
	}
	if env, ok, err := s.EnvironmentOf(t.Context(), 1); ok || err != nil {
		t.Errorf("EnvironmentOf(1) = %d, %v, %v for the new bot, want none", env, ok, err)
	}
}
