package drafting_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// fact is one statement in a fact-check reply.
type fact struct {
	Statement string `json:"statement"`
	Evidence  string `json:"evidence"`
	Matched   bool   `json:"matched"`
}

// factReply encodes a fact-check reply listing facts.
func factReply(t *testing.T, facts ...fact) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"statements": facts})
	if err != nil {
		t.Fatalf("encoding fact-check reply: %v", err)
	}
	return string(b)
}

var (
	httpFact     = fact{"The site is served over plain http", "finding no_https", true}
	clinicFact   = fact{"I built a clinic site", "portfolio: Clinic site", true}
	inventedFact = fact{"I doubled a clinic's bookings", "", false}
)

// trust makes the test campaign trusted and turns send_without_review on,
// which a trusted campaign needs to send without waiting.
func (e env) trust(t *testing.T) {
	t.Helper()
	e.trustOnly(t)
	e.sendWithoutReview(t)
}

// trustOnly makes the test campaign trusted and leaves the setting as it is.
func (e env) trustOnly(t *testing.T) {
	t.Helper()
	if err := e.approvals.SetTrust(t.Context(), e.enrollment.CampaignID, "trusted", "test"); err != nil {
		t.Fatalf("SetTrust: %v", err)
	}
}

func (e env) sendWithoutReview(t *testing.T) {
	t.Helper()
	if err := e.settings.Set(t.Context(), "send_without_review", true); err != nil {
		t.Fatalf("turning send_without_review on: %v", err)
	}
}

