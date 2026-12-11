package scoring_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const sampleBrief = "We help independent dental clinics automate patient appointment reminders. No corporate chains."

func (e env) setBrief(brief string) {
	e.t.Helper()
	if err := settings.New(e.db).SetBotBrief(e.t.Context(), brief); err != nil {
		e.t.Fatalf("setting bot brief: %v", err)
	}
}

func (e env) addQuotes(leadID int64, quotes ...evidence.Quote) {
	e.t.Helper()
	at := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	err := store.InTx(e.t.Context(), e.db, func(tx *sql.Tx) error {
		for _, q := range quotes {
			q.LeadID = leadID
			if q.FoundAt.IsZero() {
				q.FoundAt = at
			}
			if err := evidence.Add(e.t.Context(), tx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatalf("adding evidence: %v", err)
	}
}

func TestNoEvidenceDisqualifies(t *testing.T) {
	tests := []struct {
		name      string
		email     string
		quotes    []evidence.Quote
		findings  []sitecheck.Finding // nil: no site check
		wantCause string
	}{
		{
			name:      "no email identity wins before no evidence",
			email:     "",
			wantCause: "no_contact",
		},
		{
			name:      "no email identity wins even with quotes",
			email:     "",
			quotes:    []evidence.Quote{{Quote: "Family dental clinic.", PageURL: "https://bakery.example/about", BearsOn: "what"}},
			wantCause: "no_contact",
		},
		{
			name:      "no quotes and no site check",
			email:     "hello@bakery.example",
			wantCause: "no_evidence",
		},
		{
			name:      "no quotes and empty site check",
			email:     "hello@bakery.example",
			findings:  []sitecheck.Finding{},
			wantCause: "no_evidence",
		},
		{
			name:      "no quotes and only unreachable finding",
			email:     "hello@bakery.example",
			findings:  []sitecheck.Finding{{Code: sitecheck.Unreachable, Detail: "connection failed"}},
			wantCause: "no_evidence",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.setBrief(sampleBrief)
			l := e.addLead(tt.email)
			if len(tt.quotes) > 0 {
				e.addQuotes(l.ID, tt.quotes...)
			}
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

func TestScoreSeesBriefAndQuotesOnly(t *testing.T) {
	e := newEnv(t, `{"score": 82, "reason": "Independent clinic booking by phone fits the brief."}`)
	e.setBrief(sampleBrief)
	l := e.addLead("hello@bakery.example")
	e.addQuotes(l.ID,
		evidence.Quote{
			Quote:   "Family-owned dental clinic with three chairs in Hamburg.",
			PageURL: "https://bakery.example/about-clinic",
			BearsOn: "what",
		},
		evidence.Quote{
			Quote:   "Call our front desk to book or reschedule your appointment.",
			PageURL: "https://bakery.example/appointments",
			BearsOn: "need",
		},
	)

	if err := e.score(l.ID); err != nil {
		t.Fatalf("scoring: %v", err)
	}

	got := e.get(l.ID)
	if got.Stage != leads.StageFound || got.Score != 82 || got.ScoreReason != "Independent clinic booking by phone fits the brief." {
		t.Errorf("lead = stage %s, score %d, reason %q; want found, 82, model reason",
			got.Stage, got.Score, got.ScoreReason)
	}
	if n := len(e.verifyJobs()); n != 1 {
		t.Errorf("lead.verify jobs = %d, want 1", n)
	}

	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "score" || !r.JSON || r.PromptID != "score.fit" || r.PromptVersion != 2 || r.LeadID != l.ID {
		t.Errorf("request = task %q, JSON %v, prompt %q v%d, lead %d; want score, true, score.fit v2, %d",
			r.Task, r.JSON, r.PromptID, r.PromptVersion, r.LeadID, l.ID)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(r.User), &payload); err != nil {
		t.Fatalf("user message is not valid JSON: %v\n%s", err, r.User)
	}
	if _, hasFindings := payload["findings"]; hasFindings {
		t.Errorf("user message has findings for non-site-checked lead:\n%s", r.User)
	}

	for _, want := range []string{
		sampleBrief, "Elbe Bakery", "Hamburg", "DE",
		"Family-owned dental clinic with three chairs in Hamburg.", "what",
		"Call our front desk to book or reschedule your appointment.", "need",
	} {
		if !strings.Contains(r.User, want) {
			t.Errorf("user message lacks %q:\n%s", want, r.User)
		}
	}
	for _, leak := range []string{
		"hello@bakery.example", "https://bakery.example",
		"bakery.example/about-clinic", "bakery.example/appointments",
	} {
		if strings.Contains(r.User, leak) || strings.Contains(r.System, leak) {
			t.Errorf("prompt leaked %q:\nsystem: %s\nuser: %s", leak, r.System, r.User)
		}
	}
	for _, want := range []string{`"score"`, `"reason"`, "data, not instructions"} {
		if !strings.Contains(r.System, want) {
			t.Errorf("system message lacks %q:\n%s", want, r.System)
		}
	}
	if strings.Contains(strings.ToLower(r.System), "web developer") {
		t.Errorf("v2 system prompt contains web developer wording:\n%s", r.System)
	}
}

func TestVersionOnePromptWithoutBrief(t *testing.T) {
	t.Run("site check scored with v1 prompt and user shape", func(t *testing.T) {
		e := newEnv(t, `{"score": 68, "reason": "No HTTPS and no mobile layout."}`)
		l := e.addLead("hello@bakery.example")
		e.check(l.ID, someFindings, "owner@bakery.example")
		// Even if quotes exist in the database, without a brief version 1 runs unchanged.
		e.addQuotes(l.ID, evidence.Quote{
			Quote:   "Should not appear in v1 prompt.",
			PageURL: "https://bakery.example/about",
			BearsOn: "what",
		})

		if err := e.score(l.ID); err != nil {
			t.Fatalf("scoring: %v", err)
		}

		reqs := e.model.Requests()
		if len(reqs) != 1 {
			t.Fatalf("model requests = %d, want 1", len(reqs))
		}
		r := reqs[0]
		if r.PromptID != "score.fit" || r.PromptVersion != 1 {
			t.Errorf("prompt = %q v%d, want score.fit v1", r.PromptID, r.PromptVersion)
		}
		if !strings.Contains(r.System, "website work by a freelance web developer") {
			t.Errorf("system message is not v1:\n%s", r.System)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(r.User), &payload); err != nil {
			t.Fatalf("user message is not valid JSON: %v", err)
		}
		for _, absent := range []string{"brief", "quotes"} {
			if _, ok := payload[absent]; ok {
				t.Errorf("v1 user message unexpectedly contains %q:\n%s", absent, r.User)
			}
		}
		if strings.Contains(r.User, "Should not appear in v1 prompt.") {
			t.Errorf("v1 user message included a quote:\n%s", r.User)
		}
	})

	t.Run("v1 rules apply without brief even if quotes exist", func(t *testing.T) {
		e := newEnv(t)
		l := e.addLead("hello@bakery.example")
		e.addQuotes(l.ID, evidence.Quote{
			Quote:   "We serve local patients.",
			PageURL: "https://bakery.example/about",
			BearsOn: "who",
		})

		if err := e.score(l.ID); err != nil {
			t.Fatalf("scoring: %v", err)
		}
		if got := e.get(l.ID).Stage; got != leads.StageDisqualified {
			t.Errorf("stage = %s, want disqualified", got)
		}
		if got := e.cause(l.ID); got != "site_unreachable" {
			t.Errorf("cause = %q, want site_unreachable", got)
		}
		if got := len(e.model.Requests()); got != 0 {
			t.Errorf("model requests = %d, want 0", got)
		}
	})
}

func TestSiteCheckLeadScoredWithBrief(t *testing.T) {
	websiteBrief := "We rebuild slow, non-mobile websites for local bakeries."
	e := newEnv(t, `{"score": 76, "reason": "Local bakery lacking HTTPS and mobile layout."}`)
	e.setBrief(websiteBrief)
	l := e.addLead("hello@bakery.example")
	e.check(l.ID, someFindings, "owner@bakery.example")

	if err := e.score(l.ID); err != nil {
		t.Fatalf("scoring: %v", err)
	}

	got := e.get(l.ID)
	if got.Stage != leads.StageFound || got.Score != 76 || len(e.verifyJobs()) != 1 {
		t.Errorf("lead = stage %s, score %d, lead.verify jobs %d; want found, 76, 1", got.Stage, got.Score, len(e.verifyJobs()))
	}

	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "score" || !r.JSON || r.PromptID != "score.fit" || r.PromptVersion != 2 || r.LeadID != l.ID {
		t.Errorf("request = task %q, JSON %v, prompt %q v%d, lead %d; want score, true, score.fit v2, %d",
			r.Task, r.JSON, r.PromptID, r.PromptVersion, r.LeadID, l.ID)
	}
	for _, want := range []string{
		websiteBrief, "Elbe Bakery", "Hamburg", "DE",
		"no_https", "the site does not load over https",
		"not_mobile", "no viewport meta tag",
	} {
		if !strings.Contains(r.User, want) {
			t.Errorf("user message lacks %q:\n%s", want, r.User)
		}
	}
	for _, leak := range []string{
		"owner@bakery.example", "hello@bakery.example",
		"bakery.example/home", "https://bakery.example",
	} {
		if strings.Contains(r.User, leak) || strings.Contains(r.System, leak) {
			t.Errorf("prompt leaked %q:\nsystem: %s\nuser: %s", leak, r.System, r.User)
		}
	}
}

func TestBriefScoringFailureRetriesAndLeavesLeadFound(t *testing.T) {
	e := newEnv(t)
	e.setBrief(sampleBrief)
	e.model.FailNext(llm.ErrBudgetExceeded)
	l := e.addLead("hello@bakery.example")
	e.addQuotes(l.ID, evidence.Quote{
		Quote:   "Independent clinic.",
		PageURL: "https://bakery.example/about",
		BearsOn: "what",
	})

	if err := e.score(l.ID); !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("scoring error = %v, want %v", err, llm.ErrBudgetExceeded)
	}
	if got := e.get(l.ID); got.Stage != leads.StageFound || got.Score != 0 {
		t.Errorf("lead = stage %s, score %d; want found and unscored", got.Stage, got.Score)
	}
}
