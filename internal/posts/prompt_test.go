package posts_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestPromptCarriesOnlyTheIdentity(t *testing.T) {
	pe := newPlanEnv(t, baseTime, batchJSON(t, "Post 1.", "Post 2.", "Post 3."))
	profile := settings.OwnerProfile{
		Name:            "Alex Example",
		BusinessName:    "Northlane Studio",
		BusinessAddress: "100 Main St, Austin, TX",
		BookingURL:      "https://cal.example.org/alex",
		Services:        []string{"Mobile-first clinic redesigns"},
		Technologies:    []string{"Go", "HTML"},
		Portfolio:       []settings.PortfolioItem{{Title: "Bluebird Dental", URL: "https://work.example.net/bluebird", Summary: "Cut booking time in half"}},
		PriceRanges:     []settings.PriceRange{{Service: "Redesign", From: 1500, To: 4000, Currency: "USD"}},
		Availability:    "Two slots in January",
		ToneExamples:    []string{"Plain, direct notes with no hype."},
	}
	pe.setProfile(t, profile)
	if err := pe.settings.SetBot(t.Context(), "Clinic Outreach", "grow_audience"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}
	if err := pe.settings.SetPublishNetworks(t.Context(), []string{"bluesky", "linkedin"}); err != nil {
		t.Fatalf("SetPublishNetworks: %v", err)
	}
	if err := pe.settings.SetPostsPerWeek(t.Context(), 3); err != nil {
		t.Fatalf("SetPostsPerWeek: %v", err)
	}

	// Insert a lead in the database to verify no lead data ever enters the prompt.
	if _, _, err := pe.leadsSvc.Upsert(t.Context(), leads.NewLead{
		Kind:      "business",
		Name:      "Secret Lead Clinic",
		Website:   "https://secretlead.example.com",
		Country:   "US",
		City:      "Dallas",
		Segment:   "A",
		Source:    "test",
		SourceRef: "secret-1",
		Identities: []leads.Identity{{
			Channel:   "email",
			Kind:      "email",
			Value:     "private@secretlead.example.com",
			Published: true,
		}},
	}); err != nil {
		t.Fatalf("Upsert lead: %v", err)
	}

	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	reqs := pe.llm.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "draft" || r.PromptID != "post_batch" || r.PromptVersion != 1 || !r.JSON || r.LeadID != 0 {
		t.Errorf("request metadata = task %q prompt %q v%d json %v lead %d, want draft/post_batch/v1/true/0",
			r.Task, r.PromptID, r.PromptVersion, r.JSON, r.LeadID)
	}

	// System prompt must state the plain rules.
	sysLower := strings.ToLower(r.System)
	for _, rule := range []string{"no mentions", "no invented facts", "no links", "booking link", "portfolio link", "plain text"} {
		if !strings.Contains(sysLower, rule) {
			t.Errorf("system prompt missing %q", rule)
		}
	}

	// User message carries identity, bot name/goal, networks with limits, and count.
	for _, want := range []string{
		"Clinic Outreach", "grow_audience",
		"Alex Example", "Northlane Studio", "https://cal.example.org/alex",
		"Mobile-first clinic redesigns", "Bluebird Dental", "https://work.example.net/bluebird",
		"Two slots in January", "Plain, direct notes with no hype.",
		`"bluesky"`, `300`, `"linkedin"`, `3000`, `"count": 3`,
	} {
		if !strings.Contains(r.User, want) {
			t.Errorf("user message missing %q", want)
		}
	}

	// Lead data must never appear anywhere in the prompt.
	combined := r.System + "\n" + r.User
	for _, forbidden := range []string{"Secret Lead Clinic", "secretlead.example.com", "private@secretlead.example.com"} {
		if strings.Contains(combined, forbidden) {
			t.Errorf("prompt leaked lead data %q", forbidden)
		}
	}
}

