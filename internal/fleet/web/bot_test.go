package web_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestBotPageShowsItsFiguresMailboxAndEmptyEnvironment(t *testing.T) {
	b := live(1, "Accounting firm leads", accounting)
	b.Summary.Senders.Ramping = 1
	b.Bot.Brief = "Owner-run firms in Texas."
	h := newHarness(t, b)

	page := h.get(t, "/bots/1")

	for _, want := range []string{
		"<h1>Accounting firm leads</h1>",
		`<div class="v">22<small>of 45 emails</small></div>`,
		`<div class="v money">$0.31<small>of $1.50</small></div>`,
		"Email", `<span class="pill">Ramping</span>`,
		"No browser yet.",
		"Owner-run firms in Texas.",
		`href="http://127.0.0.1:7801/"`,
		`action="/bots/1/pause"`, `action="/bots/1/stop"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the bot's page lacks %q", want)
		}
	}
}

func TestStoppedBotPageOffersStartOnly(t *testing.T) {
	b := live(1, "Accounting firm leads", accounting)
	b.ContainerState = "exited"
	h := newHarness(t, b)

	page := h.get(t, "/bots/1")

	if !strings.Contains(page, `action="/bots/1/start"`) || strings.Contains(page, `action="/bots/1/pause"`) {
		t.Error("a stopped bot's page does not offer start alone")
	}
	if strings.Contains(page, "22<small>") {
		t.Error("a stopped bot's page shows figures instead of dashes")
	}
}

func TestFinishSettingUpAppearsForIncompleteBot(t *testing.T) {
	tests := []struct {
		name     string
		model    bool
		sender   bool
		wantHref string // empty: no "Finish setting up"
	}{
		{"nothing connected", false, false, `href="/welcome?slot=1&amp;step=3"`},
		{"no sender", true, false, `href="/welcome?slot=1&amp;step=4"`},
		{"set up", true, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, live(1, "Accounting firm leads", func(s *fleetclient.Summary) {
				s.Setup.Model, s.Setup.Sender = tt.model, tt.sender
			}))

			row := rowOf(t, h.get(t, "/"), "Accounting firm leads</a>")
			page := h.get(t, "/bots/1")

			for what, text := range map[string]string{"the fleet row": row, "the bot's page": page} {
				has := strings.Contains(text, "Finish setting up")
				switch {
				case tt.wantHref == "" && has:
					t.Errorf("%s offers to finish setting up a bot that is set up", what)
				case tt.wantHref != "" && (!has || !strings.Contains(text, tt.wantHref)):
					t.Errorf("%s lacks Finish setting up with %s", what, tt.wantHref)
				}
			}
		})
	}
}

func TestFinishSettingUpWaitsForTheBotsSummary(t *testing.T) {
	starting := live(1, "Accounting firm leads", nil)
	starting.Summary = nil
	h := newHarness(t, starting)

	if page := h.get(t, "/bots/1"); strings.Contains(page, "Finish setting up") {
		t.Error("a bot not yet heard from is said to lack its connections")
	}
}
