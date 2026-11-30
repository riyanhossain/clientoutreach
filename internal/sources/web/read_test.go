package web_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
)

func TestPlatformsAndDirectoriesNeverFetched(t *testing.T) {
	blockedURLs := []string{
		"http://yelp.com/biz/example",
		"http://www.yelp.com/biz/example",
		"http://linkedin.com/company/example",
		"http://m.facebook.com/example",
		"http://clutch.co/profile/example",
		"http://maps.google.com/?q=example",
		"http://shop.wixsite.com/example",
		"http://trustpilot.com/review/example.com",
		"http://tripadvisor.com/Restaurant_Review",
		"http://linktr.ee/example",
		"http://yellowpages.com/austin-tx/plumbers",
		"http://x.com/example",
		"http://instagram.com/example",
	}

	t.Run("direct listing and site reads never dial blocked hosts", func(t *testing.T) {
		hosts := map[string]http.Handler{}
		for _, u := range blockedURLs {
			host := strings.SplitN(strings.TrimPrefix(u, "http://"), "/", 2)[0]
			hosts[host] = htmlSite(map[string]string{"/": `<html><body>Should never be fetched</body></html>`})
		}
		e := newWebEnv(t, hosts)

		for _, mode := range []string{"listing", "site"} {
			for _, u := range blockedURLs {
				if err := e.runRead(0, u, mode, "plumbers"); err != nil {
					t.Fatalf("HandleRead(%s, %s): %v", mode, u, err)
				}
			}
		}

		if got := e.sites.dialledHosts(); len(got) != 0 {
			t.Fatalf("dialled blocked hosts %v, want none", got)
		}
		if len(e.model.Requests()) != 0 {
			t.Fatalf("model requests = %d, want 0", len(e.model.Requests()))
		}
		if got := e.queuedJobs("source.web.read"); len(got) != 0 {
			t.Fatalf("queued %d source.web.read jobs, want 0", len(got))
		}
		if got := e.queuedJobs("lead.evidence"); len(got) != 0 {
			t.Fatalf("queued %d lead.evidence jobs, want 0", len(got))
		}
		actions := e.pageReadActions()
		if len(actions) != 2*len(blockedURLs) {
			t.Fatalf("source.page_read actions = %d, want %d", len(actions), 2*len(blockedURLs))
		}
		for _, a := range actions {
			if a.Result != actionlog.ResultSkipped || a.Reason != "blocked_host" {
				t.Errorf("action = (%s, %q), want (skipped, blocked_host)", a.Result, a.Reason)
			}
		}
	})

	t.Run("listing page drops blocked links even if model names them", func(t *testing.T) {
		hosts := map[string]http.Handler{
			"assoc.example": htmlSite(map[string]string{
				"/members": `<html><body>
					<a href="http://acme.example/">Acme</a>
					<a href="http://www.yelp.com/biz/acme">Acme on Yelp</a>
					<a href="http://linkedin.com/company/acme">Acme on LinkedIn</a>
					<a href="http://beta.wixsite.com/site">Beta on Wix</a>
				</body></html>`,
			}),
		}
		reply := `{"businesses":[
			{"name":"Acme","website":"http://acme.example/"},
			{"name":"Acme Yelp","website":"http://www.yelp.com/biz/acme"},
			{"name":"Acme LinkedIn","website":"http://linkedin.com/company/acme"},
			{"name":"Beta Wix","website":"http://beta.wixsite.com/site"}
		]}`
		e := newWebEnv(t, hosts, reply)

		if err := e.runRead(0, "http://assoc.example/members", "listing", "plumbers"); err != nil {
			t.Fatalf("HandleRead: %v", err)
		}

		got := e.queuedJobs("source.web.read")
		if len(got) != 1 {
			t.Fatalf("queued %d site reads, want 1 (only acme.example): %+v", len(got), got)
		}
		var p struct {
			URL string `json:"url"`
			As  string `json:"as"`
		}
		if err := json.Unmarshal([]byte(got[0].payload), &p); err != nil {
			t.Fatal(err)
		}
		if p.URL != "http://acme.example/" || p.As != "site" {
			t.Errorf("queued payload = %+v, want url=http://acme.example/ as=site", p)
		}
	})

	t.Run("redirect onto a blocked host is dropped before model", func(t *testing.T) {
		hosts := map[string]http.Handler{
			"brand.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					http.NotFound(w, r)
					return
				}
				http.Redirect(w, r, "http://facebook.com/brand", http.StatusFound)
			}),
			"facebook.com": htmlSite(map[string]string{
				"/brand": `<html><body><p>Brand on Facebook</p><a href="mailto:hi@brand.example">Email</a></body></html>`,
			}),
		}
		e := newWebEnv(t, hosts)

		if err := e.runRead(0, "http://brand.example/", "site", "plumbers"); err != nil {
			t.Fatalf("HandleRead: %v", err)
		}

		if len(e.model.Requests()) != 0 {
			t.Fatalf("model called after redirect to facebook.com")
		}
		stored, err := e.leads.List(t.Context(), leads.Filter{})
		if err != nil || len(stored) != 0 {
			t.Fatalf("stored leads = %d (err %v), want 0", len(stored), err)
		}
		actions := e.pageReadActions()
		if len(actions) != 1 || actions[0].Reason != "blocked_host" {
			t.Fatalf("actions = %+v, want 1 blocked_host skip", actions)
		}
	})
}