func TestPostWithAProblemIsStoredButNotApprovable(t *testing.T) {
	reply := `{"posts":[` +
		`{"body":"Clean short post using our portfolio: https://www.work.example.net/clinic","missing":[]},` +
		`{"body":"Big thanks to @someclinic for trusting our redesign work!","missing":[]},` +
		`{"body":"We help clinics speed up booking pages.","missing":["average turnaround time"]}` +
		`]}`
	pe := newPlanEnv(t, baseTime, reply)

	if err := pe.planner.Plan(t.Context()); err != nil {
		t.Fatalf("Plan: %v", err)
	}

	got, err := pe.posts.Week(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("Week: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(Week) = %d, want 3 (problematic posts must still be stored)", len(got))
	}

	// Post 2 has a mention: Validate reports it and Approve refuses it.
	problems := posts.Validate(got[1].Body, got[1].Networks, sampleProfile())
	if len(problems) == 0 || !strings.Contains(problems[0], "@someclinic") {
		t.Errorf("Validate(mention post) = %v, want mention problem", problems)
	}
	if err := pe.posts.Approve(t.Context(), got[1].ID); err == nil {
		t.Error("Approve succeeded for post with mention, want error")
	}

	// Post 3 has a missing fact: Approve refuses it.
	if !slices.Equal(got[2].Missing, []string{"average turnaround time"}) {
		t.Errorf("post 3 Missing = %v, want [average turnaround time]", got[2].Missing)
	}
	if err := pe.posts.Approve(t.Context(), got[2].ID); err == nil {
		t.Error("Approve succeeded for post with missing fact, want error")
	}

	// ApproveWeek approves only the clean post and leaves the other two waiting.
	approved, err := pe.posts.ApproveWeek(t.Context(), "2026-12-07")
	if err != nil {
		t.Fatalf("ApproveWeek: %v", err)
	}
	if approved != 1 {
		t.Errorf("ApproveWeek approved = %d, want 1", approved)
	}

	// After editing, the problematic post can be approved.
	if err := pe.posts.Edit(t.Context(), got[1].ID, "We redesign clinic booking flows for phones."); err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if err := pe.posts.Approve(t.Context(), got[1].ID); err != nil {
		t.Fatalf("Approve after Edit: %v", err)
	}
}

func TestMalformedReplyInsertsNothingAndAlertsOnce(t *testing.T) {
	cases := map[string][]string{
		"malformed json":  {"not json at all", `{"posts": "wrong-type"}`},
		"empty reply":     {"", "   "},
		"refused reply":   {`I'm sorry, I cannot write promotional posts.`, `{"refusal": "cannot comply", "posts": []}`},
		"empty post body": {`{"posts":[{"body":"   "}]}`, `{"posts":[{"body":""}]}`},
	}

	for name, replies := range cases {
		t.Run(name, func(t *testing.T) {
			pe := newPlanEnv(t, baseTime, replies...)
			if _, err := pe.queue.Enqueue(t.Context(), "posts.plan", nil); err != nil {
				t.Fatalf("Enqueue: %v", err)
			}

			// First attempt fails and queues a retry, without alerting yet.
			if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
				t.Fatalf("first RunOnce = (%d, %v), want (1, nil)", n, err)
			}
			alerts, err := pe.notify.List(t.Context(), false)
			if err != nil {
				t.Fatalf("notify.List after attempt 1: %v", err)
			}
			if len(alerts) != 0 {
				t.Fatalf("alerts after attempt 1 = %d, want 0 (should retry first)", len(alerts))
			}

			// Advance past 1-minute retry backoff; second attempt fails, inserts nothing, alerts once.
			pe.clock.Advance(2 * time.Minute)
			if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 1 {
				t.Fatalf("second RunOnce = (%d, %v), want (1, nil)", n, err)
			}

			// Job should now be dead (no further retries).
			pe.clock.Advance(24 * time.Hour)
			if n, err := pe.queue.RunOnce(t.Context()); err != nil || n != 0 {
				t.Fatalf("third RunOnce = (%d, %v), want (0, nil)", n, err)
			}

			if got, err := pe.posts.Week(t.Context(), "2026-12-07"); err != nil || len(got) != 0 {
				t.Errorf("posts inserted = %d (err=%v), want 0", len(got), err)
			}
			alerts, err = pe.notify.List(t.Context(), false)
			if err != nil {
				t.Fatalf("notify.List: %v", err)
			}
			if len(alerts) != 1 || alerts[0].Kind != notify.KindNeedsReview {
				t.Errorf("alerts = %+v, want 1 needs_review alert", alerts)
			}
		})
	}

	t.Run("client empty and bad json errors", func(t *testing.T) {
		pe := newPlanEnv(t, baseTime)
		pe.llm.FailNext(llm.ErrEmptyReply)
		if err := pe.planner.Plan(t.Context()); err == nil {
			t.Fatal("first Plan with ErrEmptyReply succeeded, want error")
		}
		pe.llm.FailNext(llm.ErrBadJSON)
		if err := pe.planner.Plan(t.Context()); err == nil {
			t.Fatal("second Plan with ErrBadJSON succeeded, want error")
		}
		// A later pair of failures for the same week still keeps only one unread alert.
		pe.llm.FailNext(llm.ErrBadJSON)
		_ = pe.planner.Plan(t.Context())
		pe.llm.FailNext(llm.ErrBadJSON)
		_ = pe.planner.Plan(t.Context())

		alerts, err := pe.notify.List(t.Context(), false)
		if err != nil {
			t.Fatalf("notify.List: %v", err)
		}
		if len(alerts) != 1 || alerts[0].Kind != notify.KindNeedsReview {
			t.Errorf("alerts = %+v, want 1 deduplicated needs_review alert", alerts)
		}
	})
}
