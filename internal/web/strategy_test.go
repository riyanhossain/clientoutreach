package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestStrategyShowsProposedBesideApproved(t *testing.T) {
	approvedSec := sampleSection()
	approvedSec.Who = "Independent Austin veterinary clinics"
	approvedSec.Evidence = campaign.EvidenceSiteCheck
	approvedSec.Where.Pages = nil
	approvedSec.DailyVolume = 15

	proposedSec := sampleSection("book an appointment dentist austin tx")
	proposedSec.Who = "Owner-run dental and optometry clinics in Austin"
	proposedSec.DailyVolume = 25

	f := newStrategyFixture(t, true, "",
		strategyReplyJSON(t, approvedSec),
		strategyReplyJSON(t, approvedSec),
		strategyReplyJSON(t, proposedSec, "Whether Canadian clinics should be included now."),
	)
	if err := f.settings.SetBotBrief(t.Context(), "Rebuild online booking flows for independent clinics."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}

	// Version 1: proposed then superseded by version 2.
	v1ID, err := f.strategy.Propose(t.Context())
	if err != nil {
		t.Fatalf("Propose v1: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce v1: %v", err)
	}
	if err := f.strategy.Approve(t.Context(), v1ID); err != nil {
		t.Fatalf("Approve v1: %v", err)
	}

	// Version 2: dictated and approved (superseding version 1).
	f.clk.Advance(time.Hour)
	v2ID, err := f.strategy.Dictate(t.Context(), "Reach independent Austin veterinary clinics, up to 15 a day.")
	if err != nil {
		t.Fatalf("Dictate v2: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce v2: %v", err)
	}
	if err := f.strategy.Approve(t.Context(), v2ID); err != nil {
		t.Fatalf("Approve v2: %v", err)
	}

	// Version 3: edited by owner and discarded.
	f.clk.Advance(time.Hour)
	v3ID, err := f.strategy.Edit(t.Context(), v2ID, []strategy.Section{approvedSec})
	if err != nil {
		t.Fatalf("Edit v3: %v", err)
	}
	if err := f.strategy.Discard(t.Context(), v3ID); err != nil {
		t.Fatalf("Discard v3: %v", err)
	}

	// Version 4: proposed by the bot with a missing fact.
	f.clk.Advance(time.Hour)
	v4ID, err := f.strategy.Propose(t.Context())
	if err != nil {
		t.Fatalf("Propose v4: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce v4: %v", err)
	}

	raw := f.get(t, "/strategy")
	page := text(raw)

	for _, want := range []string{
		"Version 4", "Proposed",
		"Version 2", "Approved",
		"Owner-run dental and optometry clinics in Austin",
		"Independent Austin veterinary clinics",
		"Whether Canadian clinics should be included now.",
		"book an appointment dentist austin tx",
		"Propose a strategy",
		"Write or paste a strategy in plain words",
		"Version 3", "Discarded",
		"Version 1", "Superseded",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("GET /strategy lacks %q:\n%s", want, page)
		}
	}
	for _, snippet := range []string{
		fmt.Sprintf(`action="/strategy/%d/approve"`, v4ID),
		fmt.Sprintf(`action="/strategy/%d/discard"`, v4ID),
		fmt.Sprintf(`href="/strategy/%d?edit=1"`, v4ID),
	} {
		if !strings.Contains(raw, snippet) {
			t.Errorf("GET /strategy lacks control %s", snippet)
		}
	}
}

func TestApproveNeedsOwnerPost(t *testing.T) {
	const key = "owner-secret-key-for-test"
	f := newStrategyFixture(t, false, key, strategyReplyJSON(t, sampleSection()))
	if err := f.settings.SetBotBrief(t.Context(), "Bookkeeping for Austin dentists."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	id, err := f.strategy.Propose(t.Context())
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	approvePath := fmt.Sprintf("/strategy/%d/approve", id)

	// 1. GET must never approve, even with the owner cookie.
	getReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL+approvePath, nil)
	if err != nil {
		t.Fatalf("building GET: %v", err)
	}
	getReq.AddCookie(&http.Cookie{Name: "outreach_owner", Value: key})
	getResp, err := f.srv.Client().Do(getReq)
	if err != nil {
		t.Fatalf("GET %s: %v", approvePath, err)
	}
	getResp.Body.Close()
	if getResp.StatusCode == http.StatusOK || getResp.StatusCode == http.StatusSeeOther {
		t.Errorf("GET %s returned %d, must be refused", approvePath, getResp.StatusCode)
	}

	// 2. Cross-origin POST must be refused by web.Gate.
	crossReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+approvePath, nil)
	if err != nil {
		t.Fatalf("building cross-origin POST: %v", err)
	}
	crossReq.Header.Set("Origin", "http://evil.example")
	crossReq.AddCookie(&http.Cookie{Name: "outreach_owner", Value: key})
	crossResp, err := f.srv.Client().Do(crossReq)
	if err != nil {
		t.Fatalf("cross-origin POST: %v", err)
	}
	crossResp.Body.Close()
	if crossResp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin POST = %d, want 403", crossResp.StatusCode)
	}

	// 3. Same-origin POST without owner cookie must be refused by web.Gate.
	noKeyResp := f.post(t, approvePath, f.sameOrigin("/strategy"), "")
	if noKeyResp.StatusCode != http.StatusForbidden {
		t.Errorf("POST without owner key = %d, want 403", noKeyResp.StatusCode)
	}

	if _, ok, err := f.strategy.Approved(t.Context()); err != nil || ok {
		t.Fatalf("Approved after refused attempts = %v, %v; want false", ok, err)
	}

	// 4. Same-origin owner POST approves and redirects 303 to /strategy.
	okResp := f.postFrom(t, approvePath, "/strategy", nil)
	if where := redirectTo(t, okResp); where != "/strategy" {
		t.Errorf("redirected to %q, want /strategy", where)
	}
	approved, ok, err := f.strategy.Approved(t.Context())
	if err != nil || !ok || approved.ID != id {
		t.Fatalf("Approved = %+v, %v, %v; want version %d approved", approved, ok, err, id)
	}
}