func TestCountryOnlyFromThePage(t *testing.T) {
	cases := []struct {
		name        string
		html        string
		reply       string
		wantCountry string
	}{
		{
			name: "verbatim address on page sets country",
			html: `<html><body><h1>Acme Plumbing</h1><p>400 Congress Ave, Austin, TX 78701, USA</p></body></html>`,
			reply: `{"own_site":true,"name":"Acme Plumbing","city":"Austin",
				"address":"400 Congress Ave, Austin, TX 78701, USA","country":"US"}`,
			wantCountry: "US",
		},
		{
			name: "whitespace collapsed verbatim address matches and normalises country",
			html: `<html><body><h1>Bristol Studio Ltd</h1><p>12 King   Street,
				Bristol BS1 4EF, UK</p></body></html>`,
			reply: `{"own_site":true,"name":"Bristol Studio Ltd","city":"Bristol",
				"address":"12 King Street, Bristol BS1 4EF, UK","country":"gb"}`,
			wantCountry: "GB",
		},
		{
			name:        "empty address leaves country empty even if model guesses one",
			html:        `<html><body><h1>Online Agency</h1><p>We work with clients everywhere.</p></body></html>`,
			reply:       `{"own_site":true,"name":"Online Agency","city":"Austin","address":"","country":"US"}`,
			wantCountry: "",
		},
		{
			name:        "invented address not on page leaves country empty",
			html:        `<html><body><h1>Remote Studio</h1><p>Design and branding services.</p></body></html>`,
			reply:       `{"own_site":true,"name":"Remote Studio","city":"Austin","address":"100 Main St, Austin, TX","country":"US"}`,
			wantCountry: "",
		},
		{
			name:        "wrong-case or reworded address leaves country empty",
			html:        `<html><body><h1>Acme Plumbing</h1><p>400 Congress Ave, Austin, TX 78701</p></body></html>`,
			reply:       `{"own_site":true,"name":"Acme Plumbing","city":"Austin","address":"400 congress ave, austin, tx 78701","country":"US"}`,
			wantCountry: "",
		},
		{
			name:        "invalid country code leaves country empty without failing upsert",
			html:        `<html><body><h1>Acme Plumbing</h1><p>400 Congress Ave, Austin, TX 78701</p></body></html>`,
			reply:       `{"own_site":true,"name":"Acme Plumbing","city":"Austin","address":"400 Congress Ave, Austin, TX 78701","country":"USA"}`,
			wantCountry: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hosts := map[string]http.Handler{
				"studio.example": htmlSite(map[string]string{"/": tc.html}),
			}
			e := newWebEnv(t, hosts, tc.reply)

			if err := e.runRead(0, "http://studio.example/", "site", "design studios"); err != nil {
				t.Fatalf("HandleRead: %v", err)
			}

			stored, err := e.leads.List(t.Context(), leads.Filter{})
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if len(stored) != 1 {
				t.Fatalf("stored leads = %d, want 1", len(stored))
			}
			if stored[0].Country != tc.wantCountry {
				t.Errorf("Country = %q, want %q", stored[0].Country, tc.wantCountry)
			}
		})
	}
}

