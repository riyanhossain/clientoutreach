package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestPollerKeepsLatestSummaryAndAge(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.bot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)

	bot.setSummary(fleetclient.Summary{Slot: 1, Name: "Job 1", State: "running", CostTodayMicros: 100})
	app.PollOnce(ctx, a)
	w.clk.Advance(45 * time.Second)

	got := slotOf(t, snapshot(t, a), 1)
	if got.Summary == nil || got.Summary.CostTodayMicros != 100 {
		t.Fatalf("Summary = %+v, want the one read", got.Summary)
	}
	if got.SummaryAge != 45*time.Second {
		t.Errorf("SummaryAge = %v, want 45s", got.SummaryAge)
	}
	if got.ContainerState != "running" || got.Bot.Name != "Job 1" {
		t.Errorf("ContainerState = %q, Bot.Name = %q; want running, Job 1", got.ContainerState, got.Bot.Name)
	}

	bot.setSummary(fleetclient.Summary{Slot: 1, Name: "Job 1", State: "paused", CostTodayMicros: 250})
	app.PollOnce(ctx, a)

	got = slotOf(t, snapshot(t, a), 1)
	if got.Summary.CostTodayMicros != 250 || got.Summary.State != "paused" || got.SummaryAge != 0 {
		t.Errorf("after a second read: Summary = %+v, age %v; want the newest, age 0", got.Summary, got.SummaryAge)
	}
	if bot.badTokens != 0 {
		t.Errorf("the instance saw %d calls without the fleet's token", bot.badTokens)
	}
}

func TestPollerSkipsBotsWhoseContainerIsNotRunning(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.bot(2).setFailing(true)
	a := w.started(2)

	for range 4 {
		app.PollOnce(ctx, a)
	}

	got := slotOf(t, snapshot(t, a), 2)
	if got.ContainerState != "exited" || got.Summary != nil || got.Unreachable {
		t.Errorf("stopped bot = %+v, want state exited, no summary, not unreachable", got)
	}
	if n := count(w.events(), "instance.unreachable 2"); n != 0 {
		t.Errorf("a stopped container was marked unreachable %d times", n)
	}
}

func TestInstanceUnreachableAfterThreeFailuresThenReachable(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.bot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)
	app.PollOnce(ctx, a)

	bot.setFailing(true)
	for i := 1; i <= 2; i++ {
		app.PollOnce(ctx, a)
		if slotOf(t, snapshot(t, a), 1).Unreachable {
			t.Fatalf("unreachable after %d failures, want 3", i)
		}
	}
	app.PollOnce(ctx, a)
	app.PollOnce(ctx, a)

	got := slotOf(t, snapshot(t, a), 1)
	if !got.Unreachable {
		t.Fatal("not unreachable after three failures in a row")
	}
	if got.Summary == nil {
		t.Error("the last good summary was dropped; the screen needs it to show 'last heard'")
	}
	if n := count(w.events(), "instance.unreachable 1"); n != 1 {
		t.Errorf("instance.unreachable recorded %d times, want once", n)
	}

	bot.setFailing(false)
	app.PollOnce(ctx, a)
	app.PollOnce(ctx, a)

	if slotOf(t, snapshot(t, a), 1).Unreachable {
		t.Error("still unreachable after a success")
	}
	events := w.events()
	if n := count(events, "instance.reachable 1"); n != 1 {
		t.Errorf("instance.reachable recorded %d times, want once", n)
	}
	if i, j := slices.Index(events, "instance.unreachable 1"), slices.Index(events, "instance.reachable 1"); i > j {
		t.Errorf("events = %v, want unreachable before reachable", events)
	}
}

func snapshot(t *testing.T, a *app.App) []app.Slot {
	t.Helper()
	snap, err := a.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	return snap
}
