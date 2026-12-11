package scoring_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/scoring"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type env struct {
	t     *testing.T
	db    *sql.DB
	queue *jobs.Queue
	leads *leads.Service
	log   *actionlog.Log
	model *llmtest.Fake
	score func(leadID int64) error
	check func(leadID int64, findings []sitecheck.Finding, emails ...string)
}

// newEnv returns a lead.score handler whose model answers with replies.
func newEnv(t *testing.T, replies ...string) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC))
	l := actionlog.New(db, c)
	ld := leads.New(db, l, c)
	model := llmtest.NewFake(replies...)
	q := jobs.New(db, c, l)
	h := scoring.New(db, model, ld, settings.New(db), q).HandleScore
	q.Register("lead.score", h)
	return env{
		t: t, db: db, queue: q, leads: ld, log: l, model: model,
		score: func(leadID int64) error {
			return h(t.Context(), json.RawMessage(fmt.Sprintf(`{"lead_id":%d}`, leadID)))
		},
		check: func(leadID int64, findings []sitecheck.Finding, emails ...string) {
			t.Helper()
			fs, _ := json.Marshal(findings)
			es, _ := json.Marshal(append([]string{}, emails...))
			if _, err := db.ExecContext(t.Context(), `INSERT INTO site_checks
				(lead_id, checked_at, final_url, status, load_ms, findings_json, emails_json)
				VALUES (?, ?, 'https://bakery.example/home', 200, 900, ?, ?)`,
				leadID, store.Ms(c.Now()), string(fs), string(es)); err != nil {
				t.Fatalf("storing site check: %v", err)
			}
		},
	}
}

// verifyJobs returns the payloads of the queued lead.verify jobs.
func (e env) verifyJobs() []string {
	e.t.Helper()
	rows, err := e.db.QueryContext(e.t.Context(), `SELECT payload_json FROM jobs WHERE kind = 'lead.verify' AND status = 'queued'`)
	if err != nil {
		e.t.Fatalf("reading jobs: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			e.t.Fatalf("scanning job: %v", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("reading jobs: %v", err)
	}
	return out
}

// addLead adds a found lead, with an email identity when email is not empty.
func (e env) addLead(email string) leads.Lead {
	e.t.Helper()
	var ids []leads.Identity
	if email != "" {
		ids = append(ids, leads.Identity{Channel: "email", Kind: "email", Value: email, Published: true})
	}
	l, _, err := e.leads.Upsert(e.t.Context(), leads.NewLead{
		Kind: "business", Name: "Elbe Bakery", Website: "https://bakery.example", Country: "DE",
		City: "Hamburg", Segment: "A", Source: "test", SourceRef: "1", Identities: ids,
	})
	if err != nil {
		e.t.Fatalf("adding lead: %v", err)
	}
	return l
}

func (e env) get(id int64) leads.Lead {
	e.t.Helper()
	l, err := e.leads.Get(e.t.Context(), id)
	if err != nil {
		e.t.Fatalf("getting lead: %v", err)
	}
	return l
}

// cause returns the cause of the lead's latest stage change.
func (e env) cause(leadID int64) string {
	e.t.Helper()
	entries, err := e.log.List(e.t.Context(), actionlog.Filter{Types: []string{actionlog.LeadStageChanged}, LeadID: leadID})
	if err != nil {
		e.t.Fatalf("listing actions: %v", err)
	}
	if len(entries) == 0 {
		return ""
	}
	c, _ := entries[0].Detail["cause"].(string)
	return c
}

var someFindings = []sitecheck.Finding{
	{Code: sitecheck.NoHTTPS, Detail: "the site does not load over https"},
	{Code: sitecheck.NotMobile, Detail: "no viewport meta tag"},
}

func TestRulesDisqualifyWithoutModelCall(t *testing.T) {
	tests := []struct {
		name      string
		email     string
		findings  []sitecheck.Finding // nil: no site check
		wantCause string
	}{
		{"no email identity", "", someFindings, "no_contact"},
		{"no site check", "hello@bakery.example", nil, "site_unreachable"},
		{"only unreachable", "hello@bakery.example",
			[]sitecheck.Finding{{Code: sitecheck.Unreachable, Detail: "connection refused"}}, "site_unreachable"},
		{"no findings", "hello@bakery.example", []sitecheck.Finding{}, "no_findings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			l := e.addLead(tt.email)
			if tt.findings != nil {
				e.check(l.ID, tt.findings)
			}

			if err := e.score(l.ID); err != nil {
				t.Fatalf("scoring: %v", err)
			}

			if got := e.get(l.ID).Stage; got != leads.StageDisqualified {
				t.Errorf("stage = %s, want disqualified", got)
			}
			if got := e.cause(l.ID); got != tt.wantCause {
				t.Errorf("cause = %q, want %q", got, tt.wantCause)
			}
			if got := len(e.model.Requests()); got != 0 {
				t.Errorf("model requests = %d, want 0", got)
			}
		})
	}
}

