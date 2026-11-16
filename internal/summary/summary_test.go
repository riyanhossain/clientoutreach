package summary_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSummaryCountsToday(t *testing.T) {
	e := newEnv(t)
	today := t0.Add(-time.Hour)
	a := e.lead(t, "Example Dental", "example.com", "contacted", today)
	e.lead(t, "Example Bakery", "example.net", "found", today)
	e.lead(t, "Example Florist", "example.org", "found", yesterday)
	e.send(t, a, today, today)
	e.send(t, a, today, today.Add(time.Minute))
	e.send(t, a, yesterday, yesterday)
	e.send(t, a, today, time.Time{}) // not confirmed yet
	e.message(t, a, "in", "received", "info@example.com", "interested", today)
	e.message(t, a, "in", "received", "info@example.com", "question", today)
	e.message(t, a, "in", "received", "info@example.com", "interested", yesterday)

	got := e.now(t).Today

	// The ramp has not started, so today's first-contact cap is its start value.
	if got.LeadsFound != 2 || got.EmailsSent != 2 || got.EmailCapacity != 5 || got.Replies != 2 || got.Positive != 1 {
		t.Errorf("Today = %+v, want 2 found, 2 sent, capacity 5, 2 replies, 1 positive", got)
	}
}

func TestSummaryCountsPositiveRepliesOver30Days(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "positive", t0.AddDate(0, 0, -40))
	e.message(t, l, "in", "received", "info@example.com", "interested", t0.Add(-time.Hour))
	e.message(t, l, "in", "received", "info@example.com", "interested", t0.AddDate(0, 0, -20))
	e.message(t, l, "in", "received", "info@example.com", "interested", t0.AddDate(0, 0, -31))

	if got := e.now(t).Positive30d; got != 2 {
		t.Errorf("Positive30d = %d, want 2", got)
	}
}

