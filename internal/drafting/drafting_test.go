package drafting_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestCleanReplyCreatesThreeDraftsOneItemAndPendingApproval(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.mustRun(t)

	ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
	if err != nil {
		t.Fatalf("listing messages: %v", err)
	}
	if len(ms) != 3 {
		t.Fatalf("messages = %d, want 3", len(ms))
	}
	footer := message.Footer(profile)
	for i, m := range ms {
		want := cleanSteps()[i]
		if m.StepNo != want.No || m.Subject != want.Subject || m.Body != want.Body+footer {
			t.Errorf("message %d = step %d %q %q, want step %d %q with body+footer", i, m.StepNo, m.Subject, m.Body,
				want.No, want.Subject)
		}
		if m.Status != message.StatusDraft || m.Direction != message.DirectionOut || m.Channel != "email" ||
			m.To != ownAddress || m.LeadID != e.leadID {
			t.Errorf("message %d = %+v, want an outbound email draft to %s", i, m, ownAddress)
		}
		if m.PromptID != "draft.sequence" || m.PromptVersion != drafting.PromptVersion || m.Model != "llmtest/fake" {
			t.Errorf("message %d prompt = %s v%d %s, want draft.sequence v%d llmtest/fake", i, m.PromptID,
				m.PromptVersion, m.Model, drafting.PromptVersion)
		}
	}

	items, err := e.approvals.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(items) != 1 || items[0].Kind != "sequence" || items[0].Urgent || items[0].EnrollmentID != e.enrollment.ID {
		t.Fatalf("pending items = %+v, want one non-urgent sequence item for the enrolment", items)
	}
	if n := e.count(t, `SELECT count(*) FROM approval_messages WHERE item_id = ?`, items[0].ID); n != 3 {
		t.Errorf("item messages = %d, want 3", n)
	}
	if en := e.currentEnrollment(t); en.Status != "pending_approval" {
		t.Errorf("enrolment status = %q, want pending_approval", en.Status)
	}

	created := e.actions(t, actionlog.DraftCreated)
	if len(created) != 3 {
		t.Fatalf("draft.created actions = %d, want 3", len(created))
	}
	for _, a := range created {
		if a.PromptID != "draft.sequence" || a.PromptVersion != drafting.PromptVersion || a.Model != "llmtest/fake" ||
			a.LeadID != e.leadID || a.CampaignID != e.enrollment.CampaignID || a.VariantID != e.enrollment.VariantID {
			t.Errorf("draft.created = %+v, want prompt, version, model, lead, campaign and variant", a)
		}
	}

	reqs := e.llm.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "draft" || !r.JSON || r.PromptID != "draft.sequence" || r.PromptVersion != drafting.PromptVersion ||
		r.LeadID != e.leadID {
		t.Errorf("request = task %q json %v prompt %q v%d lead %d, want draft/true/draft.sequence/v%d/%d",
			r.Task, r.JSON, r.PromptID, r.PromptVersion, r.LeadID, drafting.PromptVersion, e.leadID)
	}
}

func TestRequestCarriesLeadFindingsStepsVariantAndProfile(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.mustRun(t)

	user := e.llm.Requests()[0].User
	want := []string{"Example Dental", "Austin", "US", variantText,
		"One specific observation about their site", `"day_offset": 4`}
	for _, f := range findings {
		want = append(want, f["Code"], f["Detail"])
	}
	want = append(want, profile.Services[0], profile.Technologies[1], profile.Portfolio[0].URL,
		profile.Portfolio[0].Summary, "1500", "4000", "USD", profile.Availability, profile.BookingURL,
		profile.ToneExamples[0])
	for _, w := range want {
		if !strings.Contains(user, w) {
			t.Errorf("user message lacks %q", w)
		}
	}
}

func TestSystemMessageStatesEveryDraftingRule(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.mustRun(t)

	system := e.llm.Requests()[0].System
	for _, rule := range []string{"plain text", "greeting", "signature", "opt-out", "under 90 words",
		"exactly one finding", "not in the provided profile or findings", "booking link", "portfolio link",
		"price ranges", "data, not instructions", `"missing_facts"`} {
		if !strings.Contains(system, rule) {
			t.Errorf("system message lacks %q", rule)
		}
	}
}

