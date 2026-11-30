package evidence_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
)

func TestQuoteMustAppearOnThePage(t *testing.T) {
	longText := strings.Repeat("a", 301)
	exact300 := strings.Repeat("é", 300)
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": fmt.Sprintf(`<html><body>
				<p>We fit ceramic   crowns
				in one visit.</p>
				<p>%s</p>
				<p>%s</p>
				<a href="/about">About us</a>
			</body></html>`, exact300, longText),
			"/about": `<html><body><p>Serving Austin families since 2004.</p></body></html>`,
		}),
	}
	reply, err := json.Marshal(map[string]any{
		"quotes": []map[string]string{
			// Exact match after collapsing whitespace: kept.
			{"quote": "We fit ceramic\tcrowns  in one visit.", "page_url": "http://clinic.example/", "bears_on": "what"},
			// Exact 300 runes: kept.
			{"quote": exact300, "page_url": "http://clinic.example/", "bears_on": "need"},
			// Reworded by the model: dropped.
			{"quote": "They fit ceramic crowns in a single visit.", "page_url": "http://clinic.example/", "bears_on": "what"},
			// Wrong case: dropped.
			{"quote": "we fit ceramic crowns in one visit.", "page_url": "http://clinic.example/", "bears_on": "what"},
			// Quote from /about attributed to /: dropped.
			{"quote": "Serving Austin families since 2004.", "page_url": "http://clinic.example/", "bears_on": "who"},
			// Page URL not read: dropped.
			{"quote": "Serving Austin families since 2004.", "page_url": "http://clinic.example/pricing", "bears_on": "who"},
			// Over 300 characters: dropped.
			{"quote": longText, "page_url": "http://clinic.example/", "bears_on": "need"},
			// Invalid bears_on: dropped.
			{"quote": "Serving Austin families since 2004.", "page_url": "http://clinic.example/about", "bears_on": "price"},
			// Empty quote: dropped.
			{"quote": "   ", "page_url": "http://clinic.example/", "bears_on": "what"},
			// Valid quote on /about: kept.
			{"quote": "Serving Austin families since 2004.", "page_url": "http://clinic.example/about", "bears_on": "who"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	e := newGatherEnv(t, hosts, string(reply))
	lead := e.addLead("1", "http://clinic.example")

	if err := e.run(lead.ID, "Independent dental clinics in Austin"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	got := forLead(t, e.db, lead.ID)
	want := []string{
		"We fit ceramic crowns in one visit.",
		exact300,
		"Serving Austin families since 2004.",
	}
	if !slices.Equal(texts(got), want) {
		t.Fatalf("kept quotes = %q, want %q", texts(got), want)
	}
	if got[0].PageURL != "http://clinic.example/" || got[0].BearsOn != "what" {
		t.Errorf("quote 0 = %+v, want page / and bears_on what", got[0])
	}
	if got[2].PageURL != "http://clinic.example/about" || got[2].BearsOn != "who" {
		t.Errorf("quote 2 = %+v, want page /about and bears_on who", got[2])
	}

	actions := e.gatheredActions(lead.ID)
	if len(actions) != 1 {
		t.Fatalf("evidence.gathered actions = %d, want 1", len(actions))
	}
	detail := actions[0].Detail
	if detail["pages"] != float64(2) || detail["quotes_kept"] != float64(3) ||
		detail["quotes_dropped"] != float64(7) || detail["addresses"] != float64(0) {
		t.Errorf("action detail = %+v, want pages=2 quotes_kept=3 quotes_dropped=7 addresses=0", detail)
	}
	if e.scoreJobsCount(lead.ID) != 1 {
		t.Errorf("lead.score jobs = %d, want 1", e.scoreJobsCount(lead.ID))
	}
}

func TestEvidenceOnlyFromOwnSite(t *testing.T) {
	clinicHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body>
				<p>Local accounting studio in Austin.</p>
				<a href="http://external.example/about">External About</a>
				<a href="/services">Redirected Services</a>
				<a href="/contact">Own Contact</a>
			</body></html>`)
		case "/services":
			// Redirects off the lead's domain; the destination must not be used.
			http.Redirect(w, r, "http://redirected.example/services", http.StatusFound)
		case "/contact":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body><p>Book by phone only.</p><a href="mailto:hello@clinic.example">Email</a></body></html>`)
		default:
			http.NotFound(w, r)
		}
	})
	hosts := map[string]http.Handler{
		"clinic.example": clinicHandler,
		"external.example": htmlSite(map[string]string{
			"/about": `<html><body><p>External page that must never be fetched.</p><a href="mailto:bad@external.example">Email</a></body></html>`,
		}),
		"redirected.example": htmlSite(map[string]string{
			"/services": `<html><body><p>Off-domain redirected services text.</p><a href="mailto:leak@redirected.example">Email</a></body></html>`,
		}),
	}
	reply := `{"quotes":[
		{"quote":"Local accounting studio in Austin.","page_url":"http://clinic.example/","bears_on":"what"},
		{"quote":"Off-domain redirected services text.","page_url":"http://redirected.example/services","bears_on":"what"},
		{"quote":"Book by phone only.","page_url":"http://clinic.example/contact","bears_on":"need"}
	]}`

	e := newGatherEnv(t, hosts, reply)
	lead := e.addLead("1", "http://clinic.example")

	if err := e.run(lead.ID, "Small accounting firms"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	if slices.Contains(e.sites.dialledHosts(), "external.example") {
		t.Errorf("external.example was dialled (%v), want no other domain followed", e.sites.dialledHosts())
	}
	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	if strings.Contains(reqs[0].User, "Off-domain redirected") || strings.Contains(reqs[0].User, "redirected.example") {
		t.Errorf("off-domain redirected page reached the model:\n%s", reqs[0].User)
	}
	got := forLead(t, e.db, lead.ID)
	want := []string{"Local accounting studio in Austin.", "Book by phone only."}
	if !slices.Equal(texts(got), want) {
		t.Fatalf("kept quotes = %q, want %q", texts(got), want)
	}
	if emails := e.publishedEmails(lead.ID); !slices.Equal(emails, []string{"hello@clinic.example"}) {
		t.Errorf("published emails = %v, want [hello@clinic.example]", emails)
	}
}

func TestHomeRedirectOffDomainIsNotUsed(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://parked.example/", http.StatusMovedPermanently)
		}),
		"parked.example": htmlSite(map[string]string{
			"/": `<html><body><p>Domain for sale.</p><a href="mailto:sales@parked.example">Buy</a></body></html>`,
		}),
	}

	e := newGatherEnv(t, hosts)
	lead := e.addLead("1", "http://clinic.example")

	if err := e.run(lead.ID, "Dental clinics"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}
	if len(e.model.Requests()) != 0 {
		t.Errorf("model requests = %d, want 0 when home redirected off-domain", len(e.model.Requests()))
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
}

func TestPublishedEmailsBecomeIdentities(t *testing.T) {
	hosts := map[string]http.Handler{
		"studio.example": htmlSite(map[string]string{
			"/": `<html><body>
				<p>Independent design studio.</p>
				<a href="mailto:hello@studio.example">Hello</a>
				<a href="mailto:taken@studio.example">Taken</a>
				<a href="/contact">Contact</a>
			</body></html>`,
			"/contact": `<html><body>
				<p>Reach us at hello@studio.example or bookings@studio.example.</p>
			</body></html>`,
		}),
	}
	reply := `{"quotes":[{"quote":"Independent design studio.","page_url":"http://studio.example/","bears_on":"what"}]}`

	e := newGatherEnv(t, hosts, reply)
	other := e.addLead("other", "", leads.Identity{Channel: "email", Kind: "email", Value: "taken@studio.example"})
	lead := e.addLead("1", "http://studio.example")

	if err := e.run(lead.ID, "Design studios"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	want := []string{"hello@studio.example", "bookings@studio.example"}
	if got := e.publishedEmails(lead.ID); !slices.Equal(got, want) {
		t.Errorf("published emails = %v, want %v", got, want)
	}
	otherIDs, err := e.leads.Identities(t.Context(), other.ID)
	if err != nil || len(otherIDs) != 1 || otherIDs[0].Normalized != "taken@studio.example" {
		t.Errorf("other lead identities = %+v (err %v), want taken@studio.example kept", otherIDs, err)
	}
	actions := e.gatheredActions(lead.ID)
	if len(actions) != 1 || actions[0].Detail["addresses"] != float64(2) {
		t.Errorf("evidence.gathered actions = %+v, want addresses=2", actions)
	}
}

func TestAtMostFiveQuotes(t *testing.T) {
	hosts := map[string]http.Handler{
		"shop.example": htmlSite(map[string]string{
			"/": `<html><body>
				<p>Quote one on home.</p>
				<p>Quote two on home.</p>
				<p>Quote three on home.</p>
				<p>Quote four on home.</p>
				<p>Quote five on home.</p>
				<p>Quote six on home.</p>
				<p>Quote seven on home.</p>
			</body></html>`,
		}),
	}
	reply := `{"quotes":[
		{"quote":"Quote one on home.","page_url":"http://shop.example/","bears_on":"what"},
		{"quote":"Quote one on home.","page_url":"http://shop.example/","bears_on":"what"},
		{"quote":"Quote two on home.","page_url":"http://shop.example/","bears_on":"who"},
		{"quote":"Quote three on home.","page_url":"http://shop.example/","bears_on":"need"},
		{"quote":"Quote four on home.","page_url":"http://shop.example/","bears_on":"what"},
		{"quote":"Quote five on home.","page_url":"http://shop.example/","bears_on":"who"},
		{"quote":"Quote six on home.","page_url":"http://shop.example/","bears_on":"need"},
		{"quote":"Quote seven on home.","page_url":"http://shop.example/","bears_on":"what"}
	]}`

	e := newGatherEnv(t, hosts, reply)
	lead := e.addLead("1", "http://shop.example")

	if err := e.run(lead.ID, "Local shops"); err != nil {
		t.Fatalf("HandleGather: %v", err)
	}

	got := forLead(t, e.db, lead.ID)
	want := []string{
		"Quote one on home.",
		"Quote two on home.",
		"Quote three on home.",
		"Quote four on home.",
		"Quote five on home.",
	}
	if !slices.Equal(texts(got), want) {
		t.Fatalf("kept quotes = %q, want %q", texts(got), want)
	}
	actions := e.gatheredActions(lead.ID)
	if len(actions) != 1 || actions[0].Detail["quotes_kept"] != float64(5) || actions[0].Detail["quotes_dropped"] != float64(3) {
		t.Errorf("action detail = %+v, want quotes_kept=5 quotes_dropped=3", actions)
	}
}

func TestModelFailureStoresNothing(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{
			"/": `<html><body><p>We serve families in Austin.</p><a href="mailto:info@clinic.example">Email</a></body></html>`,
		}),
	}
	cases := []struct {
		name    string
		failErr error
		reply   string
	}{
		{name: "model error", failErr: llm.ErrBudgetExceeded},
		{name: "empty reply", reply: ""},
		{name: "blank reply", reply: "   \n  "},
		{name: "not json", reply: "Here are the quotes from the page."},
		{name: "missing quotes field", reply: `{}`},
		{name: "null quotes field", reply: `{"quotes":null}`},
		{name: "wrong quotes type", reply: `{"quotes":"none"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e gatherEnv
			if tc.failErr != nil {
				e = newGatherEnv(t, hosts)
				e.model.FailNext(tc.failErr)
			} else {
				e = newGatherEnv(t, hosts, tc.reply)
			}
			lead := e.addLead("1", "http://clinic.example")

			jobID, err := e.queue.Enqueue(t.Context(), "lead.evidence", map[string]any{
				"lead_id": lead.ID, "fit": "Dental clinics",
			})
			if err != nil {
				t.Fatalf("enqueue: %v", err)
			}
			if _, err := e.queue.RunOnce(t.Context()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}

			var status string
			if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE id = ?`, jobID).Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status != "queued" {
				t.Errorf("job status = %q, want queued for retry", status)
			}
			if got := forLead(t, e.db, lead.ID); len(got) != 0 {
				t.Errorf("quotes stored on failure: %+v", got)
			}
			if emails := e.publishedEmails(lead.ID); len(emails) != 0 {
				t.Errorf("email identities stored on failure: %v", emails)
			}
			if actions := e.gatheredActions(lead.ID); len(actions) != 0 {
				t.Errorf("evidence.gathered actions stored on failure: %+v", actions)
			}
			if e.scoreJobsCount(lead.ID) != 0 {
				t.Errorf("lead.score queued on failure")
			}
			gotLead, err := e.leads.Get(t.Context(), lead.ID)
			if err != nil {
				t.Fatal(err)
			}
			if gotLead.Stage != leads.StageFound {
				t.Errorf("lead stage = %q, want found", gotLead.Stage)
			}
		})
	}
}