func TestListingReadQueuesOnlyLinkedOwnSitesAndDropsEmails(t *testing.T) {
	hosts := map[string]http.Handler{
		"assoc.example": htmlSite(map[string]string{
			"/members": `<html><body>
				<h1>Texas Electrical Association</h1>
				<p>Directory contact: dir@assoc.example</p>
				<p>Member contact: owner@acme.example</p>
				<a href="http://acme.example/">Acme Electric</a>
				<a href="http://beta.example/about">Beta Wiring</a>
				<a href="/members">Reload list</a>
			</body></html>`,
		}),
	}
	reply := `{"businesses":[
		{"name":"Acme Electric","website":"http://acme.example/"},
		{"name":"Acme Electric Again","website":"http://acme.example/"},
		{"name":"Beta Wiring","website":"http://beta.example/about"},
		{"name":"Hallucinated Co","website":"http://invented.example/"},
		{"name":"Self Link","website":"http://assoc.example/members"}
	]}`
	e := newWebEnv(t, hosts, reply)

	if err := e.runRead(7, "http://assoc.example/members", "listing", "Texas electricians"); err != nil {
		t.Fatalf("HandleRead: %v", err)
	}

	// Listing-page addresses must be dropped: zero leads created.
	stored, err := e.leads.List(t.Context(), leads.Filter{})
	if err != nil || len(stored) != 0 {
		t.Fatalf("stored leads from listing = %d (err %v), want 0", len(stored), err)
	}

	// Only linked non-blocked sites become source.web.read with as: site.
	got := e.queuedJobs("source.web.read")
	if len(got) != 2 {
		t.Fatalf("queued %d site reads, want 2: %+v", len(got), got)
	}
	var urls []string
	for _, j := range got {
		var p struct {
			CampaignID int64  `json:"campaign_id"`
			URL        string `json:"url"`
			As         string `json:"as"`
			Fit        string `json:"fit"`
		}
		if err := json.Unmarshal([]byte(j.payload), &p); err != nil {
			t.Fatal(err)
		}
		if p.CampaignID != 7 || p.As != "site" || p.Fit != "Texas electricians" {
			t.Errorf("queued payload = %+v, want campaign_id=7 as=site fit=%q", p, "Texas electricians")
		}
		urls = append(urls, p.URL)
	}
	wantURLs := []string{"http://acme.example/", "http://beta.example/about"}
	if !slices.Equal(urls, wantURLs) {
		t.Errorf("queued URLs = %v, want %v", urls, wantURLs)
	}

	// Model call metadata matches architecture-fleet §14.3.
	reqs := e.model.Requests()
	if len(reqs) != 1 || reqs[0].Task != "extract" || reqs[0].PromptID != "source.page" || reqs[0].PromptVersion != 1 || !reqs[0].JSON {
		t.Fatalf("model request = %+v, want extract source.page v1 JSON", reqs)
	}

	// Action log records counts only (never URLs or page text).
	actions := e.pageReadActions()
	if len(actions) != 1 || actions[0].CampaignID != 7 {
		t.Fatalf("source.page_read actions = %+v, want 1 action for campaign 7", actions)
	}
	detail := actions[0].Detail
	if detail["links"] != float64(3) || detail["queued"] != float64(2) || detail["dropped"] != float64(3) {
		t.Errorf("detail = %+v, want links=3 queued=2 dropped=3", detail)
	}
	rawDetail, _ := json.Marshal(detail)
	if strings.Contains(string(rawDetail), "assoc.example") || strings.Contains(string(rawDetail), "acme.example") {
		t.Errorf("action detail leaked a page address: %s", rawDetail)
	}
}