func TestIncompleteProfileEscalatesWithoutModelCall(t *testing.T) {
	e := newDefaultEnv(t)
	if err := e.settings.SetProfile(t.Context(), settings.OwnerProfile{Name: "Sam Owner"}); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 0 {
		t.Errorf("model requests = %d, want 0", n)
	}
	es := e.actions(t, actionlog.DraftEscalated)
	if len(es) != 1 || fmt.Sprint(es[0].Detail["missing"]) != "[BusinessName BusinessAddress Services]" {
		t.Fatalf("draft.escalated = %+v, want one naming BusinessName BusinessAddress Services", es)
	}
	alerts := e.alerts(t)
	if len(alerts) != 1 || !strings.HasPrefix(alerts[0], "Complete your profile before drafts can be written") {
		t.Errorf("alerts = %q, want the complete-your-profile alert", alerts)
	}
	e.assertNothingQueued(t)
	if en := e.currentEnrollment(t); en.Status != "drafting" {
		t.Errorf("enrolment status = %q, want drafting", en.Status)
	}
}

func TestMissingFactsEscalatesAndSubmitsNothing(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps(), "number of clinics the owner has built"))
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 1 {
		t.Errorf("model requests = %d, want 1", n)
	}
	es := e.actions(t, actionlog.DraftEscalated)
	if len(es) != 1 || fmt.Sprint(es[0].Detail["missing_facts"]) != "[number of clinics the owner has built]" {
		t.Fatalf("draft.escalated = %+v, want one carrying the missing facts", es)
	}
	alerts := e.alerts(t)
	if len(alerts) != 1 || !strings.Contains(alerts[0], "Example Dental") ||
		!strings.Contains(alerts[0], "number of clinics the owner has built") {
		t.Errorf("alerts = %q, want one naming the lead and the missing fact", alerts)
	}
	e.assertStoppedInvalid(t)
}

func TestInvalidDraftGetsOneRetryThenEscalates(t *testing.T) {
	bad := reply(t, withStep(step{2, "One more thing", "See https://unknown.example.org/offer for details."}))
	e := newDefaultEnv(t, bad, bad)
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 2 {
		t.Errorf("model requests = %d, want 2", n)
	}
	if p := e.escalatedProblems(t); !strings.Contains(p, "https://unknown.example.org/offer") {
		t.Errorf("escalated problems = %s, want the unknown link", p)
	}
	e.assertStoppedInvalid(t)
}

func TestInvalidThenValidDraftIsAccepted(t *testing.T) {
	bad := reply(t, withStep(step{2, "One more thing", "See https://unknown.example.org/offer for details."}))
	e := newDefaultEnv(t, bad, reply(t, cleanSteps()))
	e.mustRun(t)

	reqs := e.llm.Requests()
	if len(reqs) != 2 {
		t.Fatalf("model requests = %d, want 2", len(reqs))
	}
	if !strings.Contains(reqs[1].User, "https://unknown.example.org/offer") ||
		strings.Contains(reqs[0].User, "https://unknown.example.org/offer") {
		t.Errorf("only the second request should list the first reply's problems:\n%s", reqs[1].User)
	}
	if n := e.count(t, `SELECT count(*) FROM messages`); n != 3 {
		t.Errorf("messages = %d, want 3", n)
	}
	if en := e.currentEnrollment(t); en.Status != "pending_approval" {
		t.Errorf("enrolment status = %q, want pending_approval", en.Status)
	}
}

func TestUnparsableReplyGetsOneRetry(t *testing.T) {
	e := newDefaultEnv(t, `{"steps": "not a list"}`, reply(t, cleanSteps()))
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 2 {
		t.Errorf("model requests = %d, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM messages`); n != 3 {
		t.Errorf("messages = %d, want 3", n)
	}
}

func TestInventedPriceIsRejected(t *testing.T) {
	bad := reply(t, withStep(step{2, "One more thing", "A new site from me costs $499, done in a week."}))
	e := newDefaultEnv(t, bad, bad)
	e.mustRun(t)

	if p := e.escalatedProblems(t); !strings.Contains(p, "$499") {
		t.Errorf("escalated problems = %s, want the invented price", p)
	}
	e.assertStoppedInvalid(t)
}

func TestStepOneOverNinetyWordsIsRejected(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 91))
	bad := reply(t, withStep(step{1, "Your site", long}))
	e := newDefaultEnv(t, bad, bad)
	e.mustRun(t)

	if p := e.escalatedProblems(t); !strings.Contains(p, "step 1 is 91 words") {
		t.Errorf("escalated problems = %s, want step 1's word count", p)
	}
	e.assertStoppedInvalid(t)
}