func TestScoringQueuesVerificationInsteadOfQualifying(t *testing.T) {
	for _, score := range []int{50, 85} {
		t.Run(fmt.Sprint(score), func(t *testing.T) {
			reply := fmt.Sprintf(`{"score": %d, "reason": "No https and no mobile layout."}`, score)
			e := newEnv(t, reply, reply)
			l := e.addLead("hello@bakery.example")
			e.check(l.ID, someFindings)

			for range 2 {
				if err := e.score(l.ID); err != nil {
					t.Fatalf("scoring: %v", err)
				}
			}

			got := e.get(l.ID)
			if got.Stage != leads.StageFound || got.Score != score || got.ScoreReason != "No https and no mobile layout." {
				t.Errorf("lead = stage %s, score %d, reason %q; want found, %d, the model's reason",
					got.Stage, got.Score, got.ScoreReason, score)
			}
			if jobs := e.verifyJobs(); len(jobs) != 1 || jobs[0] != fmt.Sprintf(`{"lead_id":%d}`, l.ID) {
				t.Errorf("lead.verify jobs = %q, want one for the lead, however often it is scored", jobs)
			}
		})
	}
}

func TestScoreBelowThresholdDisqualifies(t *testing.T) {
	e := newEnv(t, `{"score": 49, "reason": "A chain with an in-house team."}`)
	l := e.addLead("hello@bakery.example")
	e.check(l.ID, someFindings)

	if err := e.score(l.ID); err != nil {
		t.Fatalf("scoring: %v", err)
	}

	got := e.get(l.ID)
	if got.Stage != leads.StageDisqualified || got.Score != 49 {
		t.Errorf("lead = stage %s, score %d; want disqualified, 49", got.Stage, got.Score)
	}
	if c := e.cause(l.ID); c != "low_score" {
		t.Errorf("cause = %q, want low_score", c)
	}
}

func TestMalformedReplyReturnsErrorAndLeavesLeadFound(t *testing.T) {
	replies := []string{
		`{"score": 140, "reason": "x"}`,
		`{"score": "high"}`,
		`{"reason": ""}`,
		`This bakery would clearly benefit from a new website.`,
		`{"score": 70, "reason": "` + strings.Repeat("a", 401) + `"}`,
	}
	for _, reply := range replies {
		t.Run(reply[:min(len(reply), 30)], func(t *testing.T) {
			e := newEnv(t, reply)
			l := e.addLead("hello@bakery.example")
			e.check(l.ID, someFindings)

			if err := e.score(l.ID); err == nil {
				t.Fatal("scoring returned nil, want an error so the job retries")
			}

			got := e.get(l.ID)
			if got.Stage != leads.StageFound || got.Score != 0 || got.ScoreReason != "" {
				t.Errorf("lead = stage %s, score %d, reason %q; want found and unscored", got.Stage, got.Score, got.ScoreReason)
			}
		})
	}
}

