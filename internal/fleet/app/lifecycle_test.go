package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

var identity = settings.OwnerProfile{Name: "Sam Example", BusinessName: "Example Studio", Services: []string{"Websites"}}

func create(ctx context.Context, a *app.App, name string) (fleet.Bot, error) {
	return a.CreateBot(ctx, name, "book_calls", "Dentists in Austin", "Typical first channel: email.", identity, 2_000_000, []string{"US", "GB"})
}

func TestCreateBotStartsContainerWaitsHealthyAndConfigures(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.bot(1)
	a := w.started()

	b, err := a.CreateBot(ctx, "Dentist leads", "get_signups", "Dentists in Austin", "Typical first channel: email.",
		identity, 2_000_000, []string{"US", "GB"})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	if b.Slot != 1 || b.Name != "Dentist leads" || b.Slug != "dentist-leads" || b.Container != "bot-1" {
		t.Errorf("CreateBot = %+v, want slot 1, slug dentist-leads, container bot-1", b)
	}
	if w.engine.state("bot-1") != "running" {
		t.Errorf("bot-1 is %s, want running", w.engine.state("bot-1"))
	}
	if len(bot.configured) != 1 {
		t.Fatalf("instance configured %d times, want once", len(bot.configured))
	}
	got := bot.configured[0]
	if got.Name != "Dentist leads" || got.Goal != "get_signups" || !reflect.DeepEqual(got.Identity, identity) ||
		got.BudgetMicros != 2_000_000 || !slices.Equal(got.Countries, []string{"US", "GB"}) ||
		got.Brief != "Dentists in Austin" || got.StartHint != "Typical first channel: email." {
		t.Errorf("configure = %+v, want the name, goal, brief, hint, identity, budget and countries given", got)
	}
	events := w.events()
	if !slices.Equal(events, []string{"bot.created 1", "bot.started 1"}) {
		t.Errorf("events = %v, want bot.created then bot.started, each once", events)
	}
}

func TestCreateBotReportsUnhealthyContainer(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.bot(1).unhealthy = true
	a := w.started()

	_, err := create(ctx, a, "Dentist leads")
	if err == nil || !strings.Contains(err.Error(), "healthy") {
		t.Fatalf("CreateBot = %v, want an error saying the container never became healthy", err)
	}
	if _, ok, _ := app.Store(a).Bot(ctx, 1); !ok {
		t.Error("the bot was removed from the register; it must stay")
	}
	if len(w.bots[1].configured) != 0 {
		t.Error("an unhealthy instance was configured")
	}
}

func TestSixthBotIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	for slot := 1; slot <= 5; slot++ {
		w.bot(slot)
	}
	a := w.started()
	for i := 1; i <= 5; i++ {
		if _, err := create(ctx, a, fmt.Sprintf("Job %d", i)); err != nil {
			t.Fatalf("bot %d: %v", i, err)
		}
	}

	_, err := create(ctx, a, "Job 6")
	if !errors.Is(err, fleet.ErrNoFreeSlot) {
		t.Errorf("sixth CreateBot = %v, want fleet.ErrNoFreeSlot", err)
	}
	if n := len(snapshot(t, a)); n != 5 {
		t.Errorf("snapshot has %d bots, want 5", n)
	}
}

func TestConcurrentCreatesTakeDifferentSlots(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.bot(1)
	w.bot(2)
	a := w.started()

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { _, errs[i] = create(ctx, a, fmt.Sprintf("Job %d", i)) })
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	if n := len(snapshot(t, a)); n != 2 {
		t.Errorf("snapshot has %d bots, want 2 in different slots", n)
	}
}

func TestPauseAllPausesEveryRunningBot(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	one, two, three := w.bot(1), w.bot(2), w.bot(3)
	w.engine.set("bot-1", "running")
	w.engine.set("bot-2", "running")
	a := w.started(1, 2, 3)

	if err := a.PauseAll(ctx); err != nil {
		t.Fatalf("PauseAll: %v", err)
	}
	if !one.isPaused() || !two.isPaused() {
		t.Error("a running bot was not paused")
	}
	if three.isPaused() {
		t.Error("a bot whose container is stopped was called")
	}

	if err := a.ResumeAll(ctx); err != nil {
		t.Fatalf("ResumeAll: %v", err)
	}
	if one.isPaused() || two.isPaused() {
		t.Error("ResumeAll left a bot paused")
	}
}

func TestPauseAndResumeOneBot(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.bot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)

	if err := a.PauseBot(ctx, 1); err != nil || !bot.isPaused() {
		t.Fatalf("PauseBot = %v, paused %v; want the instance paused", err, bot.isPaused())
	}
	if err := a.ResumeBot(ctx, 1); err != nil || bot.isPaused() {
		t.Fatalf("ResumeBot = %v, paused %v; want the instance resumed", err, bot.isPaused())
	}
	if err := a.PauseBot(ctx, 4); err == nil {
		t.Error("PauseBot on an empty slot succeeded")
	}
}

func TestStartAndStopBotRecordEvents(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	a := w.started(2)

	if err := a.StartBot(ctx, 2); err != nil {
		t.Fatalf("StartBot: %v", err)
	}
	if w.engine.state("bot-2") != "running" {
		t.Error("StartBot did not start bot-2")
	}
	if err := a.StopBot(ctx, 2); err != nil {
		t.Fatalf("StopBot: %v", err)
	}
	if w.engine.state("bot-2") != "exited" {
		t.Error("StopBot did not stop bot-2")
	}
	if got := w.events(); !slices.Equal(got, []string{"bot.created 2", "bot.started 2", "bot.stopped 2"}) {
		t.Errorf("events = %v, want created, started, stopped", got)
	}
	if err := a.StartBot(ctx, 3); err == nil {
		t.Error("StartBot on an empty slot succeeded")
	}
}

func TestArchiveStopsContainerAndFreesSlot(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.bot(1)
	a := w.started()
	if _, err := create(ctx, a, "Dentist leads"); err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	if err := a.ArchiveBot(ctx, 1); err != nil {
		t.Fatalf("ArchiveBot: %v", err)
	}

	if w.engine.state("bot-1") != "exited" {
		t.Errorf("bot-1 is %s, want stopped", w.engine.state("bot-1"))
	}
	if slot, ok, err := app.Store(a).FreeSlot(ctx); err != nil || !ok || slot != 1 {
		t.Errorf("FreeSlot = %d, %v, %v; want slot 1 free", slot, ok, err)
	}
	if n := len(snapshot(t, a)); n != 0 {
		t.Errorf("snapshot has %d bots after archiving, want 0", n)
	}
	events := w.events()
	want := []string{"bot.created 1", "bot.started 1", "bot.stopped 1", "bot.archived 1"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %v, want %v", events, want)
	}
}