func TestSiteReadUpsertsLeadAndQueuesEvidence(t *testing.T) {
	hosts := map[string]http.Handler{
		"www.acme.example": htmlSite(map[string]string{
			"/about": `<html><body>
				<h1>Acme Design Studio</h1>
				<p>Based at 200 Main St, Austin, TX 78701, USA.</p>
				<a href="mailto:hello@acme.example">Hello</a>
				<p>Or write sales@acme.example</p>
			</body></html>`,
		}),
	}
	reply := `{"own_site":true,"name":"Acme Design Studio","city":"Austin",
		"address":"200 Main St, Austin, TX 78701, USA","country":"US"}`
	e := newWebEnv(t, hosts, reply, reply)

	if err := e.runRead(7, "http://www.acme.example/about", "site", "small design studios"); err != nil {
		t.Fatalf("HandleRead: %v", err)
	}

	stored, err := e.leads.List(t.Context(), leads.Filter{})
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored leads = %d (err %v), want 1", len(stored), err)
	}
	l := stored[0]
	if l.Kind != "business" || l.Segment != "A" || l.Source != "web" ||
		l.SourceRef != "acme.example" || l.Domain != "acme.example" ||
		l.Website != "http://www.acme.example" || l.Name != "Acme Design Studio" ||
		l.City != "Austin" || l.Country != "US" || l.Stage != leads.StageFound {
		t.Fatalf("lead = %+v, want business/A/web/acme.example/http://www.acme.example/Austin/US/found", l)
	}
	wantEmails := []string{"hello@acme.example", "sales@acme.example"}
	if got := e.publishedEmails(l.ID); !slices.Equal(got, wantEmails) {
		t.Errorf("published emails = %v, want %v", got, wantEmails)
	}

	evJobs := e.queuedJobs("lead.evidence")
	if len(evJobs) != 1 {
		t.Fatalf("lead.evidence jobs = %d, want 1", len(evJobs))
	}
	if evJobs[0].dedupeKey.String != "evidence:"+strconv.FormatInt(l.ID, 10) {
		t.Errorf("dedupe key = %q, want evidence:%d", evJobs[0].dedupeKey.String, l.ID)
	}
	var ep struct {
		LeadID int64  `json:"lead_id"`
		Fit    string `json:"fit"`
	}
	if err := json.Unmarshal([]byte(evJobs[0].payload), &ep); err != nil {
		t.Fatal(err)
	}
	if ep.LeadID != l.ID || ep.Fit != "small design studios" {
		t.Errorf("evidence payload = %+v, want lead_id=%d fit=%q", ep, l.ID, "small design studios")
	}
	if got := e.queuedJobs("sitecheck.run"); len(got) != 0 {
		t.Errorf("sitecheck.run jobs = %d, want 0 (web leads always gather quotes)", len(got))
	}
	if got := e.queuedJobs("source.web.read"); len(got) != 0 {
		t.Errorf("source.web.read jobs = %d, want 0 from site read", len(got))
	}

	actions := e.pageReadActions()
	if len(actions) != 1 || actions[0].CampaignID != 7 || actions[0].LeadID != l.ID ||
		actions[0].Detail["leads"] != float64(1) || actions[0].Detail["addresses"] != float64(2) {
		t.Errorf("actions = %+v, want 1 action for campaign 7 lead %d with leads=1 addresses=2", actions, l.ID)
	}

	// Once the lead moves past found, a re-read must not enqueue lead.evidence again.
	if err := e.leads.SetStage(t.Context(), l.ID, leads.StageQualified, "scored"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.ExecContext(t.Context(), `DELETE FROM jobs WHERE kind = 'lead.evidence'`); err != nil {
		t.Fatal(err)
	}
	if err := e.runRead(0, "http://www.acme.example/about", "site", "small design studios"); err != nil {
		t.Fatalf("second HandleRead: %v", err)
	}
	if got := e.queuedJobs("lead.evidence"); len(got) != 0 {
		t.Errorf("lead.evidence queued for qualified lead: %+v", got)
	}
}

func TestSiteReadSkipsNonOwnSiteAndUnreadablePages(t *testing.T) {
	t.Run("not own site", func(t *testing.T) {
		hosts := map[string]http.Handler{
			"blog.example": htmlSite(map[string]string{
				"/top-10": `<html><body><p>Top 10 plumbers in Texas.</p><a href="mailto:ed@blog.example">Editor</a></body></html>`,
			}),
		}
		reply := `{"own_site":false,"name":"","city":"","address":"","country":""}`
		e := newWebEnv(t, hosts, reply)

		if err := e.runRead(0, "http://blog.example/top-10", "site", "plumbers"); err != nil {
			t.Fatalf("HandleRead: %v", err)
		}
		stored, err := e.leads.List(t.Context(), leads.Filter{})
		if err != nil || len(stored) != 0 {
			t.Fatalf("stored leads = %d (err %v), want 0", len(stored), err)
		}
		if got := e.queuedJobs("lead.evidence"); len(got) != 0 {
			t.Fatalf("queued %d evidence jobs, want 0", len(got))
		}
		actions := e.pageReadActions()
		if len(actions) != 1 || actions[0].Reason != "not_own_site" {
			t.Fatalf("actions = %+v, want not_own_site", actions)
		}
	})

	t.Run("robots.txt disallowed", func(t *testing.T) {
		hosts := map[string]http.Handler{
			"closed.example": htmlSite(map[string]string{
				"/robots.txt": "User-agent: *\nDisallow: /\n",
				"/":           `<html><body><p>Private page</p></body></html>`,
			}),
		}
		e := newWebEnv(t, hosts)

		if err := e.runRead(0, "http://closed.example/", "site", "plumbers"); err != nil {
			t.Fatalf("HandleRead: %v", err)
		}
		if slices.Contains(e.sites.requestedPaths(), "closed.example/") {
			t.Errorf("fetched page despite robots.txt disallow: %v", e.sites.requestedPaths())
		}
		if len(e.model.Requests()) != 0 {
			t.Errorf("model called on robots-disallowed page")
		}
		actions := e.pageReadActions()
		if len(actions) != 1 || actions[0].Result != actionlog.ResultSkipped || actions[0].Reason != "unreadable" {
			t.Fatalf("actions = %+v, want skipped/unreadable", actions)
		}
	})
}