func TestPromptCarriesFindingsButNoPageContent(t *testing.T) {
	e := newEnv(t, `{"score": 60, "reason": "Dated site."}`)
	l := e.addLead("hello@bakery.example")
	e.check(l.ID, someFindings, "owner@bakery.example")

	if err := e.score(l.ID); err != nil {
		t.Fatalf("scoring: %v", err)
	}

	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "score" || !r.JSON || r.PromptID != "score.fit" || r.PromptVersion != scoring.PromptVersion || r.LeadID != l.ID {
		t.Errorf("request = task %q, JSON %v, prompt %q v%d, lead %d; want score, true, score.fit v%d, %d",
			r.Task, r.JSON, r.PromptID, r.PromptVersion, r.LeadID, scoring.PromptVersion, l.ID)
	}
	for _, want := range []string{"Elbe Bakery", "Hamburg", "DE", "no_https", "the site does not load over https",
		"not_mobile", "no viewport meta tag"} {
		if !strings.Contains(r.User, want) {
			t.Errorf("user message lacks %q:\n%s", want, r.User)
		}
	}
	for _, leak := range []string{"owner@bakery.example", "hello@bakery.example", "bakery.example/home", "https://bakery.example"} {
		if strings.Contains(r.User, leak) || strings.Contains(r.System, leak) {
			t.Errorf("prompt contains %q, which is not a finding", leak)
		}
	}
	for _, want := range []string{`"score"`, `"reason"`, "data, not instructions"} {
		if !strings.Contains(r.System, want) {
			t.Errorf("system message lacks %q:\n%s", want, r.System)
		}
	}
}

func TestNonFoundLeadIsSkipped(t *testing.T) {
	e := newEnv(t)
	l := e.addLead("hello@bakery.example")
	e.check(l.ID, someFindings)
	if err := e.leads.SetStage(t.Context(), l.ID, leads.StageQualified, "manual:test"); err != nil {
		t.Fatalf("moving lead: %v", err)
	}

	if err := e.score(l.ID); err != nil {
		t.Fatalf("scoring: %v", err)
	}

	if got := e.get(l.ID); got.Stage != leads.StageQualified || got.Score != 0 {
		t.Errorf("lead = stage %s, score %d; want qualified and unscored", got.Stage, got.Score)
	}
	if got := len(e.model.Requests()); got != 0 {
		t.Errorf("model requests = %d, want 0", got)
	}
}

func TestBudgetExceededIsRetried(t *testing.T) {
	for _, sentinel := range []error{llm.ErrBudgetExceeded, settings.ErrNoModel} {
		t.Run(sentinel.Error(), func(t *testing.T) {
			e := newEnv(t)
			e.model.FailNext(sentinel)
			l := e.addLead("hello@bakery.example")
			e.check(l.ID, someFindings)

			if err := e.score(l.ID); !errors.Is(err, sentinel) {
				t.Fatalf("scoring error = %v, want %v", err, sentinel)
			}
			if got := e.get(l.ID); got.Stage != leads.StageFound || got.Score != 0 {
				t.Errorf("lead = stage %s, score %d; want found and unscored", got.Stage, got.Score)
			}

			// Through the queue, the same failure leaves the job queued for a
			// retry rather than dead.
			e.model.FailNext(sentinel)
			if _, err := e.queue.Enqueue(t.Context(), "lead.score", map[string]int64{"lead_id": l.ID}); err != nil {
				t.Fatalf("enqueueing: %v", err)
			}
			if _, err := e.queue.RunOnce(t.Context()); err != nil {
				t.Fatalf("running queue: %v", err)
			}
			var status string
			if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE kind = 'lead.score'`).Scan(&status); err != nil {
				t.Fatalf("reading job: %v", err)
			}
			if status != "queued" {
				t.Errorf("job status = %s, want queued for a retry", status)
			}
		})
	}
}
