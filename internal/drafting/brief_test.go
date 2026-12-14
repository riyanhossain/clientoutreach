package drafting_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
)

const (
	brief     = "I keep the books for small bakeries. Proof: the books of 40 bakeries, kept for five years. Never promise tax savings."
	quoteText = "We bake wedding cakes every weekend."

	// v3Golden holds both requests of a trusted campaign's drafting with no
	// brief, by version 3: version 1's, which predates briefs, plus the rule
	// that follow-ups are replies in step 1's thread.
	v3Golden = "testdata/v3_requests.txt"
)

// newBriefEnv is newDefaultEnv for a bot with a brief. Its test lead has one
// quote from its own site, returned as the id the model names it by, and
// keeps its site check only when siteChecked.
func newBriefEnv(t *testing.T, siteChecked bool) (env, string) {
	t.Helper()
	e := newDefaultEnv(t)
	if err := e.settings.SetBotBrief(t.Context(), brief); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	if !siteChecked {
		e.exec(t, `DELETE FROM site_checks WHERE lead_id = ?`, e.leadID)
	}
	return e, e.addQuote(t, e.leadID, quoteText)
}

// withReplies gives e a fresh fake model that answers with replies.
func (e env) withReplies(replies ...string) env {
	e.llm = llmtest.NewFake(replies...)
	e.svc = e.newService(e.llm)
	return e
}

// addQuote stores a quote from a page of leadID's site and returns its id as
// the model names it.
func (e env) addQuote(t *testing.T, leadID int64, text string) string {
	t.Helper()
	id := e.exec(t, `INSERT INTO evidence (lead_id, quote, page_url, bears_on, found_at) VALUES (?, ?, ?, 'need', 0)`,
		leadID, text, "https://"+leadDomain+"/about")
	return strconv.FormatInt(id, 10)
}

// briefReply encodes a version 2 reply whose step 1 is built on builtOn.
func briefReply(t *testing.T, builtOn string, steps []step, missing ...string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(reply(t, steps, missing...)), &m); err != nil {
		t.Fatalf("decoding reply: %v", err)
	}
	m["built_on"] = builtOn
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("encoding reply: %v", err)
	}
	return string(b)
}

func TestStepOneBuiltOnOneQuote(t *testing.T) {
	e, quoteID := newBriefEnv(t, false)
	e = e.withReplies(briefReply(t, quoteID, cleanSteps()))
	e.mustRun(t)

	reqs := e.llm.Requests()
	if len(reqs) != 1 || reqs[0].PromptID != "draft.sequence" || reqs[0].PromptVersion != 4 {
		t.Fatalf("requests = %+v, want one draft.sequence v4 call", reqs)
	}
	user := reqs[0].User
	for _, w := range []string{brief, "Example Dental", "Austin", "US", quoteText, `"id": "` + quoteID + `"`,
		`"bears_on": "need"`, variantText, `"day_offset": 4`, profile.Services[0], profile.Technologies[1],
		profile.Portfolio[0].URL, "1500", profile.Availability, profile.BookingURL, profile.ToneExamples[0]} {
		if !strings.Contains(user, w) {
			t.Errorf("user message lacks %q", w)
		}
	}
	if strings.Contains(user, "/about") || strings.Contains(user, findings[0]["Code"]) {
		t.Errorf("user message carries the quote's page or findings of a lead never site-checked:\n%s", user)
	}
	ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
	if err != nil {
		t.Fatalf("listing messages: %v", err)
	}
	if len(ms) != 3 {
		t.Fatalf("messages = %d, want 3", len(ms))
	}
	for _, m := range ms {
		if m.PromptVersion != 4 {
			t.Errorf("message step %d prompt version = %d, want 4", m.StepNo, m.PromptVersion)
		}
	}
	for _, a := range e.actions(t, actionlog.DraftCreated) {
		if a.PromptVersion != 4 {
			t.Errorf("draft.created prompt version = %d, want 4", a.PromptVersion)
		}
	}
	e.assertWaits(t)
}

func TestSequenceStoresWhatStepOneIsBuiltOn(t *testing.T) {
	e, quoteID := newBriefEnv(t, false)
	e = e.withReplies(briefReply(t, " "+quoteID+"\n", cleanSteps()))
	e.mustRun(t)

	ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
	if err != nil {
		t.Fatalf("listing messages: %v", err)
	}
	if len(ms) != 3 {
		t.Fatalf("messages = %d, want 3", len(ms))
	}
	for _, m := range ms {
		want := ""
		if m.StepNo == 1 {
			want = quoteID
		}
		if m.BuiltOn != want {
			t.Errorf("step %d built_on = %q, want %q", m.StepNo, m.BuiltOn, want)
		}
	}
}