func TestDictateQueuesFiling(t *testing.T) {
	sec := sampleSection()
	f := newStrategyFixture(t, false, "", strategyReplyJSON(t, sec))
	if err := f.settings.SetBotBrief(t.Context(), "Bookkeeping for Austin dentists."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}

	dictated := "Contact Austin dental practices with 3 steps over 10 days, up to 20 a day."
	resp := f.postFrom(t, "/strategy/dictate", "/strategy", url.Values{"text": {dictated}})
	if where := redirectTo(t, resp); where != "/strategy" {
		t.Fatalf("POST /strategy/dictate redirected to %q, want /strategy", where)
	}

	latest, ok, err := f.strategy.Latest(t.Context())
	if err != nil || !ok {
		t.Fatalf("Latest = %v, %v; want writing version", ok, err)
	}
	if latest.Status != "writing" || latest.Origin != "dictated" || latest.DictatedText != dictated {
		t.Errorf("latest version = %+v, want writing dictated version", latest)
	}
	if page := text(f.get(t, "/strategy")); !strings.Contains(page, "Being written") {
		t.Errorf("GET /strategy while writing lacks Being written:\n%s", page)
	}

	// Running the queued strategy.write job files the dictated text into a proposed version.
	ran, err := f.jobs.RunOnce(t.Context())
	if err != nil || ran != 1 {
		t.Fatalf("RunOnce = %d, %v; want 1 job run", ran, err)
	}
	filed, err := f.strategy.Get(t.Context(), latest.ID)
	if err != nil || filed.Status != "proposed" {
		t.Fatalf("after filing = %+v, %v; want proposed", filed, err)
	}
	if _, ok, _ := f.strategy.Approved(t.Context()); ok {
		t.Fatal("dictated strategy must wait for approval")
	}

	// Discard via POST /strategy/{id}/discard redirects 303 to /strategy.
	discardResp := f.postFrom(t, fmt.Sprintf("/strategy/%d/discard", filed.ID), "/strategy", nil)
	if where := redirectTo(t, discardResp); where != "/strategy" {
		t.Errorf("POST discard redirected to %q, want /strategy", where)
	}
	if got, _ := f.strategy.Get(t.Context(), filed.ID); got.Status != "discarded" {
		t.Errorf("status after discard = %q, want discarded", got.Status)
	}
}

