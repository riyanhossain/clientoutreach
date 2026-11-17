package drafting_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// t0 is Monday 16 November 2026 at 10:00 UTC.
var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

const (
	leadDomain  = "exampledental.example.com"
	ownAddress  = "hello@exampledental.example.com"
	variantText = "Lead with the cost of losing mobile visitors."
)

// findings is the stored site check every test lead has.
var findings = []map[string]string{
	{"Code": "no_https", "Detail": "The site is served over plain http"},
	{"Code": "slow", "Detail": "The home page took 6200 ms to load"},
}

// profile is complete, so the profile gate lets drafting through.
var profile = settings.OwnerProfile{
	Name: "Sam Owner", BusinessName: "Owner Studio", BusinessAddress: "1 Example Street, Austin, TX",
	BookingURL:   "https://cal.example.net/sam",
	Services:     []string{"Website redesign"},
	Technologies: []string{"Go", "React"},
	Portfolio:    []settings.PortfolioItem{{Title: "Clinic site", URL: "https://work.example.net/clinic", Summary: "A dental clinic site"}},
	PriceRanges:  []settings.PriceRange{{Service: "Website redesign", From: 1500, To: 4000, Currency: "USD"}},
	Availability: "Two projects a month",
	ToneExamples: []string{"Plain and friendly."},
}

// env is a drafting service over a fresh database with one lead enrolled in
// a three-step email campaign, still in drafting.
type env struct {
	db         *sql.DB
	settings   *settings.Store
	log        *actionlog.Log
	messages   *message.Store
	approvals  *approval.Service
	campaigns  *campaign.Service
	llm        *llmtest.Fake
	svc        *drafting.Service
	newService func(llm.Client) *drafting.Service
	leadID     int64
	enrollment campaign.Enrollment
}

// identity is one email identity of the test lead.
type identity struct {
	value     string
	published bool
}

// newEnv enrols a lead with the given email identities and queues replies on
// the fake model.
func newEnv(t *testing.T, ids []identity, replies ...string) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	l := actionlog.New(db, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	ld := leads.New(db, l, c)
	cs := campaign.New(db, st, ld, safety.New(db, st, l, n, c), l, c)
	e := env{db: db, settings: st, log: l, messages: message.New(db, c), approvals: approval.New(db, st, l, c),
		campaigns: cs, llm: llmtest.NewFake(replies...)}
	e.newService = func(lc llm.Client) *drafting.Service {
		return drafting.New(db, lc, st, cs, ld, e.messages, e.approvals, n, l, c)
	}
	e.svc = e.newService(e.llm)

	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	if err := st.SetProfile(t.Context(), profile); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	cp, err := cs.Save(t.Context(), campaign.Campaign{Name: "Dentists", Segment: "A", Source: "manual",
		Channel: "email", Countries: []string{"US"}, DailyCap: 10, Status: "active"}, nil,
		[]campaign.Variant{{Name: "mobile", Brief: variantText, Active: true}})
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	e.leadID = e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score,
		score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Dental', ?, ?, 'US', 'Austin', 'A', 'qualified', 80, '', 'manual', 'x', 0, 0)`,
		"https://"+leadDomain, leadDomain)
	for _, id := range ids {
		e.exec(t, `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
			VALUES (?, 'email', 'email', ?, ?, ?)`, e.leadID, id.value, strings.ToLower(id.value), id.published)
	}
	fj, err := json.Marshal(findings)
	if err != nil {
		t.Fatalf("encoding findings: %v", err)
	}
	e.exec(t, `INSERT INTO site_checks (lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
		VALUES (?, 0, ?, 200, 6200, ?, ?)`, e.leadID, "http://"+leadDomain+"/home", string(fj),
		`["`+ownAddress+`"]`)
	if e.enrollment, err = cs.Enroll(t.Context(), e.leadID, cp.ID); err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	return e
}

// newDefaultEnv has one published address at the lead's own domain.
func newDefaultEnv(t *testing.T, replies ...string) env {
	t.Helper()
	return newEnv(t, []identity{{ownAddress, true}}, replies...)
}

// run runs the draft.sequence handler for the test enrolment.
func (e env) run(t *testing.T) error {
	t.Helper()
	return e.svc.HandleSequence(t.Context(), json.RawMessage(fmt.Sprintf(`{"enrollment_id":%d}`, e.enrollment.ID)))
}

func (e env) mustRun(t *testing.T) {
	t.Helper()
	if err := e.run(t); err != nil {
		t.Fatalf("draft.sequence: %v", err)
	}
}

func (e env) exec(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	res, err := e.db.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id: %v", err)
	}
	return id
}

func (e env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func (e env) currentEnrollment(t *testing.T) campaign.Enrollment {
	t.Helper()
	en, err := e.campaigns.Enrollment(t.Context(), e.enrollment.ID)
	if err != nil {
		t.Fatalf("reading enrolment: %v", err)
	}
	return en
}

func (e env) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	es, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return es
}

// alerts returns "title | body" of every stored needs_review alert.
func (e env) alerts(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT title || ' | ' || body FROM alerts WHERE kind = 'needs_review'`)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scanning alert: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	return out
}

// assertNothingQueued checks that no message or approval item was stored.
func (e env) assertNothingQueued(t *testing.T) {
	t.Helper()
	if n := e.count(t, `SELECT count(*) FROM messages`); n != 0 {
		t.Errorf("messages = %d, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM approval_items`); n != 0 {
		t.Errorf("approval items = %d, want 0", n)
	}
}

// assertStoppedInvalid checks that nothing was queued and the enrolment was
// stopped as draft_invalid.
func (e env) assertStoppedInvalid(t *testing.T) {
	t.Helper()
	e.assertNothingQueued(t)
	if en := e.currentEnrollment(t); en.Status != "stopped" || en.StopReason != "draft_invalid" {
		t.Errorf("enrolment = %s/%s, want stopped/draft_invalid", en.Status, en.StopReason)
	}
}

// step is one drafted step in a model reply.
type step struct {
	No            int
	Subject, Body string
}

// reply encodes a model reply with steps and missing facts.
func reply(t *testing.T, steps []step, missing ...string) string {
	t.Helper()
	type wire struct {
		StepNo  int    `json:"step_no"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	ws := make([]wire, 0, len(steps))
	for _, s := range steps {
		ws = append(ws, wire{s.No, s.Subject, s.Body})
	}
	if missing == nil {
		missing = []string{}
	}
	b, err := json.Marshal(map[string]any{"steps": ws, "missing_facts": missing})
	if err != nil {
		t.Fatalf("encoding reply: %v", err)
	}
	return string(b)
}

// cleanSteps is a three-step sequence that passes every check.
func cleanSteps() []step {
	return []step{
		{1, "Your site and phones", "Your site is served over plain http, so some phones warn visitors away. " +
			"I build sites for clinics. You can pick a time at https://cal.example.net/sam"},
		{2, "One more thing", "The home page took over six seconds to load. Here is a clinic site I built: " +
			"https://work.example.net/clinic"},
		{3, "Closing the loop", "I won't follow up again unless you reply."},
	}
}

// withStep returns cleanSteps with the step numbered s.No replaced by s.
func withStep(s step) []step {
	steps := cleanSteps()
	steps[s.No-1] = s
	return steps
}

// escalatedProblems returns the problems in the only draft.escalated action.
func (e env) escalatedProblems(t *testing.T) string {
	t.Helper()
	es := e.actions(t, actionlog.DraftEscalated)
	if len(es) != 1 {
		t.Fatalf("draft.escalated actions = %d, want 1", len(es))
	}
	return fmt.Sprint(es[0].Detail["problems"])
}
