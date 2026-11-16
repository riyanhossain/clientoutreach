package web_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func accounting(s *fleetclient.Summary) {
	s.Today.EmailsSent, s.Today.EmailCapacity, s.Today.Replies = 22, 45, 1
	s.NeedsYou.Approvals = 12
	s.TokensToday.In, s.TokensToday.Out = 655_000, 61_000
	s.CostTodayMicros, s.BudgetMicros = 310_000, 1_500_000
	s.LeadSupply.QualifiedWaiting, s.LeadSupply.CapacityTomorrow = 60, 51
}

func invoicing(s *fleetclient.Summary) {
	s.Today.EmailsSent, s.Today.EmailCapacity, s.Today.Replies = 12, 30, 2
	s.NeedsYou.Approvals, s.NeedsYou.Replies = 3, 2
	s.TokensToday.In, s.TokensToday.Out = 180_000, 22_000
	s.CostTodayMicros, s.BudgetMicros = 90_000, 1_000_000
	s.LeadSupply.QualifiedWaiting, s.LeadSupply.CapacityTomorrow = 64, 30
}

func TestFleetPageShowsEachBotRowAndTotals(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))

	page := h.get(t, "/")

	acct := rowOf(t, page, "Accounting firm leads</a>")
	for _, want := range []string{"22 <span class=\"muted\">of 45</span>", "$0.31", "716k", "60"} {
		if !strings.Contains(acct, want) {
			t.Errorf("Accounting's row lacks %q:\n%s", want, acct)
		}
	}
	rowOf(t, page, "Invoicing app launch</a>")
	for _, want := range []string{
		`<div class="v">17</div><div class="c">across 2 bots</div>`,
		`<div class="v">34<small>of 75</small></div>`,
		`<div class="v">3</div>`,
		`<div class="v money">$0.40<small>of $2.50</small></div>`,
		`<div class="v">918k</div><div class="c">835k in, 83k out</div>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the totals lack %q", want)
		}
	}
}

func TestStaleSummaryIsGreyWithLastHeard(t *testing.T) {
	stale := live(1, "Accounting firm leads", accounting)
	stale.SummaryAge = 5 * time.Minute
	h := newHarness(t, stale, live(2, "Invoicing app launch", invoicing))

	page := h.get(t, "/")

	row := rowOf(t, page, "Accounting firm leads</a>")
	if !strings.HasPrefix(row, `<tr class="muted">`) || !strings.Contains(row, "last heard 08:55") {
		t.Errorf("the stale row is not grey with its last-heard time:\n%s", row)
	}
	if !strings.Contains(row, "22 <span class=\"muted\">of 45</span>") {
		t.Errorf("the stale row lost its last figures:\n%s", row)
	}
	if fresh := rowOf(t, page, "Invoicing app launch</a>"); strings.Contains(fresh, "last heard") {
		t.Errorf("a fresh row says last heard:\n%s", fresh)
	}
}

func TestStoppedBotShowsDashesNotZeros(t *testing.T) {
	stopped := live(1, "Accounting firm leads", accounting)
	stopped.ContainerState = "exited"
	unreachable := live(2, "Invoicing app launch", invoicing)
	unreachable.Unreachable = true
	h := newHarness(t, stopped, unreachable)

	page := h.get(t, "/")

	for name, state := range map[string]string{"Accounting firm leads": "Stopped", "Invoicing app launch": "Not answering"} {
		row := rowOf(t, page, name+"</a>")
		if !strings.Contains(row, state) {
			t.Errorf("%s's row does not say %q:\n%s", name, state, row)
		}
		if strings.Count(row, "–") < 8 {
			t.Errorf("%s's row does not show dashes for its figures:\n%s", name, row)
		}
		for _, figure := range []string{">0<", "of 45", "$0.31", "48 MB", "2.1%"} {
			if strings.Contains(row, figure) {
				t.Errorf("%s's row shows %q:\n%s", name, figure, row)
			}
		}
	}
	if !strings.Contains(page, `<div class="v">–</div>`) {
		t.Error("the strip shows a figure for bots that cannot report one")
	}
}

func TestShortOfLeadsIsFlaggedAndLeadsTheFinding(t *testing.T) {
	short := live(2, "Invoicing app launch", func(s *fleetclient.Summary) {
		invoicing(s)
		s.LeadSupply.QualifiedWaiting, s.LeadSupply.CapacityTomorrow = 18, 51
	})
	h := newHarness(t, live(1, "Accounting firm leads", accounting), short)

	page := h.get(t, "/")

	if row := rowOf(t, page, "Invoicing app launch</a>"); !strings.Contains(row, `<span class="pill warn">Short</span>`) {
		t.Errorf("the short bot's row is not flagged:\n%s", row)
	}
	if row := rowOf(t, page, "Accounting firm leads</a>"); strings.Contains(row, "Short") {
		t.Errorf("a bot with enough leads is flagged:\n%s", row)
	}
	if !strings.Contains(page, `<p class="sub"><b>Invoicing app launch is short of leads.</b> It has 18 ready and room to send 51 tomorrow.`) {
		t.Error("the finding does not lead with the bot short of leads")
	}

	t.Run("something stopped comes first", func(t *testing.T) {
		stopped := live(3, "Studio audience", nil)
		stopped.ContainerState = "exited"
		h := newHarness(t, live(1, "Accounting firm leads", accounting), short, stopped)

		page := h.get(t, "/")

		if !strings.Contains(page, `<p class="sub"><b>Studio audience is stopped.</b>`) {
			t.Error("the finding does not lead with the stopped bot")
		}
	})

	t.Run("otherwise the count waiting on the owner", func(t *testing.T) {
		h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))

		page := h.get(t, "/")

		if !strings.Contains(page, `<p class="sub"><b>17 items are waiting on you across 2 bots.</b>`) {
			t.Error("the finding is not the count waiting on the owner")
		}
	})
}

func TestFreePlaceRowAndNoFormWhenFull(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))

	if page := h.get(t, "/"); !strings.Contains(page, "Add a bot. 3 places are free.") {
		t.Error("the Bots table does not offer the free places")
	}
	if page := h.get(t, "/bots/new"); !strings.Contains(page, `action="/bots"`) {
		t.Error("New bot offers no form while places are free")
	}

	var five []fleetapp.Slot
	for slot := 1; slot <= 5; slot++ {
		five = append(five, live(slot, "Bot "+string(rune('A'+slot-1)), nil))
	}
	full := newHarness(t, five...)

	if page := full.get(t, "/"); strings.Contains(page, "Add a bot.") {
		t.Error("the Bots table offers a place when all five are in use")
	}
	page := full.get(t, "/bots/new")
	if strings.Contains(page, `action="/bots"`) || !strings.Contains(page, "All 5 places are in use.") {
		t.Errorf("New bot does not say the fleet is full, or still offers the form:\n%s", page)
	}
}

func TestBotNameIsEscaped(t *testing.T) {
	bad := live(1, `<script>alert("name")</script>`, accounting)
	bad.Bot.Brief = `<img src=x onerror=alert("brief")>`
	h := newHarness(t, bad)

	for _, path := range []string{"/", "/bots/1", "/needs-you", "/resources", "/bots/new"} {
		page := h.get(t, path)
		if strings.Contains(page, `<script>alert`) || strings.Contains(page, `<img src=x`) {
			t.Errorf("%s writes the owner's text unescaped", path)
		}
		if !strings.Contains(page, "&lt;script&gt;alert(&#34;name&#34;)&lt;/script&gt;") {
			t.Errorf("%s does not show the bot's name escaped", path)
		}
	}
}

func TestRootRedirectsToWelcomeWithNoBots(t *testing.T) {
	h := newHarness(t)
	client := *h.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := client.Get(h.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/welcome" {
		t.Errorf("answer = %d to %q, want 303 to /welcome", resp.StatusCode, resp.Header.Get("Location"))
	}

	t.Run("not once a bot exists", func(t *testing.T) {
		h := newHarness(t, live(1, "Accounting firm leads", accounting))

		if page := h.get(t, "/"); !strings.Contains(page, "<h1>Fleet</h1>") {
			t.Error("the Fleet screen is not shown once a bot exists")
		}
	})
}
