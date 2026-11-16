package web_test

import (
	"strings"
	"testing"
)

func TestBotPageShowsItsFiguresMailboxAndEmptyEnvironment(t *testing.T) {
	b := live(1, "Accounting firm leads", accounting)
	b.Summary.Senders.Ramping = 1
	b.Bot.Brief = "Owner-run firms in Texas."
	h := newHarness(t, b)

	page := h.get(t, "/bots/1")

	for _, want := range []string{
		"<h1>Accounting firm leads</h1>",
		`<div class="v">22<small>of 45</small></div>`,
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