func TestStrategyWithoutBriefAndWithoutWebSearch(t *testing.T) {
	f := newStrategyFixture(t, false, "", strategyReplyJSON(t, sampleSection()))

	// Without a brief, GET /strategy sends the owner to /brief first, and POST /strategy/propose redirects to /brief.
	noBriefPage := f.get(t, "/strategy")
	if !strings.Contains(text(noBriefPage), "No brief yet") || !strings.Contains(noBriefPage, `href="/brief"`) {
		t.Errorf("GET /strategy without brief lacks No brief yet prompt:\n%s", noBriefPage)
	}
	if where := redirectTo(t, f.postFrom(t, "/strategy/propose", "/strategy", nil)); where != "/brief" {
		t.Errorf("POST /strategy/propose without brief redirected to %q, want /brief", where)
	}

	// Once a brief is set on a bot without web search, /strategy says web search isn't set up and edit offers no phrases.
	if err := f.settings.SetBotBrief(t.Context(), "Bookkeeping for Austin dentists."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	where := redirectTo(t, f.postFrom(t, "/strategy/propose", "/strategy", nil))
	if where != "/strategy" {
		t.Fatalf("POST /strategy/propose redirected to %q, want /strategy", where)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	v, _, _ := f.strategy.Latest(t.Context())

	stratPage := text(f.get(t, "/strategy"))
	if !strings.Contains(stratPage, "Web search is not set up on this bot.") {
		t.Errorf("GET /strategy without web search lacks notice:\n%s", stratPage)
	}
	editRaw := f.get(t, fmt.Sprintf("/strategy/%d?edit=1", v.ID))
	if strings.Contains(editRaw, `name="phrases"`) {
		t.Errorf("edit form offered search phrases on a bot without web search:\n%s", editRaw)
	}
}

func TestStrategyVersionAndEditFormValidation(t *testing.T) {
	f := newStrategyFixture(t, true, "")
	if err := f.settings.SetBotBrief(t.Context(), "Bookkeeping for Austin dentists."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	baseID, err := f.strategy.Edit(t.Context(), 0, []strategy.Section{sampleSection("dentist austin")})
	if err != nil {
		t.Fatalf("seed Edit: %v", err)
	}

	// GET /strategy/{id} shows the version's sections.
	viewPage := text(f.get(t, fmt.Sprintf("/strategy/%d", baseID)))
	if !strings.Contains(viewPage, "Owner-run dental and physiotherapy practices in Austin") {
		t.Errorf("GET /strategy/%d lacks section Who:\n%s", baseID, viewPage)
	}

	// Invalid edit re-renders with each problem beside its field and creates no new version.
	bad := url.Values{
		"who":          {"Austin and London clinics"},
		"places":       {"Austin, Texas, US\nLondon, United Kingdom"},
		"categories":   {"healthcare=dentist\ndentists"},
		"phrases":      {"dentist austin"},
		"pages":        {"austinclinics.example/directory"},
		"evidence":     {campaign.EvidenceQuotes},
		"fit":          {"Mentions manual booking."},
		"angle_1":      {"Open with booking friction."},
		"step_1_day":   {"0"},
		"step_1_brief": {"First email."},
		"daily_volume": {"75"},
		"stop_when":    {"Any reply"},
		"success":      {"Positive replies per 100"},
	}
	badPage := okBody(t, f.postFrom(t, fmt.Sprintf("/strategy/%d/edit", baseID), fmt.Sprintf("/strategy/%d?edit=1", baseID), bad))
	for field, want := range map[string]string{
		`name="places"`:       "cold email is off in United Kingdom",
		`name="categories"`:   "key=value",
		`name="pages"`:        "http:// or https://",
		`name="daily_volume"`: "1 to 50",
	} {
		if div := element(t, badPage, "div", field); !strings.Contains(div, want) {
			t.Errorf("field %s = %q, lacks problem %q", field, div, want)
		}
	}
	if versions, _ := f.strategy.List(t.Context()); len(versions) != 1 {
		t.Fatalf("versions after invalid edit = %d, want 1", len(versions))
	}

	// Valid edit saves as a new proposed version based on baseID and redirects 303 to /strategy.
	good := url.Values{
		"who":          {"Austin chiropractic clinics"},
		"places":       {"Austin, Texas, US"},
		"categories":   {"healthcare=chiropractor"},
		"phrases":      {"chiropractor austin tx"},
		"pages":        {"https://austinchiro.example/list"},
		"evidence":     {campaign.EvidenceQuotes},
		"fit":          {"Mentions phone booking."},
		"angle_1":      {"Open with their booking hours."},
		"angle_2":      {"Open with our clinic case study."},
		"step_1_day":   {"0"},
		"step_1_brief": {"First email under 90 words."},
		"step_2_day":   {"5"},
		"step_2_brief": {"Follow-up email."},
		"daily_volume": {"25"},
		"stop_when":    {"Any reply or bounce"},
		"success":      {"Booked calls per 100"},
	}
	where := redirectTo(t, f.postFrom(t, fmt.Sprintf("/strategy/%d/edit", baseID), fmt.Sprintf("/strategy/%d?edit=1", baseID), good))
	if where != "/strategy" {
		t.Fatalf("valid edit redirected to %q, want /strategy", where)
	}
	latest, ok, err := f.strategy.Latest(t.Context())
	if err != nil || !ok || latest.Version != 2 || latest.Origin != "owner" || latest.BasedOn != baseID {
		t.Fatalf("latest after valid edit = %+v, %v, %v; want version 2 based on %d", latest, ok, err, baseID)
	}
	if got := latest.Sections[0]; got.Who != "Austin chiropractic clinics" || got.DailyVolume != 25 ||
		len(got.Angles) != 2 || got.Where.Places[0] != (osm.Area{Name: "Austin, Texas", Country: "US"}) {
		t.Errorf("saved section = %+v", got)
	}
}

func TestStrategyTextIsEscaped(t *testing.T) {
	const evil = `<script>alert(1)</script>`
	sec := sampleSection(evil)
	sec.Who = evil
	sec.Fit = evil
	sec.Angles = []string{evil}
	sec.Steps[0].Brief = evil
	sec.StopWhen = evil
	sec.Success = evil

	f := newStrategyFixture(t, true, "", strategyReplyJSON(t, sec, evil))
	if err := f.settings.SetBotBrief(t.Context(), "Brief"); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	id, err := f.strategy.Dictate(t.Context(), evil)
	if err != nil {
		t.Fatalf("Dictate: %v", err)
	}
	if _, err := f.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	for _, path := range []string{"/strategy", fmt.Sprintf("/strategy/%d", id), fmt.Sprintf("/strategy/%d?edit=1", id)} {
		if body := f.get(t, path); strings.Contains(body, evil) {
			t.Errorf("GET %s contains unescaped %s", path, evil)
		}
	}
}