func TestModelFailureStoresNothingAndRetriesWithoutLeakingPageText(t *testing.T) {
	const secretText = "PRIVATE_PAGE_MARKER_NEVER_LOG"
	hosts := map[string]http.Handler{
		"assoc.example": htmlSite(map[string]string{
			"/members": `<html><body><p>` + secretText + `</p><a href="http://acme.example/">Acme</a></body></html>`,
		}),
		"acme.example": htmlSite(map[string]string{
			"/": `<html><body><p>` + secretText + `</p><a href="mailto:hi@acme.example">Hi</a></body></html>`,
		}),
	}
	cases := []struct {
		name    string
		url     string
		as      string
		failErr error
		reply   string
	}{
		{name: "listing model error", url: "http://assoc.example/members", as: "listing", failErr: llm.ErrBudgetExceeded},
		{name: "listing empty reply", url: "http://assoc.example/members", as: "listing", reply: ""},
		{name: "listing missing businesses", url: "http://assoc.example/members", as: "listing", reply: `{}`},
		{name: "site model error", url: "http://acme.example/", as: "site", failErr: llm.ErrBudgetExceeded},
		{name: "site invalid json", url: "http://acme.example/", as: "site", reply: "not json"},
		{name: "site missing own_site", url: "http://acme.example/", as: "site", reply: `{"name":"Acme"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e webEnv
			if tc.failErr != nil {
				e = newWebEnv(t, hosts)
				e.model.FailNext(tc.failErr)
			} else {
				e = newWebEnv(t, hosts, tc.reply)
			}

			jobID, err := e.queue.Enqueue(t.Context(), "source.web.read", map[string]any{
				"campaign_id": 0, "url": tc.url, "as": tc.as, "fit": "plumbers",
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.queue.RunOnce(t.Context()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}

			var status, lastErr string
			if err := e.db.QueryRowContext(t.Context(), `SELECT status, last_error FROM jobs WHERE id = ?`, jobID).
				Scan(&status, &lastErr); err != nil {
				t.Fatal(err)
			}
			if status != "queued" {
				t.Errorf("job status = %q, want queued for retry", status)
			}
			if strings.Contains(lastErr, secretText) {
				t.Errorf("job last_error leaked page text: %q", lastErr)
			}
			stored, err := e.leads.List(t.Context(), leads.Filter{})
			if err != nil || len(stored) != 0 {
				t.Errorf("stored leads = %d (err %v), want 0", len(stored), err)
			}
			if got := e.queuedJobs("lead.evidence"); len(got) != 0 {
				t.Errorf("queued %d evidence jobs on failure, want 0", len(got))
			}
			if actions := e.pageReadActions(); len(actions) != 0 {
				t.Errorf("recorded %d source.page_read actions on failure, want 0", len(actions))
			}
		})
	}
}

func TestInvalidPayloadIsPermanent(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{name: "unknown mode", payload: `{"campaign_id":1,"url":"http://acme.example/","as":"search"}`},
		{name: "invalid scheme", payload: `{"campaign_id":1,"url":"ftp://acme.example/","as":"site"}`},
		{name: "empty url", payload: `{"campaign_id":1,"url":"","as":"site"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newWebEnv(t, nil)
			jobID, err := e.queue.Enqueue(t.Context(), "source.web.read", json.RawMessage(tc.payload))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.queue.RunOnce(t.Context()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			var status string
			if err := e.db.QueryRowContext(t.Context(), `SELECT status FROM jobs WHERE id = ?`, jobID).Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status != "dead" {
				t.Errorf("job status = %q, want dead for permanent payload error", status)
			}
		})
	}
}
