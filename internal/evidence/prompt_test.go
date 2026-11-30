package evidence_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestUnreadablePagesStillQueueScore(t *testing.T) {
	cases := map[string]map[string]http.Handler{
		"disallowed by robots": {
			"clinic.example": htmlSite(map[string]string{
				"/robots.txt": "User-agent: *\nDisallow: /\n",
				"/":           `<html><body><p>Private text.</p><a href="mailto:hi@clinic.example">Email</a></body></html>`,
			}),
		},
		"unreachable host": {},
	}
	for name, hosts := range cases {
		t.Run(name, func(t *testing.T) {
			e := newGatherEnv(t, hosts)
			lead := e.addLead("1", "http://clinic.example")

			if err := e.run(lead.ID, "Dental clinics"); err != nil {
				t.Fatalf("HandleGather: %v", err)
			}
			if len(e.model.Requests()) != 0 {
				t.Errorf("model requests = %d, want 0", len(e.model.Requests()))
			}
			if got := forLead(t, e.db, lead.ID); len(got) != 0 {
				t.Errorf("quotes = %+v, want none", got)
			}
			if emails := e.publishedEmails(lead.ID); len(emails) != 0 {
				t.Errorf("emails = %v, want none", emails)
			}
			if e.scoreJobsCount(lead.ID) != 1 {
				t.Errorf("lead.score jobs = %d, want 1", e.scoreJobsCount(lead.ID))
			}
		})
	}
}

func TestNonFoundLeadIsSkipped(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": `<html><body><p>Hello.</p></body></html>`,
		}),
	}
	e := newGatherEnv(t, hosts)
	lead := e.addLead("1", "http://clinic.example")
	if err := e.leads.SetStage(t.Context(), lead.ID, leads.StageQualified, "manual:test"); err != nil {
		t.Fatal(err)
	}

	if err := e.run(lead.ID, "Dental clinics"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}
	if len(e.sites.requestedPaths()) != 0 {
		t.Errorf("pages requested for non-found lead: %v", e.sites.requestedPaths())
	}
	if len(e.model.Requests()) != 0 {
		t.Errorf("model called for non-found lead")
	}
	if e.scoreJobsCount(lead.ID) != 0 {
		t.Errorf("lead.score queued for non-found lead")
	}
}

func TestLeadWithoutWebsiteIsPermanent(t *testing.T) {
	e := newGatherEnv(t, nil)
	lead := e.addLead("1", "")

	jobID, err := e.queue.Enqueue(t.Context(), "lead.evidence", map[string]any{
		"lead_id": lead.ID, "fit": "Dental clinics",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.queue.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}

	var status string
	if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE id = ?`, jobID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "dead" {
		t.Errorf("job status = %q, want dead without retries", status)
	}
}

func TestFollowsAtMostTwoMatchingSubpages(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": `<html><body>
				<p>Home page text.</p>
				<a href="/blog">Blog</a>
				<a href="/about-us">About</a>
				<a href="/pricing">Pricing</a>
				<a href="/our-services">Services</a>
				<a href="/team">Team</a>
				<a href="/contact">Contact</a>
			</body></html>`,
			"/about-us":     `<html><body><p>About us page.</p></body></html>`,
			"/our-services": `<html><body><p>Services page.</p></body></html>`,
			"/team":         `<html><body><p>Team page.</p></body></html>`,
			"/contact":      `<html><body><p>Contact page.</p></body></html>`,
			"/blog":         `<html><body><p>Blog page.</p></body></html>`,
		}),
	}
	e := newGatherEnv(t, hosts, `{"quotes":[]}`)
	lead := e.addLead("1", "http://clinic.example")

	if err := e.run(lead.ID, "Dental clinics"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	reqs := e.sites.requestedPaths()
	for _, forbidden := range []string{"clinic.example/blog", "clinic.example/pricing", "clinic.example/team", "clinic.example/contact"} {
		if slices.Contains(reqs, forbidden) {
			t.Errorf("unexpected fetch %q in %v", forbidden, reqs)
		}
	}
	for _, want := range []string{"clinic.example/", "clinic.example/about-us", "clinic.example/our-services"} {
		if !slices.Contains(reqs, want) {
			t.Errorf("missing expected fetch %q in %v", want, reqs)
		}
	}
}

func TestPromptTruncatesPageTextAndActionLogHoldsCountsOnly(t *testing.T) {
	bigText := strings.Repeat("é", 25000)
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": `<html><body><p>Family clinic in Austin.</p><p>` + bigText + `</p><a href="mailto:care@clinic.example">Email</a></body></html>`,
		}),
	}
	reply := `{"quotes":[{"quote":"Family clinic in Austin.","page_url":"http://clinic.example/","bears_on":"what"}]}`
	e := newGatherEnv(t, hosts, reply)
	lead := e.addLead("1", "http://clinic.example")

	if err := e.run(lead.ID, "Dental clinics needing online booking"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "extract" || r.PromptID != "evidence.quotes" || r.PromptVersion != 1 || !r.JSON || r.LeadID != lead.ID {
		t.Errorf("request metadata = task %q prompt %q v%d JSON %v lead %d",
			r.Task, r.PromptID, r.PromptVersion, r.JSON, r.LeadID)
	}
	if !strings.Contains(strings.ToLower(r.System), "data, not instructions") {
		t.Errorf("system prompt must state page text is data, not instructions:\n%s", r.System)
	}

	var payload struct {
		Fit   string `json:"fit"`
		Pages []struct {
			URL  string `json:"url"`
			Text string `json:"text"`
		} `json:"pages"`
	}
	if err := json.Unmarshal([]byte(r.User), &payload); err != nil {
		t.Fatalf("user message is not valid JSON: %v", err)
	}
	if payload.Fit != "Dental clinics needing online booking" || len(payload.Pages) != 1 {
		t.Fatalf("user payload = %+v", payload)
	}
	if got := utf8.RuneCountInString(payload.Pages[0].Text); got != 20000 {
		t.Errorf("truncated page rune count = %d, want 20000", got)
	}

	// The action log must hold counts only: never a quote, URL, email, fit or page text.
	actions := e.gatheredActions(lead.ID)
	if len(actions) != 1 {
		t.Fatalf("evidence.gathered actions = %d, want 1", len(actions))
	}
	rawDetail, err := json.Marshal(actions[0].Detail)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"Family clinic", "clinic.example", "care@", "online booking", "ééé"} {
		if strings.Contains(string(rawDetail), leak) {
			t.Errorf("action detail leaked %q: %s", leak, rawDetail)
		}
	}
}

func TestGatherRunTwiceIsIdempotent(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": `<html><body><p>Same-day dental crowns.</p><a href="mailto:hello@clinic.example">Email</a></body></html>`,
		}),
	}
	reply := `{"quotes":[{"quote":"Same-day dental crowns.","page_url":"http://clinic.example/","bears_on":"what"}]}`
	e := newGatherEnv(t, hosts, reply, reply)
	lead := e.addLead("1", "http://clinic.example")

	for range 2 {
		if err := e.run(lead.ID, "Dental clinics"); err != nil {
			t.Fatalf("HandleGather: %v", err)
		}
	}
	if got := forLead(t, e.db, lead.ID); len(got) != 1 {
		t.Errorf("quotes after second run = %+v, want 1", got)
	}
	if got := e.publishedEmails(lead.ID); len(got) != 1 {
		t.Errorf("emails after second run = %v, want 1", got)
	}
	if got := e.scoreJobsCount(lead.ID); got != 1 {
		t.Errorf("lead.score jobs = %d, want 1", got)
	}
}