// statuses returns the statuses of the test enrolment's messages by step.
func (e env) statuses(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT status FROM messages WHERE enrollment_id = ? ORDER BY step_no`,
		e.enrollment.ID)
	if err != nil {
		t.Fatalf("reading messages: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var st string
		if err := rows.Scan(&st); err != nil {
			t.Fatalf("scanning message: %v", err)
		}
		got = append(got, st)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading messages: %v", err)
	}
	return got
}

// assertWaits checks that the sequence is queued for the owner, not approved.
func (e env) assertWaits(t *testing.T) {
	t.Helper()
	items, err := e.approvals.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(items) != 1 || items[0].Kind != "sequence" {
		t.Fatalf("pending items = %+v, want one sequence item", items)
	}
	if en := e.currentEnrollment(t); en.Status != "pending_approval" {
		t.Errorf("enrolment status = %q, want pending_approval", en.Status)
	}
}

// checked returns the only draft.checked action.
func (e env) checked(t *testing.T) actionlog.Entry {
	t.Helper()
	es := e.actions(t, actionlog.DraftChecked)
	if len(es) != 1 {
		t.Fatalf("draft.checked actions = %d, want 1", len(es))
	}
	return es[0]
}

func assertCounts(t *testing.T, a actionlog.Entry, statements, matched int) {
	t.Helper()
	got := fmt.Sprint(a.Detail["statements"], "/", a.Detail["matched"])
	if want := fmt.Sprint(statements, "/", matched); got != want {
		t.Errorf("draft.checked statements/matched = %s, want %s", got, want)
	}
}

func TestRunsOnlyForTrusted(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 1 {
		t.Errorf("requests in a review_all campaign = %d, want only the draft call", n)
	}
	if n := len(e.actions(t, actionlog.DraftChecked)); n != 0 {
		t.Errorf("draft.checked actions = %d, want 0", n)
	}
	e.assertWaits(t)

	trusted := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, clinicFact))
	trusted.trust(t)
	trusted.mustRun(t)

	reqs := trusted.llm.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests in a trusted campaign = %d, want the draft call and the fact check", len(reqs))
	}
	r := reqs[1]
	if r.Task != "review" || !r.JSON || r.PromptID != "draft.fact_check" || r.LeadID != trusted.leadID {
		t.Errorf("fact check request = task %q json %v prompt %q lead %d, want review/true/draft.fact_check/%d",
			r.Task, r.JSON, r.PromptID, r.LeadID, trusted.leadID)
	}
	for _, w := range []string{cleanSteps()[1].Body, cleanSteps()[0].Subject, findings[1]["Detail"],
		profile.BusinessName, profile.Portfolio[0].Summary} {
		if !strings.Contains(r.User, w) {
			t.Errorf("fact check user message lacks %q", w)
		}
	}
}

func TestWithTheSettingOffATrustedCampaignsSequenceWaits(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, clinicFact))
	e.trustOnly(t)
	e.mustRun(t)

	e.assertWaits(t)
	if got := e.statuses(t); slices.ContainsFunc(got, func(s string) bool { return s != "draft" }) {
		t.Errorf("message statuses = %v, want every step a draft, none scheduled", got)
	}
	if n := len(e.llm.Requests()); n != 1 {
		t.Errorf("model requests = %d, want only the draft call, no fact check", n)
	}
	if n := len(e.actions(t, actionlog.DraftChecked)); n != 0 {
		t.Errorf("draft.checked actions = %d, want 0", n)
	}
}

func TestWithTheSettingOnAnUntrustedCampaignStillWaits(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, clinicFact))
	e.sendWithoutReview(t)
	e.mustRun(t)

	e.assertWaits(t)
	if n := len(e.llm.Requests()); n != 1 {
		t.Errorf("model requests = %d, want only the draft call, no fact check", n)
	}
}

func TestWithTheSettingOnATrustedFactCheckedSequenceGoesOut(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, clinicFact))
	e.trust(t)
	e.mustRun(t)

	items, err := e.approvals.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("pending items = %+v, want none: a matched trusted sequence is approved at once", items)
	}
	if en := e.currentEnrollment(t); en.Status != "active" {
		t.Errorf("enrolment status = %q, want active", en.Status)
	}
	if got := e.statuses(t); slices.ContainsFunc(got, func(s string) bool { return s != "approved" }) {
		t.Errorf("message statuses = %v, want every step approved for the runner", got)
	}
	a := e.checked(t)
	if a.Result != actionlog.ResultSuccess || a.LeadID != e.leadID || a.CampaignID != e.enrollment.CampaignID ||
		a.PromptID != "draft.fact_check" {
		t.Errorf("draft.checked = %+v, want success for the lead and campaign", a)
	}
	assertCounts(t, a, 2, 2)
	detail, err := json.Marshal(a.Detail)
	if err != nil {
		t.Fatalf("encoding detail: %v", err)
	}
	for _, text := range []string{httpFact.Statement, cleanSteps()[0].Body} {
		if strings.Contains(string(detail)+a.Reason, text) {
			t.Errorf("draft.checked carries draft text %q", text)
		}
	}
}

func TestAFailedFactCheckStillWaits(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, inventedFact))
	e.trust(t)
	e.mustRun(t)

	e.assertWaits(t)
	a := e.checked(t)
	if a.Result != actionlog.ResultFailed || a.Reason != "unmatched" {
		t.Errorf("draft.checked = %s/%q, want failed/unmatched", a.Result, a.Reason)
	}
	assertCounts(t, a, 2, 1)
}

func TestMalformedCheckWaits(t *testing.T) {
	cases := map[string]string{
		"not JSON":              "every statement matches",
		"no statements field":   `{"facts":[]}`,
		"empty statements list": `{"statements":[]}`,
		"statement not object":  `{"statements":["The site is slow"]}`,
	}
	for name, answer := range cases {
		t.Run(name, func(t *testing.T) {
			e := newDefaultEnv(t, reply(t, cleanSteps()), answer)
			e.trust(t)
			e.mustRun(t)

			e.assertWaits(t)
			if a := e.checked(t); a.Result != actionlog.ResultFailed || a.Reason != "unparseable" {
				t.Errorf("draft.checked = %s/%q, want failed/unparseable", a.Result, a.Reason)
			}
		})
	}
}

// failingReview is a model client whose fact-check calls fail with err, as
// the real client fails when the owner chose no "review" model or the day's
// budget is spent.
type failingReview struct {
	*llmtest.Fake
	err error
}

func (c failingReview) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	if r.Task == "review" {
		return llm.Response{}, c.err
	}
	return c.Fake.Complete(ctx, r)
}

func TestNoReviewModelWaits(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.svc = e.newService(failingReview{e.llm, fmt.Errorf("task %q: %w", "review", settings.ErrNoModel)})
	e.trust(t)
	e.mustRun(t)

	e.assertWaits(t)
	if a := e.checked(t); a.Result != actionlog.ResultSkipped || a.Reason != "no_review_model" {
		t.Errorf("draft.checked = %s/%q, want skipped/no_review_model", a.Result, a.Reason)
	}
}

func TestSpentBudgetWaits(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.svc = e.newService(failingReview{e.llm, llm.ErrBudgetExceeded})
	e.trust(t)
	e.mustRun(t)

	e.assertWaits(t)
	if a := e.checked(t); a.Result != actionlog.ResultFailed || a.Reason != "check_failed" {
		t.Errorf("draft.checked = %s/%q, want failed/check_failed", a.Result, a.Reason)
	}
}