func TestSummaryNeedsYou(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "replied", yesterday)
	item := func(kind, status string, urgent int, snoozedUntil any) {
		e.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, snoozed_until, created_at)
			VALUES (?, ?, ?, ?, '', ?, ?)`, kind, l, urgent, status, snoozedUntil, store.Ms(yesterday))
	}
	item("sequence", "pending", 0, nil)
	item("reply", "pending", 1, nil)
	item("reply", "snoozed", 0, store.Ms(t0.Add(-time.Minute))) // due again
	item("sequence", "snoozed", 0, store.Ms(t0.Add(time.Hour))) // still snoozed
	item("reply", "approved", 0, nil)
	for _, read := range []any{nil, nil, store.Ms(t0)} {
		e.exec(t, `INSERT INTO alerts (at, kind, title, body, read_at) VALUES (?, 'budget', 'Budget', '', ?)`,
			store.Ms(yesterday), read)
	}
	e.send(t, l, t0.Add(-10*time.Minute), time.Time{}) // outcome unknown
	e.send(t, l, t0.Add(-30*time.Second), time.Time{}) // still in flight

	got := e.now(t).NeedsYou

	if got.Approvals != 3 || got.Urgent != 1 || got.Replies != 2 || got.Alerts != 2 || got.UnresolvedSends != 1 {
		t.Errorf("NeedsYou = %+v, want 3 approvals, 1 urgent, 2 replies, 2 alerts, 1 unresolved send", got)
	}
}

func TestSummaryTokensAndCost(t *testing.T) {
	e := newEnv(t)
	e.set(t, "llm_daily_budget_micros", int64(2_500_000))
	call := func(at time.Time, in, out, micros int64) {
		e.exec(t, `INSERT INTO llm_calls (at, task, model, prompt_id, prompt_version, input_tokens, output_tokens,
			cost_micros, duration_ms, status, error) VALUES (?, 'score', 'example/model', 'score', 1, ?, ?, ?, 0, 'ok', '')`,
			store.Ms(at), in, out, micros)
	}
	call(t0.Add(-time.Hour), 100, 50, 2_000)
	call(t0.Add(-2*time.Hour), 200, 70, 3_000)
	call(yesterday, 999, 999, 10_000)
	call(t0.AddDate(0, 0, -40), 999, 999, 70_000)

	got := e.now(t)

	if got.TokensToday.In != 300 || got.TokensToday.Out != 120 {
		t.Errorf("TokensToday = %+v, want 300 in, 120 out", got.TokensToday)
	}
	if got.CostTodayMicros != 5_000 || got.Cost30dMicros != 15_000 || got.BudgetMicros != 2_500_000 {
		t.Errorf("cost today %d, 30 days %d, budget %d; want 5000, 15000, 2500000",
			got.CostTodayMicros, got.Cost30dMicros, got.BudgetMicros)
	}
}

func TestSummaryLeadSupply(t *testing.T) {
	e := newEnv(t)
	// Day 13 of the default 21-day ramp from 5 to 20: tomorrow's cap is 15.
	e.set(t, "ramp_started_at", t0.AddDate(0, 0, -13))
	e.lead(t, "Example Dental", "example.com", "qualified", yesterday)
	e.lead(t, "Example Bakery", "example.net", "qualified", yesterday)
	enrolled := e.lead(t, "Example Florist", "example.org", "qualified", yesterday)
	e.lead(t, "Example Garage", "example.edu", "found", yesterday)
	campaign := e.exec(t, `INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES ('Dentists', 'A', 'osm', '{}', 'email', '[]', 5, 50, 'active', 0)`)
	variant := e.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'A', '', 1)`, campaign)
	e.exec(t, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at)
		VALUES (?, ?, ?, 'drafting', '', 0, 0)`, enrolled, campaign, variant)

	got := e.now(t).LeadSupply

	if got.QualifiedWaiting != 2 || got.CapacityTomorrow != 15 {
		t.Errorf("LeadSupply = %+v, want 2 waiting, capacity 15 tomorrow", got)
	}
}

func TestSummarySenders(t *testing.T) {
	cases := []struct {
		name                     string
		setUp                    func(t *testing.T, e *env)
		healthy, ramping, paused int
	}{
		{"email never turned on", func(*testing.T, *env) {}, 0, 0, 0},
		{"email on and ramping", func(t *testing.T, e *env) { e.resume(t) }, 0, 1, 0},
		{"email on after the ramp", func(t *testing.T, e *env) {
			e.set(t, "ramp_started_at", t0.AddDate(0, 0, -30))
			e.resume(t)
		}, 1, 0, 0},
		{"email stopped", func(t *testing.T, e *env) {
			e.resume(t)
			if err := e.guard.StopChannel(t.Context(), "email", "bounces"); err != nil {
				t.Fatalf("StopChannel: %v", err)
			}
		}, 0, 0, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.setUp(t, e)

			got := e.now(t).Senders

			if got.Healthy != c.healthy || got.Ramping != c.ramping || got.Paused != c.paused {
				t.Errorf("Senders = %+v, want %d healthy, %d ramping, %d paused", got, c.healthy, c.ramping, c.paused)
			}
		})
	}
}

func (e *env) resume(t *testing.T) {
	t.Helper()
	if err := e.guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("ResumeChannel: %v", err)
	}
}

func TestSummaryStateNameAndGoal(t *testing.T) {
	e := newEnv(t)
	if err := e.settings.SetBot(t.Context(), "Dentists in Austin", "get_signups"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}
	e.exec(t, `INSERT INTO uptime_spans (started_at, last_seen_at) VALUES (?, ?)`,
		store.Ms(yesterday), store.Ms(yesterday))
	e.exec(t, `INSERT INTO uptime_spans (started_at, last_seen_at) VALUES (?, ?)`,
		store.Ms(t0.Add(-time.Hour)), store.Ms(t0))

	running := e.now(t)
	e.set(t, "paused", true)
	paused := e.now(t)

	if running.Name != "Dentists in Austin" || running.Goal != "get_signups" {
		t.Errorf("name, goal = %q, %q", running.Name, running.Goal)
	}
	if !running.StartedAt.Equal(t0.Add(-time.Hour)) {
		t.Errorf("StartedAt = %v, want the newest run's start %v", running.StartedAt, t0.Add(-time.Hour))
	}
	if running.State != "running" || paused.State != "paused" {
		t.Errorf("states = %q then %q, want running then paused", running.State, paused.State)
	}
}

func TestSummarySetupNeedsKeyModelsAndMailbox(t *testing.T) {
	models := map[string]string{"score": "example/model", "draft": "example/model"}
	cases := []struct {
		name          string
		secrets       config.Secrets
		models        map[string]string
		model, sender bool
	}{
		{"nothing set", config.Secrets{}, map[string]string{}, false, false},
		{"key without models", config.Secrets{OpenRouterAPIKey: "sk-example"}, map[string]string{}, false, false},
		{"models without key", config.Secrets{}, models, false, false},
		{"key and models", config.Secrets{OpenRouterAPIKey: "sk-example"}, models, true, false},
		{"address without password", config.Secrets{EmailAddress: "owner@example.com"}, map[string]string{}, false, false},
		{"address and password", config.Secrets{EmailAddress: "owner@example.com", EmailAppPassword: "example"},
			map[string]string{}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.secrets = c.secrets
			e.set(t, "llm_models", c.models)

			got := e.now(t).Setup

			if got.Model != c.model || got.Sender != c.sender {
				t.Errorf("Setup = %+v, want model %v, sender %v", got, c.model, c.sender)
			}
		})
	}
}

func TestSummarySetupReflectsStore(t *testing.T) {
	const address = "outreach@example.com"
	models := map[string]string{"score": "example/model", "draft": "example/model"}
	onScreen := settings.Mailbox{Way: "gmail", Address: address, Login: address,
		IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"}
	cases := []struct {
		name          string
		file          config.Secrets
		storeKey      bool   // the model key is set on screen
		baseURL       string // "" keeps OpenRouter's
		mailbox       settings.Mailbox
		storePassword bool // a password is kept for the on-screen address
		model, sender bool
	}{
		{name: "key set on screen", storeKey: true, model: true},
		{name: "local provider needs no key", baseURL: "http://localhost:11434/v1", model: true},
		{name: "mailbox and password set on screen", mailbox: onScreen, storePassword: true, sender: true},
		{name: "mailbox set on screen without its password", mailbox: onScreen,
			file: config.Secrets{EmailAddress: "old@example.com", EmailAppPassword: "example"}},
		{name: "on-screen mailbox keeps the file's password for the same address", mailbox: onScreen,
			file: config.Secrets{EmailAddress: address, EmailAppPassword: "example"}, sender: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.secrets = c.file
			e.set(t, "llm_models", models)
			e.set(t, "mailbox", c.mailbox)
			if c.baseURL != "" {
				e.set(t, "llm_base_url", c.baseURL)
			}
			if c.storeKey {
				if err := e.store.Set("model_key", "sk-example"); err != nil {
					t.Fatalf("setting the key: %v", err)
				}
			}
			if c.storePassword {
				if err := e.store.Set(secrets.Name("mailbox:"+address), "example"); err != nil {
					t.Fatalf("setting the password: %v", err)
				}
			}

			got := e.now(t).Setup

			if got.Model != c.model || got.Sender != c.sender {
				t.Errorf("Setup = %+v, want model %v, sender %v", got, c.model, c.sender)
			}
		})
	}
}

func TestSummaryLastErrorIsTheNewestIn24Hours(t *testing.T) {
	e := newEnv(t)
	e.action(t, "job.dead", "", "boom", `{"kind":"sitecheck.run"}`, t0.Add(-25*time.Hour))
	if got := e.now(t).LastError; got != nil {
		t.Fatalf("LastError = %+v, want nil when the only error is older than 24 hours", got)
	}

	e.action(t, "job.dead", "", "boom", `{"kind":"lead.score"}`, t0.Add(-3*time.Hour))
	e.action(t, "channel.stopped", "email", "bounces", `{}`, t0.Add(-2*time.Hour))
	e.action(t, "job.failed", "", "boom", `{"kind":"lead.score"}`, t0.Add(-time.Hour))
	got := e.now(t).LastError

	if got == nil || !got.At.Equal(t0.Add(-2*time.Hour)) || !strings.Contains(got.Text, "email") {
		t.Errorf("LastError = %+v, want the channel.stopped at %v naming the email channel", got, t0.Add(-2*time.Hour))
	}
}

func TestSummaryCarriesNoPersonalData(t *testing.T) {
	const address, business, domain = "owner@example.com", "Example Dental Studio", "exampledental.example"
	e := newEnv(t)
	e.secrets = config.Secrets{OpenRouterAPIKey: "sk-example", EmailAddress: address, EmailAppPassword: "example"}
	l := e.lead(t, business, domain, "replied", t0.Add(-time.Hour))
	e.message(t, l, "in", "received", address, "interested", t0.Add(-time.Hour))
	e.action(t, "job.dead", "", "smtp: 550 "+address+" at "+business+" rejected",
		`{"kind":"message.send","to":"`+address+`"}`, t0.Add(-2*time.Hour))
	e.action(t, "channel.stopped", "email", "login failed for "+address, `{}`, t0.Add(-time.Hour))

	s := e.now(t)
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("encoding the summary: %v", err)
	}

	if s.LastError == nil {
		t.Fatal("LastError is nil; the test needs an error to check")
	}
	for _, personal := range []string{address, business, domain, "sk-example"} {
		if strings.Contains(string(raw), personal) {
			t.Errorf("the summary carries %q: %s", personal, raw)
		}
	}
}
