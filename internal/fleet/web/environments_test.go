package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

func envState(slot int, name, containerState string, accounts ...fleet.Account) fleetapp.EnvironmentState {
	return fleetapp.EnvironmentState{
		Environment: fleet.Environment{
			Slot:      slot,
			Name:      name,
			Container: fmt.Sprintf("browser-%d", slot),
			CreatedAt: now.Add(-24 * time.Hour),
		},
		Accounts:  accounts,
		Container: containerState,
	}
}

func TestEnvironmentsScreenShowsStatesAndTurns(t *testing.T) {
	bot1 := live(1, "Web clients, Austin", func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
		s.SocialToday.Comments, s.SocialToday.Connects, s.SocialToday.Messages = 3, 1, 2
	})
	bot1.Bot.EnvSlot = 1
	bot2 := live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
		invoicing(s)
		s.Strategy.Approved = true
		s.SocialToday.Comments, s.SocialToday.Connects, s.SocialToday.Messages = 2, 1, 2
	})
	bot2.Bot.EnvSlot = 1
	bot3 := live(3, "Invoicing app launch", func(s *fleetclient.Summary) {
		invoicing(s)
		s.Strategy.Approved = true
	})
	bot3.Bot.EnvSlot = 2
	bot4 := live(4, "Clients for the pet clinic", func(s *fleetclient.Summary) {
		s.Strategy.Approved = false
	})
	bot4.Bot.EnvSlot = 3

	h := newHarness(t, bot1, bot2, bot3, bot4)
	e1 := envState(1, "Studio browser", "running", fleet.Account{
		Env: 1, Network: "linkedin", State: "live",
		TermsAcceptedAt: now.Add(-8 * 24 * time.Hour),
		SignedInAt:      now.Add(-8 * 24 * time.Hour),
		LiveAt:          now.Add(-7 * 24 * time.Hour),
	})
	e1.Held, e1.Holder = true, 2

	e2 := envState(2, "Founder browser", "running", fleet.Account{
		Env: 2, Network: "linkedin", State: "stopped", StopReason: "login",
		TermsAcceptedAt: now.Add(-5 * 24 * time.Hour),
		StoppedAt:       now.Add(-time.Hour),
	})

	e3 := envState(3, "Clinic browser", "running", fleet.Account{
		Env: 3, Network: "linkedin", State: "read_only",
		TermsAcceptedAt: now.Add(-2 * 24 * time.Hour),
		SignedInAt:      now.Add(-2 * time.Hour),
	})
	e3.Held, e3.Holder = true, 0

	e4 := envState(4, "Agency browser", "exited", fleet.Account{
		Env: 4, Network: "linkedin", State: "signed_out",
		TermsAcceptedAt: now.Add(-time.Hour),
	})

	h.app.envs = []fleetapp.EnvironmentState{e1, e2, e3, e4}
	h.app.samples["browser-1"] = []fleet.Sample{{At: now, Container: "browser-1", CPUMilli: 9, MemBytes: 310 << 20}}
	h.app.samples["browser-2"] = []fleet.Sample{{At: now, Container: "browser-2", CPUMilli: 2, MemBytes: 285 << 20}}
	h.app.samples["browser-3"] = []fleet.Sample{{At: now, Container: "browser-3", CPUMilli: 4, MemBytes: 290 << 20}}

	page := h.get(t, "/environments")

	// All four account states and turns appear in their rows.
	studio := rowOf(t, page, "Studio browser</a>")
	for _, want := range []string{
		`<span class="pill">Shared</span>`,
		`<span class="pill pos">Running</span>`,
		"310 MB", "0.9% CPU",
		"Web clients, Austin and Accounting firm leads",
		`<span class="pill pos">Live</span>`,
		// Day 7 from LiveAt: fleet.AccountCap gives 6 comments, 6 connects, 8 messages (integer division).
		"5 of 6 comments", "2 of 6 requests", "4 of 8 messages",
		"Bot 2&#39;s turn",
		`href="/environments/1"`,
	} {
		if !strings.Contains(studio, want) {
			t.Errorf("Studio browser row lacks %q:\n%s", want, studio)
		}
	}

	founder := rowOf(t, page, "Founder browser</a>")
	for _, want := range []string{
		`<span class="pill neg">Stopped: asked to sign in again</span>`,
		`<span class="pill">Free</span>`,
		`href="/environments/2/view"`,
	} {
		if !strings.Contains(founder, want) {
			t.Errorf("Founder browser row lacks %q:\n%s", want, founder)
		}
	}

	clinic := rowOf(t, page, "Clinic browser</a>")
	for _, want := range []string{
		`<span class="pill data">Reading only</span>`,
		"You&#39;re in the view",
	} {
		if !strings.Contains(clinic, want) {
			t.Errorf("Clinic browser row lacks %q:\n%s", want, clinic)
		}
	}

	agency := rowOf(t, page, "Agency browser</a>")
	for _, want := range []string{
		`<span class="pill">Stopped</span>`,
		"0 MB",
		`<span class="pill">Signed out</span>`,
		"Not used by a bot yet",
		`href="/environments/4/view"`,
	} {
		if !strings.Contains(agency, want) {
			t.Errorf("Agency browser row lacks %q:\n%s", want, agency)
		}
	}

	// CO-110 measured memory copy on the New environment form (not the old 280 to 320 MB).
	for _, want := range []string{"0 MB", "220 MB", "300 to 345 MB", "1 GB"} {
		if !strings.Contains(page, want) {
			t.Errorf("New environment memory copy lacks %q", want)
		}
	}
	if strings.Contains(page, "280 to 320 MB") {
		t.Error("New environment form still shows the outdated 280 to 320 MB copy")
	}
	// Plain words: no container names or ports on screen.
	for _, forbidden := range []string{"browser-1", "browser-2", "9222", "6080"} {
		if strings.Contains(page, forbidden) {
			t.Errorf("Environments screen exposes %q", forbidden)
		}
	}
}