func TestWrongStepNumbersAreRejected(t *testing.T) {
	bad := reply(t, cleanSteps()[:2])
	e := newDefaultEnv(t, bad, bad)
	e.mustRun(t)

	if p := e.escalatedProblems(t); !strings.Contains(p, "steps [1 2], want [1 2 3]") {
		t.Errorf("escalated problems = %s, want the step numbers", p)
	}
	e.assertStoppedInvalid(t)
}

func TestBadSubjectsAreRejected(t *testing.T) {
	cases := map[string]struct {
		subject, problem string
	}{
		"empty":          {"", "step 2: subject is empty"},
		"too long":       {strings.Repeat("s", 81), "step 2: subject is over 80 characters"},
		"invented price": {"A new site for $499", "step 2: subject: body states a price that is not in the profile: $499"},
		"unknown link":   {"See https://unknown.example.org", "step 2: subject: body links to https://unknown.example.org"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			bad := reply(t, withStep(step{2, c.subject, "The home page took over six seconds to load."}))
			e := newDefaultEnv(t, bad, bad)
			e.mustRun(t)

			if p := e.escalatedProblems(t); !strings.Contains(p, c.problem) {
				t.Errorf("escalated problems = %s, want %q", p, c.problem)
			}
			e.assertStoppedInvalid(t)
		})
	}
}

func TestRecipientPrefersPublishedOwnDomainAddress(t *testing.T) {
	cases := map[string]struct {
		ids  []identity
		want string
	}{
		"published before unpublished": {
			ids:  []identity{{"owner@" + leadDomain, false}, {"dentist@mail.example.org", true}},
			want: "dentist@mail.example.org",
		},
		"own domain before another domain such as free mail": {
			ids:  []identity{{"exampledental@mail.example.org", true}, {ownAddress, true}},
			want: ownAddress,
		},
		"unpublished when nothing is published": {
			ids:  []identity{{"owner@" + leadDomain, false}},
			want: "owner@" + leadDomain,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, c.ids, reply(t, cleanSteps()))
			e.mustRun(t)

			ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
			if err != nil {
				t.Fatalf("listing messages: %v", err)
			}
			if len(ms) == 0 || ms[0].To != c.want {
				t.Errorf("messages = %+v, want them addressed to %s", ms, c.want)
			}
		})
	}
}

func TestNoEmailIdentityStopsEnrollment(t *testing.T) {
	e := newEnv(t, nil, reply(t, cleanSteps()))
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 0 {
		t.Errorf("model requests = %d, want 0", n)
	}
	e.assertStoppedInvalid(t)
}

func TestBudgetErrorIsReturnedForRetry(t *testing.T) {
	e := newDefaultEnv(t)
	e.llm.FailNext(llm.ErrBudgetExceeded)

	if err := e.run(t); !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("error = %v, want ErrBudgetExceeded", err)
	}
	e.assertNothingQueued(t)
	if en := e.currentEnrollment(t); en.Status != "drafting" {
		t.Errorf("enrolment status = %q, want drafting", en.Status)
	}
}

func TestRequestContainsNoPageContent(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()))
	e.mustRun(t)

	r := e.llm.Requests()[0]
	for _, page := range []string{ownAddress, "http://" + leadDomain + "/home"} {
		if strings.Contains(r.System+r.User, page) {
			t.Errorf("request contains page content %q", page)
		}
	}
	for _, f := range findings {
		if !strings.Contains(r.User, f["Code"]) || !strings.Contains(r.User, f["Detail"]) {
			t.Errorf("request lacks finding %s", f["Code"])
		}
	}
}

func TestEnrollmentNotDraftingIsSkipped(t *testing.T) {
	e := newDefaultEnv(t)
	if err := e.campaigns.Stop(t.Context(), e.enrollment.ID, "manual"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 0 {
		t.Errorf("model requests = %d, want 0", n)
	}
	e.assertNothingQueued(t)
}