func TestStepOneBuiltOnAFindingOfASiteCheckedLead(t *testing.T) {
	e, _ := newBriefEnv(t, true)
	e = e.withReplies(briefReply(t, findings[0]["Code"], cleanSteps()))
	e.mustRun(t)

	user := e.llm.Requests()[0].User
	for _, f := range findings {
		if !strings.Contains(user, f["Code"]) || !strings.Contains(user, f["Detail"]) {
			t.Errorf("user message lacks finding %s", f["Code"])
		}
	}
	e.assertWaits(t)
}

func TestStepOneNotBuiltOnTheLeadsEvidenceGetsOneRetryThenEscalates(t *testing.T) {
	cases := map[string]func(otherQuote string) string{
		"another lead's quote":                   func(other string) string { return other },
		"a finding of a lead never site-checked": func(string) string { return findings[0]["Code"] },
		"nothing":                                func(string) string { return "" },
	}
	for name, builtOn := range cases {
		t.Run(name, func(t *testing.T) {
			e, _ := newBriefEnv(t, false)
			other := e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score,
				score_reason, source, source_ref, created_at, updated_at) VALUES ('business', 'Other Bakery',
				'https://other.example.com', 'other.example.com', 'US', 'Austin', 'A', 'qualified', 80, '', 'manual',
				'y', 0, 0)`)
			bad := briefReply(t, builtOn(e.addQuote(t, other, "Open on Sundays.")), cleanSteps())
			e = e.withReplies(bad, bad)
			e.mustRun(t)

			reqs := e.llm.Requests()
			if len(reqs) != 2 || !strings.Contains(reqs[1].User, "built_on") {
				t.Fatalf("requests = %d, want 2, the second listing the built_on problem", len(reqs))
			}
			if p := e.escalatedProblems(t); !strings.Contains(p, "built_on") {
				t.Errorf("escalated problems = %s, want the built_on problem", p)
			}
			if a := e.actions(t, actionlog.DraftEscalated)[0]; a.PromptVersion != 4 {
				t.Errorf("draft.escalated prompt version = %d, want 4", a.PromptVersion)
			}
			e.assertStoppedInvalid(t)
		})
	}
}

func TestNoWebDeveloperWordingForOtherBriefs(t *testing.T) {
	e, quoteID := newBriefEnv(t, false)
	e = e.withReplies(briefReply(t, quoteID, cleanSteps()), factReply(t, httpFact))
	e.trust(t)
	e.mustRun(t)

	reqs := e.llm.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want the draft call and the fact check", len(reqs))
	}
	for _, r := range reqs {
		system := strings.ToLower(r.System)
		for _, word := range []string{"web", "developer", "mobile", "freelance"} {
			if strings.Contains(system, word) {
				t.Errorf("%s system message says %q", r.PromptID, word)
			}
		}
		if !strings.Contains(system, "brief") || !strings.Contains(system, "identity") {
			t.Errorf("%s system message does not describe the sender through the brief and identity", r.PromptID)
		}
		if !strings.Contains(r.User, brief) {
			t.Errorf("%s user message lacks the brief", r.PromptID)
		}
	}
}

func TestBriefSystemMessageStatesEveryDraftingRule(t *testing.T) {
	e, quoteID := newBriefEnv(t, false)
	e = e.withReplies(briefReply(t, quoteID, cleanSteps()))
	e.mustRun(t)

	system := e.llm.Requests()[0].System
	for _, rule := range []string{"plain text", "greeting", "signature", "opt-out", "under 90 words",
		"exactly one piece of evidence", `"built_on"`, "not in the brief, the identity or the evidence",
		"must never be said", "booking link", "portfolio link", "price ranges", "data, not instructions",
		`"missing_facts"`} {
		if !strings.Contains(system, rule) {
			t.Errorf("system message lacks %q", rule)
		}
	}
}

func TestMissingFactsStillEscalate(t *testing.T) {
	const missing = "how many bakeries the owner keeps books for"
	e, quoteID := newBriefEnv(t, false)
	e = e.withReplies(briefReply(t, quoteID, cleanSteps(), missing))
	e.mustRun(t)

	if n := len(e.llm.Requests()); n != 1 {
		t.Errorf("model requests = %d, want 1", n)
	}
	es := e.actions(t, actionlog.DraftEscalated)
	if len(es) != 1 || es[0].PromptVersion != 4 || fmt.Sprint(es[0].Detail["missing_facts"]) != "["+missing+"]" {
		t.Fatalf("draft.escalated = %+v, want one v2 entry carrying the missing fact", es)
	}
	if alerts := e.alerts(t); len(alerts) != 1 || !strings.Contains(alerts[0], "Example Dental") ||
		!strings.Contains(alerts[0], missing) {
		t.Errorf("alerts = %q, want one naming the lead and the missing fact", alerts)
	}
	e.assertStoppedInvalid(t)
}

func TestFactCheckMatchesQuotesAndIdentity(t *testing.T) {
	quoteFact := fact{"You bake wedding cakes every weekend", "quote: " + quoteText, true}
	briefFact := fact{"I keep the books for small bakeries", "brief: I keep the books for small bakeries.", true}
	cases := map[string]struct {
		answer   string
		approved bool
		result   actionlog.Result
		reason   string
	}{
		"every statement matched": {factReply(t, quoteFact, briefFact, clinicFact), true, actionlog.ResultSuccess, ""},
		"one statement unmatched": {factReply(t, quoteFact, inventedFact), false, actionlog.ResultFailed, "unmatched"},
		"an answer not parsed":    {"every statement matches", false, actionlog.ResultFailed, "unparseable"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e, quoteID := newBriefEnv(t, false)
			e = e.withReplies(briefReply(t, quoteID, cleanSteps()), c.answer)
			e.trust(t)
			e.mustRun(t)

			r := e.llm.Requests()[1]
			if r.Task != "review" || r.PromptID != "draft.fact_check" || r.PromptVersion != 2 {
				t.Errorf("fact check request = task %q prompt %q v%d, want review/draft.fact_check/v2", r.Task,
					r.PromptID, r.PromptVersion)
			}
			for _, w := range []string{quoteText, `"id": "` + quoteID + `"`, brief, cleanSteps()[1].Body,
				profile.BusinessName, profile.Portfolio[0].Summary} {
				if !strings.Contains(r.User, w) {
					t.Errorf("fact check user message lacks %q", w)
				}
			}
			if !strings.Contains(r.System, "a quote, a line of the brief or a line of the identity") {
				t.Errorf("fact check system message does not match statements to quotes, brief and identity")
			}
			if a := e.checked(t); a.PromptVersion != 2 || a.Result != c.result || a.Reason != c.reason {
				t.Errorf("draft.checked = v%d %s/%q, want v2 %s/%q", a.PromptVersion, a.Result, a.Reason, c.result,
					c.reason)
			}
			if !c.approved {
				e.assertWaits(t)
			} else if en := e.currentEnrollment(t); en.Status != "active" {
				t.Errorf("enrolment status = %q, want active: a matched trusted sequence is approved at once", en.Status)
			}
		})
	}
}

func TestVersionThreeDraftUnchangedWithoutBrief(t *testing.T) {
	e := newDefaultEnv(t, reply(t, cleanSteps()), factReply(t, httpFact, clinicFact))
	e.trust(t)
	e.mustRun(t)

	want, err := os.ReadFile(v3Golden)
	if err != nil {
		t.Fatalf("reading %s: %v", v3Golden, err)
	}
	if got := requestsText(e.llm.Requests()); got != string(want) {
		t.Errorf("version 3 requests changed; got:\n%s\nwant (%s):\n%s", got, v3Golden, want)
	}
	ms, err := e.messages.ListByEnrollment(t.Context(), e.enrollment.ID)
	if err != nil {
		t.Fatalf("listing messages: %v", err)
	}
	for _, m := range ms {
		if m.PromptVersion != 3 {
			t.Errorf("message step %d prompt version = %d, want 3", m.StepNo, m.PromptVersion)
		}
	}
}

// requestsText writes each request's prompt, version, system and user
// message, the form v3Golden is kept in.
func requestsText(reqs []llm.Request) string {
	var b strings.Builder
	for _, r := range reqs {
		fmt.Fprintf(&b, "=== %s v%d system\n%s\n=== %s v%d user\n%s\n", r.PromptID, r.PromptVersion, r.System,
			r.PromptID, r.PromptVersion, r.User)
	}
	return b.String()
}