func TestAddAccountRefusedWithoutTheBox(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting))
	h.app.envs = []fleetapp.EnvironmentState{envState(1, "Studio browser", "running")}

	// The page links LinkedIn's User Agreement with the date read.
	page := h.get(t, "/environments/1")
	for _, want := range []string{
		`https://www.linkedin.com/legal/user-agreement`,
		"1 December 2026",
		"3 November 2025",
		`name="accept_terms"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("environment page lacks %q", want)
		}
	}

	// Without the acceptance checkbox, the server refuses and adds nothing.
	resp := h.post(t, "/environments/1/accounts", url.Values{"network": {"linkedin"}}, h.srv.URL)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST without accept_terms = %d, want 400", resp.StatusCode)
	}
	body := readBody(t, resp)
	if !strings.Contains(body, "accept") {
		t.Errorf("refusal page does not explain why:\n%s", body)
	}
	if len(h.app.envs[0].Accounts) != 0 {
		t.Fatalf("an account was added without the terms box: %+v", h.app.envs[0].Accounts)
	}
	for _, call := range h.app.callLog() {
		if strings.HasPrefix(call, "add-account ") {
			t.Errorf("AddAccount was called despite unticked box: %q", call)
		}
	}

	// Even an explicit false value is refused.
	resp = h.post(t, "/environments/1/accounts", url.Values{"network": {"linkedin"}, "accept_terms": {"no"}}, h.srv.URL)
	if resp.StatusCode != http.StatusBadRequest || len(h.app.envs[0].Accounts) != 0 {
		t.Fatalf("POST with accept_terms=no was not refused: status %d, accounts %+v", resp.StatusCode, h.app.envs[0].Accounts)
	}

	// With the acceptance checkbox ticked, the account is added as signed_out.
	resp = h.post(t, "/environments/1/accounts", url.Values{"network": {"linkedin"}, "accept_terms": {"yes"}}, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST with accept_terms=yes = %d, want 303", resp.StatusCode)
	}
	if len(h.app.envs[0].Accounts) != 1 || h.app.envs[0].Accounts[0].State != "signed_out" {
		t.Fatalf("accounts after accepting terms = %+v, want linkedin signed_out", h.app.envs[0].Accounts)
	}
}

func TestSignInCheckAndGoLiveButtons(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting))
	h.app.envs = []fleetapp.EnvironmentState{
		envState(1, "Studio browser", "running", fleet.Account{
			Env: 1, Network: "linkedin", State: "signed_out",
			TermsAcceptedAt: now.Add(-time.Hour),
		}),
	}

	// 1. Signed out: Sign in links to /view, "I've signed in" posts /check, Go live absent.
	page := h.get(t, "/environments/1")
	if !strings.Contains(page, `href="/environments/1/view"`) {
		t.Error("signed-out account lacks Sign in link to /environments/1/view")
	}
	if !strings.Contains(page, `action="/environments/1/accounts/linkedin/check"`) {
		t.Error("signed-out account lacks I've signed in form")
	}
	if strings.Contains(page, `/accounts/linkedin/live`) || strings.Contains(page, ">Go live<") {
		t.Errorf("signed-out account must not offer Go live:\n%s", page)
	}

	// 2. Press "I've signed in" while still signed out: stays signed_out, Go live still absent.
	h.app.checkSignedIn = false
	resp := h.post(t, "/environments/1/accounts/linkedin/check", nil, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("check while signed out = %d, want 303", resp.StatusCode)
	}
	if h.app.envs[0].Accounts[0].State != "signed_out" {
		t.Fatalf("state = %q, want signed_out", h.app.envs[0].Accounts[0].State)
	}

	// 3. Sign in succeeds -> moves to read_only -> Go live is now offered!
	h.app.checkSignedIn = true
	resp = h.post(t, "/environments/1/accounts/linkedin/check", nil, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("check once signed in = %d, want 303", resp.StatusCode)
	}
	page = h.get(t, resp.Header.Get("Location"))
	if !strings.Contains(page, `<span class="pill data">Reading only</span>`) {
		t.Errorf("page after sign-in check does not show Reading only:\n%s", page)
	}
	if !strings.Contains(page, `action="/environments/1/accounts/linkedin/live"`) || !strings.Contains(page, ">Go live<") {
		t.Errorf("Reading only account does not offer Go live:\n%s", page)
	}

	// 4. Press Go live -> moves to live -> Go live button is absent again!
	resp = h.post(t, "/environments/1/accounts/linkedin/live", nil, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("Go live = %d, want 303", resp.StatusCode)
	}
	page = h.get(t, resp.Header.Get("Location"))
	if !strings.Contains(page, `<span class="pill pos">Live</span>`) {
		t.Errorf("page after Go live does not show Live:\n%s", page)
	}
	if strings.Contains(page, `/accounts/linkedin/live`) || strings.Contains(page, ">Go live<") {
		t.Errorf("Live account must not offer Go live:\n%s", page)
	}

	// 5. Stopped account: shows reason in plain words and steps back, Go live absent.
	for reason, wantText := range map[string]string{
		"login":        "asked to sign in again",
		"verification": "asked for a verification step",
		"warning":      "showed an unusual-activity warning",
		"page_changed": "page layout was not recognised",
	} {
		t.Run("stopped/"+reason, func(t *testing.T) {
			h.app.envs[0].Accounts[0].State = "stopped"
			h.app.envs[0].Accounts[0].StopReason = reason
			h.app.envs[0].Accounts[0].StoppedAt = now.Add(-30 * time.Minute)

			page := h.get(t, "/environments/1")
			if !strings.Contains(page, wantText) {
				t.Errorf("stopped (%s) page lacks %q:\n%s", reason, wantText, page)
			}
			if !strings.Contains(page, "Two steps to bring this account back") {
				t.Errorf("stopped (%s) page lacks steps back", reason)
			}
			if strings.Contains(page, `/accounts/linkedin/live`) || strings.Contains(page, ">Go live<") {
				t.Errorf("stopped (%s) account must not offer Go live", reason)
			}
		})
	}
}

func TestBotChoosesItsBrowser(t *testing.T) {
	bot1 := live(1, "Web clients, Austin", accounting)
	bot1.Bot.EnvSlot = 1
	bot2 := live(2, "Accounting firm leads", invoicing)
	h := newHarness(t, bot1, bot2)
	h.app.envs = []fleetapp.EnvironmentState{envState(1, "Studio browser", "running")}

	// 1. Choose "own": creates a new environment named after Bot 2 and assigns it.
	resp := h.post(t, "/bots/2/environment", url.Values{"environment": {"own"}}, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST own = %d, want 303", resp.StatusCode)
	}
	if len(h.app.envs) != 2 || h.app.envs[1].Name != "Accounting firm leads" {
		t.Fatalf("envs after choosing own = %+v, want new env named after Bot 2", h.app.envs)
	}
	if h.app.slots[1].Bot.EnvSlot != 2 {
		t.Fatalf("bot 2 EnvSlot = %d, want 2", h.app.slots[1].Bot.EnvSlot)
	}

	// 2. Choose another bot's environment (shared: env 1): Bot 2 now shares Studio browser.
	resp = h.post(t, "/bots/2/environment", url.Values{"environment": {"1"}}, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST shared = %d, want 303", resp.StatusCode)
	}
	if h.app.slots[1].Bot.EnvSlot != 1 {
		t.Fatalf("bot 2 EnvSlot = %d, want 1", h.app.slots[1].Bot.EnvSlot)
	}
	botPage := h.get(t, "/bots/2")
	if !strings.Contains(botPage, "Studio browser") || !strings.Contains(botPage, `<span class="pill">Shared</span>`) {
		t.Errorf("bot 2 page does not show shared Studio browser:\n%s", botPage)
	}

	// 3. Choose "none": Bot 2 uses no environment.
	resp = h.post(t, "/bots/2/environment", url.Values{"environment": {"none"}}, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST none = %d, want 303", resp.StatusCode)
	}
	if h.app.slots[1].Bot.EnvSlot != 0 {
		t.Fatalf("bot 2 EnvSlot = %d, want 0", h.app.slots[1].Bot.EnvSlot)
	}
	botPage = h.get(t, "/bots/2")
	if !strings.Contains(botPage, "No browser yet.") {
		t.Errorf("bot 2 page after choosing none lacks 'No browser yet.'")
	}
}

func TestSharedEnvironmentResourcesShownOnce(t *testing.T) {
	bot1 := live(1, "Web clients, Austin", func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
		s.Today.Posts = 3
		s.SocialToday.Comments, s.SocialToday.Connects, s.SocialToday.Messages = 3, 1, 2
	})
	bot1.Bot.EnvSlot = 1
	bot1.Resources = &fleet.Sample{At: now, Container: "bot-1", CPUMilli: 21, MemBytes: 48 << 20}

	bot2 := live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
		invoicing(s)
		s.Strategy.Approved = true
		s.SocialToday.Comments, s.SocialToday.Connects, s.SocialToday.Messages = 2, 1, 2
	})
	bot2.Bot.EnvSlot = 1
	bot2.Resources = &fleet.Sample{At: now, Container: "bot-2", CPUMilli: 38, MemBytes: 52 << 20}

	bot3 := live(3, "Invoicing app launch", func(s *fleetclient.Summary) {
		invoicing(s)
		s.Strategy.Approved = true
		s.Today.Posts = 2
		s.SocialToday.Comments = 1
	})
	bot3.Bot.EnvSlot = 2
	bot3.Resources = &fleet.Sample{At: now, Container: "bot-3", CPUMilli: 12, MemBytes: 44 << 20}

	h := newHarness(t, bot1, bot2, bot3)
	h.app.envs = []fleetapp.EnvironmentState{
		envState(1, "Studio browser", "running", fleet.Account{Env: 1, Network: "linkedin", State: "live", LiveAt: now.Add(-7 * 24 * time.Hour)}),
		envState(2, "Founder browser", "running", fleet.Account{Env: 2, Network: "linkedin", State: "live", LiveAt: now.Add(-7 * 24 * time.Hour)}),
	}
	h.app.samples["fleet"] = []fleet.Sample{{At: now, Container: "fleet", CPUMilli: 4, MemBytes: 38 << 20}}
	h.app.samples["bot-1"] = []fleet.Sample{{At: now, Container: "bot-1", CPUMilli: 21, MemBytes: 48 << 20}}
	h.app.samples["bot-2"] = []fleet.Sample{{At: now, Container: "bot-2", CPUMilli: 38, MemBytes: 52 << 20}}
	h.app.samples["bot-3"] = []fleet.Sample{{At: now, Container: "bot-3", CPUMilli: 12, MemBytes: 44 << 20}}
	h.app.samples["browser-1"] = []fleet.Sample{{At: now, Container: "browser-1", CPUMilli: 9, MemBytes: 310 << 20}}
	h.app.samples["browser-2"] = []fleet.Sample{{At: now, Container: "browser-2", CPUMilli: 2, MemBytes: 285 << 20}}

	fleetPage := h.get(t, "/")

	// 1. In the Bots table:
	// - Bot 1 and Bot 2 share Studio browser: each shows its own memory + "+ shared", not 358 MB / 362 MB.
	r1 := rowOf(t, fleetPage, "Web clients, Austin</a>")
	if !strings.Contains(r1, "48 MB") || !strings.Contains(r1, "&#43; shared") || strings.Contains(r1, "358 MB") {
		t.Errorf("Bot 1 row should show own 48 MB + shared, not doubled:\n%s", r1)
	}
	r2 := rowOf(t, fleetPage, "Accounting firm leads</a>")
	if !strings.Contains(r2, "52 MB") || !strings.Contains(r2, "&#43; shared") || strings.Contains(r2, "362 MB") {
		t.Errorf("Bot 2 row should show own 52 MB + shared, not doubled:\n%s", r2)
	}
	// - Shared Studio browser appears ONCE in the Bots table, marked Shared, with 0.9% and 310 MB.
	botsSection := fleetPage[strings.Index(fleetPage, "<h2>Bots</h2>"):strings.Index(fleetPage, "<h2>Needs you</h2>")]
	if n := strings.Count(botsSection, "Studio browser</a>"); n != 1 {
		t.Errorf("Studio browser appears %d times in Bots table, want 1:\n%s", n, botsSection)
	}
	sharedRow := rowOf(t, botsSection, "Studio browser</a>")
	for _, want := range []string{`<span class="pill">Shared</span>`, "0.9%", "310 MB", "5 comments"} {
		if !strings.Contains(sharedRow, want) {
			t.Errorf("Shared Studio browser row lacks %q:\n%s", want, sharedRow)
		}
	}
	// - Bot 3 has its OWN exclusive Founder browser: shows combined CPU (1.4%) and Memory (329 MB = 44 + 285 MB).
	r3 := rowOf(t, fleetPage, "Invoicing app launch</a>")
	for _, want := range []string{"1.4%", "329 MB", "44 &#43; 285 MB"} {
		if !strings.Contains(r3, want) {
			t.Errorf("Bot 3 row with own browser lacks %q:\n%s", want, r3)
		}
	}

	// 2. Today's work on Fleet shows SocialToday.
	for _, want := range []string{"6 comments", "2 requests", "4 messages"} {
		if !strings.Contains(fleetPage, want) {
			t.Errorf("Fleet Today's work lacks %q", want)
		}
	}

	// 3. Whole stack total counts Studio browser ONCE:
	// CPU = 0.4 + 2.1 + 3.8 + 1.2 + 0.9 + 0.2 = 8.6%
	// Mem = 38 + 48 + 52 + 44 + 310 + 285 = 777 MB (NOT 777 + 310 = 1087 MB!)
	totalRow := rowOf(t, fleetPage, "Whole stack")
	for _, want := range []string{"8.6%", "777 MB"} {
		if !strings.Contains(totalRow, want) {
			t.Errorf("Whole stack row lacks %q (shared browser may be double-counted):\n%s", want, totalRow)
		}
	}

	// 4. Bot 2's page shows its own container + Studio browser marked Shared, combined 4.7% / 362 MB, and SocialToday.
	bot2Page := h.get(t, "/bots/2")
	for _, want := range []string{
		"4.7%", "362 MB", "52 MB bot &#43; 310 MB shared browser",
		`<span class="pill">Shared</span>`, "Studio browser",
		"2 comments", "1 request", "2 messages",
	} {
		if !strings.Contains(bot2Page, want) {
			t.Errorf("Bot 2 page lacks %q:\n%s", want, bot2Page)
		}
	}
	// Plain words: no browser-1/browser-2 on either page.
	for _, forbidden := range []string{"browser-1", "browser-2"} {
		if strings.Contains(fleetPage, forbidden) || strings.Contains(bot2Page, forbidden) {
			t.Errorf("screen exposes container name %q", forbidden)
		}
	}
}

func TestNeedsYouListsAStoppedAccount(t *testing.T) {
	bot1 := live(1, "Invoicing app launch", func(s *fleetclient.Summary) {
		invoicing(s)
		s.Strategy.Approved = true
	})
	bot1.Bot.EnvSlot = 1
	bot2 := live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
	})
	bot2.Bot.EnvSlot = 2

	h := newHarness(t, bot1, bot2)
	h.app.envs = []fleetapp.EnvironmentState{
		// Used by bot 1 and stopped -> MUST appear in Needs you.
		envState(1, "Founder browser", "running", fleet.Account{
			Env: 1, Network: "linkedin", State: "stopped", StopReason: "verification",
			StoppedAt: now.Add(-30 * time.Minute),
		}),
		// Used by bot 2 and live -> must NOT appear.
		envState(2, "Studio browser", "running", fleet.Account{
			Env: 2, Network: "linkedin", State: "live", LiveAt: now.Add(-24 * time.Hour),
		}),
		// Unused by any bot and stopped -> must NOT appear!
		envState(3, "Unused browser", "exited", fleet.Account{
			Env: 3, Network: "linkedin", State: "stopped", StopReason: "login",
			StoppedAt: now.Add(-time.Hour),
		}),
	}

	for name, path := range map[string]string{"Fleet": "/", "Needs you": "/needs-you"} {
		page := h.get(t, path)
		section := page
		if path == "/" {
			section = page[strings.Index(page, "<h2>Needs you</h2>"):strings.Index(page, "<h2>Memory used")]
		}
		if !strings.Contains(section, "LinkedIn stopped: asked for a verification step") {
			t.Errorf("%s lacks the stopped account item:\n%s", name, section)
		}
		if !strings.Contains(section, "Founder browser") || !strings.Contains(section, `href="/environments/1"`) {
			t.Errorf("%s stopped account item lacks environment name or link:\n%s", name, section)
		}
		if strings.Contains(section, "Unused browser") {
			t.Errorf("%s listed a stopped account from an unused environment:\n%s", name, section)
		}
	}

	// Stopped account is most urgent (listed before regular replies and approvals).
	needsPage := h.get(t, "/needs-you")
	stoppedIdx := strings.Index(needsPage, "LinkedIn stopped: asked for a verification step")
	repliesIdx := strings.Index(needsPage, "2 replies to answer")
	if stoppedIdx < 0 || repliesIdx < 0 || stoppedIdx > repliesIdx {
		t.Errorf("stopped account should precede replies: stopped=%d replies=%d", stoppedIdx, repliesIdx)
	}
}

func TestCreateAndArchiveEnvironment(t *testing.T) {
	bot1 := live(1, "Web clients, Austin", accounting)
	bot1.Bot.EnvSlot = 1
	h := newHarness(t, bot1)
	h.app.envs = []fleetapp.EnvironmentState{
		envState(1, "Studio browser", "running"),
	}

	// Creating an environment via POST /environments creates slot 2 and redirects to /environments/2.
	resp := h.post(t, "/environments", url.Values{"name": {"Texas clinics browser"}}, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/environments/2") {
		t.Fatalf("POST /environments = %d to %q, want 303 to /environments/2", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(h.app.envs) != 2 || h.app.envs[1].Name != "Texas clinics browser" {
		t.Fatalf("envs = %+v, want Texas clinics browser in slot 2", h.app.envs)
	}

	// Empty name is refused with 400.
	resp = h.post(t, "/environments", url.Values{"name": {"   "}}, h.srv.URL)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /environments with empty name = %d, want 400", resp.StatusCode)
	}

	// Archiving an in-use environment is refused, and its page disables Archive.
	inUsePage := h.get(t, "/environments/1")
	if strings.Contains(inUsePage, `action="/environments/1/archive"`) {
		t.Error("in-use environment page should not render an active archive form")
	}
	resp = h.post(t, "/environments/1/archive", nil, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "failed=archive-in-use") {
		t.Fatalf("POST archive in-use = %d to %q, want 303 with failed=archive-in-use", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Archiving an unused environment succeeds and redirects to /environments.
	unusedPage := h.get(t, "/environments/2")
	if !strings.Contains(unusedPage, `action="/environments/2/archive"`) {
		t.Error("unused environment page lacks archive form")
	}
	resp = h.post(t, "/environments/2/archive", nil, h.srv.URL)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/environments?") {
		t.Fatalf("POST archive unused = %d to %q, want 303 to /environments", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(h.app.envs) != 1 {
		t.Fatalf("envs after archive = %+v, want 1 remaining", h.app.envs)
	}
}

func TestEnvironmentRoutesEnforceOriginAndGate(t *testing.T) {
	app := &fakeApp{
		slots:   []fleetapp.Slot{live(1, "Accounting firm leads", accounting)},
		samples: map[string][]fleet.Sample{},
		envs: []fleetapp.EnvironmentState{
			envState(1, "Studio browser", "running", fleet.Account{Env: 1, Network: "linkedin", State: "read_only"}),
		},
	}
	const key = "owner-secret-key"
	srv := httptest.NewServer(web.New(app, clock.NewFake(now), web.Keys{Fleet: key}, nil))
	t.Cleanup(srv.Close)

	// Without the owner cookie, every GET and POST is refused by web.Gate (403).
	for _, path := range []string{"/environments", "/environments/1"} {
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s without owner key = %d, want 403", path, resp.StatusCode)
		}
	}

	// With the owner cookie but a wrong or missing Origin, every new POST is refused (403).
	posts := []string{
		"/environments",
		"/environments/1/archive",
		"/environments/1/accounts",
		"/environments/1/accounts/linkedin/check",
		"/environments/1/accounts/linkedin/live",
		"/bots/1/environment",
	}
	for _, path := range posts {
		for _, origin := range []string{"http://evil.example", ""} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, strings.NewReader("name=x&network=linkedin&accept_terms=yes&environment=own"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin)
			req.AddCookie(&http.Cookie{Name: dashboard.OwnerCookie, Value: key})
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatalf("POST %s: %v", path, err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST %s from origin %q = %d, want 403", path, origin, resp.StatusCode)
			}
		}
	}
	if calls := app.callLog(); len(calls) != 0 {
		t.Errorf("forbidden POSTs reached the app: %v", calls)
	}
}

func TestEnvironmentNameIsEscapedAndRampUsesAccountCap(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", accounting))
	h.app.envs = []fleetapp.EnvironmentState{
		envState(1, `<script>alert("env")</script>`, "running", fleet.Account{
			Env: 1, Network: "linkedin", State: "live",
			TermsAcceptedAt: now.Add(-5 * 24 * time.Hour),
			SignedInAt:      now.Add(-5 * 24 * time.Hour),
			LiveAt:          now.Add(-3 * 24 * time.Hour),
		}),
	}
	for _, path := range []string{"/environments", "/environments/1", "/bots/1"} {
		page := h.get(t, path)
		if strings.Contains(page, `<script>alert`) {
			t.Errorf("%s rendered environment name unescaped", path)
		}
		if !strings.Contains(page, "&lt;script&gt;alert(&#34;env&#34;)&lt;/script&gt;") {
			t.Errorf("%s lacks escaped environment name", path)
		}
	}

	// Verify ramp caps match fleet.AccountCap exactly (day 3: comment=3, connect=3, message=4).
	liveAt := now.Add(-3 * 24 * time.Hour)
	wantComment := fleet.AccountCap("linkedin", "comment", liveAt, now)
	wantConnect := fleet.AccountCap("linkedin", "connect", liveAt, now)
	wantMessage := fleet.AccountCap("linkedin", "message", liveAt, now)
	page := h.get(t, "/environments/1")
	for _, want := range []string{
		fmt.Sprintf("of %d", wantComment),
		fmt.Sprintf("of %d", wantConnect),
		fmt.Sprintf("of %d", wantMessage),
	} {
		if !strings.Contains(page, want) {
			t.Errorf("environment ramp table lacks %q:\n%s", want, page)
		}
	}
	if !slices.Equal([]int{wantComment, wantConnect, wantMessage}, []int{3, 3, 4}) {
		t.Errorf("sanity check on AccountCap day 3 = %d, %d, %d", wantComment, wantConnect, wantMessage)
	}
}
