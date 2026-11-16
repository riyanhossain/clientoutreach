package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

func TestFleetCallsEachBotWithItsOwnToken(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bots := []*connecting{w.connectingBot(1), w.connectingBot(2)}
	a := w.started()

	for i := range bots {
		if b, err := create(ctx, a, fmt.Sprintf("Job %d", i+1)); err != nil || b.Slot != i+1 {
			t.Fatalf("CreateBot = %+v, %v; want bot %d started and configured", b, err, i+1)
		}
	}
	app.PollOnce(ctx, a)
	snap := snapshot(t, a)

	for i, bot := range bots {
		slot := i + 1
		if s := slotOf(t, snap, slot); s.Summary == nil || s.Summary.Slot != slot {
			t.Errorf("bot %d: summary = %+v, want its own, read", slot, s.Summary)
		}
		if len(bot.in.configured) != 1 {
			t.Errorf("bot %d was configured %d times, want once", slot, len(bot.in.configured))
		}
		if err := a.PauseBot(ctx, slot); err != nil || !bot.in.isPaused() {
			t.Errorf("bot %d: PauseBot = %v, paused %v; want paused", slot, err, bot.in.isPaused())
		}
		if err := a.ResumeBot(ctx, slot); err != nil || bot.in.isPaused() {
			t.Errorf("bot %d: ResumeBot = %v, paused %v; want resumed", slot, err, bot.in.isPaused())
		}
		res, err := a.ConnectModel(ctx, slot, app.ModelConnection{BaseURL: "https://openrouter.ai/api/v1", Key: knownKey, Test: true})
		if err != nil || !res.OK || len(bot.received("model")) != 1 {
			t.Errorf("bot %d: ConnectModel = %+v, %v; want its answer", slot, res, err)
		}
		bot.in.mu.Lock()
		bad := bot.in.badTokens
		bot.in.mu.Unlock()
		if bad != 0 {
			t.Errorf("bot %d received %d calls with a token not its own", slot, bad)
		}
	}
}

func TestConnectionCallsAllowSlowTests(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.connectingBot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)
	if call, connect := app.InstanceTimeouts(a); call != 5*time.Second || connect != 60*time.Second {
		t.Errorf("a call may take %v and a connection test %v, want 5s and 60s", call, connect)
	}

	// At a hundredth of the real times: a bot that answers after 10 s, against
	// 5 s for a call and 60 s for a connection test.
	app.SetInstanceTimeouts(a, 50*time.Millisecond, 600*time.Millisecond)
	bot.mu.Lock()
	bot.slow = 100 * time.Millisecond
	bot.mu.Unlock()

	model, err := a.ConnectModel(ctx, 1, app.ModelConnection{BaseURL: "https://openrouter.ai/api/v1", Key: knownKey, Test: true})
	if err != nil || !model.OK {
		t.Errorf("a slow model test = %+v, %v; want the bot's answer", model, err)
	}
	mailbox, err := a.ConnectMailbox(ctx, 1, app.MailboxConnection{Way: "gmail", Address: "owner@example.com",
		Password: knownPassword, Test: true})
	if err != nil || !mailbox.OK {
		t.Errorf("a slow mailbox test = %+v, %v; want the bot's answer", mailbox, err)
	}
	if err := a.PauseBot(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow pause = %v, want it to time out", err)
	}
}

func TestBotRefusalDetailReachesTheScreen(t *testing.T) {
	w := newWorld(t)
	bot := w.connectingBot(1)
	a := w.started()
	s := newScreen(t, w, a)
	if status, _ := s.post("/welcome/2", jobForm()); status != http.StatusSeeOther {
		t.Fatalf("describing the job answered %d, want 303", status)
	}

	form := modelForm(knownKey)
	form.Set("provider", "other")
	form.Set("base_url", notAProvider)
	s.post("/welcome/3", form)

	if len(bot.received("model")) != 1 {
		t.Fatal("the model call did not reach the bot")
	}
	page := s.answers[len(s.answers)-1]
	if !strings.Contains(page, refusalDetail) {
		t.Error("the screen does not show the bot's own refusal")
	}
	if strings.Contains(page, "Could not reach the bot") {
		t.Error("the screen says the bot could not be reached, though it answered")
	}
}
