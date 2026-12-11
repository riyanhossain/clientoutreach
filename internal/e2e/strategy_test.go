package e2e

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

func TestNonWebsiteBriefToApprovedStrategy(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, espressoProfile)
	h.saveBrief(espressoBrief)

	gotBrief, err := h.settings().BotBrief(h.ctx)
	h.check(err, "reading saved brief")
	if gotBrief != espressoBrief {
		t.Fatalf("saved brief = %q, want %q", gotBrief, espressoBrief)
	}

	proposed := h.propose()
	if proposed.Status != "proposed" || proposed.Origin != "bot" {
		t.Fatalf("proposed version = %+v, want status proposed, origin bot", proposed)
	}
	if len(proposed.Missing) == 0 {
		t.Fatalf("proposed version Missing is empty, want listed gaps from the brief")
	}
	if len(proposed.Sections) != 1 || proposed.Sections[0].Evidence != campaign.EvidenceQuotes {
		t.Fatalf("proposed sections = %+v, want one quotes section", proposed.Sections)
	}
	proposeReqs := h.model.called("strategy.propose")
	if len(proposeReqs) != 1 || !strings.Contains(proposeReqs[0].User, espressoBrief) {
		t.Fatalf("strategy.propose requests = %+v, want one carrying the brief", proposeReqs)
	}
	if cs := h.listCampaigns(); len(cs) != 0 {
		t.Fatalf("campaigns before approval = %+v, want none", cs)
	}

	h.approve(proposed.ID)
	approved, ok, err := h.strategies.Approved(h.ctx)
	h.check(err, "reading approved strategy")
	if !ok || approved.ID != proposed.ID || approved.DecidedAt.IsZero() {
		t.Fatalf("approved strategy = %+v (ok=%v), want id %d with decided_at", approved, ok, proposed.ID)
	}

	h.runOnce()
	cs := h.listCampaigns()
	if len(cs) != 1 {
		t.Fatalf("campaigns after approval = %d, want 1", len(cs))
	}
	if cs[0].Channel != "email" || cs[0].Status != "active" || cs[0].StrategyID != approved.ID {
		t.Fatalf("campaign = %+v, want active email campaign with StrategyID %d", cs[0], approved.ID)
	}
}

func TestApprovedStrategyFindsQualifiedLeadsWithEvidence(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, espressoProfile)
	h.saveBrief(espressoBrief)
	proposed := h.propose()
	h.approve(proposed.ID)
	h.runOnce()

	wantLeads := []struct{ host, source, quote string }{
		{copperKettleHost, "overture", copperKettleQuote},
		{pinecrestCoffeeHost, "web", pinecrestCoffeeQuote},
		{sunriseCafeHost, "osm", sunriseCafeQuote},
	}
	for _, want := range wantLeads {
		requireQualifiedWithQuote(t, h, want.host, want.source, want.quote)
	}

	scoreReqs := h.model.called("score.fit")
	if len(scoreReqs) != len(wantLeads) {
		t.Fatalf("score.fit calls = %d, want %d", len(scoreReqs), len(wantLeads))
	}
	for _, req := range scoreReqs {
		if req.PromptVersion != 2 || !strings.Contains(req.User, espressoBrief) {
			t.Errorf("score.fit request version=%d missing brief in %s", req.PromptVersion, req.User)
		}
	}

	// Hourly enrolment drafts each qualified lead's sequence using one stored quote.
	h.advance(time.Hour)
	pending, err := h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	if len(pending) != len(wantLeads) {
		t.Fatalf("pending approvals = %d, want %d", len(pending), len(wantLeads))
	}
	for _, want := range wantLeads {
		requireDraftBuiltOnQuote(t, h, want.host, want.quote)
	}
}

func requireQualifiedWithQuote(t *testing.T, h *strategyHarness, host, source, quote string) {
	t.Helper()
	lead := h.leadAt(host)
	if lead.Source != source || lead.Stage != leads.StageQualified || lead.Country != "US" {
		t.Errorf("%s lead = {source:%q stage:%s country:%q}, want {%q qualified US}",
			host, lead.Source, lead.Stage, lead.Country, source)
	}
	qs := h.quotesFor(lead.ID)
	if len(qs) != 1 || qs[0].Quote != quote || leads.NormalizeDomain(qs[0].PageURL) != host {
		t.Errorf("%s quotes = %+v, want %q from %s", host, qs, quote, host)
	}
	ids := h.identitiesFor(lead.ID)
	wantEmail := "hello@" + host
	if !slices.ContainsFunc(ids, func(id leads.Identity) bool {
		return id.Kind == "email" && id.Value == wantEmail && id.Published
	}) {
		t.Errorf("%s identities = %+v, want published %s", host, ids, wantEmail)
	}
	if slices.ContainsFunc(ids, func(id leads.Identity) bool {
		return strings.Contains(id.Value, "roasters-guild.example")
	}) {
		t.Errorf("%s identities = %+v, listing-page address must not be stored", host, ids)
	}
	if _, checked, err := sitecheck.Latest(h.ctx, h.db(), lead.ID); err != nil || checked {
		t.Errorf("%s sitecheck = checked:%v err:%v, want no site check for quotes strategy", host, checked, err)
	}
}

func requireDraftBuiltOnQuote(t *testing.T, h *strategyHarness, host, quote string) {
	t.Helper()
	lead := h.leadAt(host)
	qs := h.quotesFor(lead.ID)
	if got := h.model.draftBuiltOn(lead.ID); got != strconv.FormatInt(qs[0].ID, 10) {
		t.Errorf("%s draft built_on = %q, want quote id %d", host, got, qs[0].ID)
	}
	msgs, err := h.messages().ListByLead(h.ctx, lead.ID)
	h.check(err, "listing lead messages")
	if len(msgs) == 0 || msgs[0].StepNo != 1 || msgs[0].Status != message.StatusDraft || msgs[0].PromptVersion != 2 {
		t.Fatalf("%s drafts = %+v, want step 1 draft from prompt version 2", host, msgs)
	}
	if !strings.Contains(msgs[0].Body, quote) {
		t.Errorf("%s step 1 draft does not build on quote %q:\n%s", host, quote, msgs[0].Body)
	}
}

func TestUnapprovedStrategyRunsNothing(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, espressoProfile)
	h.saveBrief(espressoBrief)

	proposed := h.propose()
	if proposed.Status != "proposed" {
		t.Fatalf("proposed status = %q, want proposed", proposed.Status)
	}

	h.advance(time.Hour)
	h.advance(24 * time.Hour)

	if cs := h.listCampaigns(); len(cs) != 0 {
		t.Errorf("campaigns = %+v, want none while strategy is unapproved", cs)
	}
	if n := h.mapData.nominatimHits.Load(); n != 0 {
		t.Errorf("Nominatim requests = %d, want 0", n)
	}
	if n := h.mapData.overpassHits.Load(); n != 0 {
		t.Errorf("Overpass requests = %d, want 0", n)
	}
	if n := h.overture.hits(); n != 0 {
		t.Errorf("Overture requests = %d, want 0", n)
	}
	if n := h.sites.hits(); n != 0 {
		t.Errorf("site reads = %d, want 0", n)
	}
	if ls := h.listLeads(); len(ls) != 0 {
		t.Errorf("leads = %+v, want none", ls)
	}
	for _, promptID := range []string{"source.page", "evidence.quotes", "score.fit", "draft.sequence"} {
		if reqs := h.model.called(promptID); len(reqs) != 0 {
			t.Errorf("%s calls = %d, want 0", promptID, len(reqs))
		}
	}
}

func TestInventedQuoteIsDropped(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, espressoProfile)
	h.model.quotes[copperKettleHost] = []fakeQuoteSpec{
		{Quote: inventedQuote, BearsOn: "need"},
		{Quote: copperKettleQuote, BearsOn: "what"},
	}

	h.saveBrief(espressoBrief)
	proposed := h.propose()
	h.approve(proposed.ID)
	h.runOnce()

	lead := h.leadAt(copperKettleHost)
	qs := h.quotesFor(lead.ID)
	if len(qs) != 1 || qs[0].Quote != copperKettleQuote {
		t.Fatalf("stored quotes = %+v, want only %q", qs, copperKettleQuote)
	}

	entries, err := h.actions().List(h.ctx, actionlog.Filter{
		LeadID: lead.ID, Types: []string{actionlog.EvidenceGathered}, Limit: 10,
	})
	h.check(err, "listing evidence.gathered actions")
	if len(entries) != 1 {
		t.Fatalf("evidence.gathered actions = %d, want 1", len(entries))
	}
	if kept, _ := entries[0].Detail["quotes_kept"].(float64); kept != 1 {
		t.Errorf("quotes_kept = %v, want 1", entries[0].Detail["quotes_kept"])
	}
	if dropped, _ := entries[0].Detail["quotes_dropped"].(float64); dropped != 1 {
		t.Errorf("quotes_dropped = %v, want 1", entries[0].Detail["quotes_dropped"])
	}
	for _, req := range h.model.called("score.fit") {
		if req.LeadID == lead.ID && strings.Contains(req.User, inventedQuote) {
			t.Errorf("invented quote leaked into score.fit prompt: %s", req.User)
		}
	}
}

func TestWebsiteBriefStillUsesSiteCheck(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, profile)
	h.model.fakes["strategy.propose"] = llmtest.NewFake(websiteSiteCheckProposal())

	h.saveBrief(websiteBrief)
	proposed := h.propose()
	if len(proposed.Sections) != 1 || proposed.Sections[0].Evidence != campaign.EvidenceSiteCheck {
		t.Fatalf("proposed sections = %+v, want one site_check section", proposed.Sections)
	}

	h.approve(proposed.ID)
	h.runOnce()

	lead := h.leadAt(brightSmileHost)
	if lead.Stage != leads.StageQualified {
		t.Fatalf("lead stage = %s, want qualified", lead.Stage)
	}
	check, ok, err := sitecheck.Latest(h.ctx, h.db(), lead.ID)
	h.check(err, "reading site check")
	if !ok || !slices.ContainsFunc(check.Findings, func(f sitecheck.Finding) bool { return f.Code == sitecheck.NotMobile }) {
		t.Fatalf("site check = %+v (ok=%v), want not_mobile finding", check, ok)
	}
	if qs := h.quotesFor(lead.ID); len(qs) != 0 {
		t.Errorf("evidence quotes = %+v, want none for site_check campaign", qs)
	}
	if reqs := h.model.called("evidence.quotes"); len(reqs) != 0 {
		t.Errorf("evidence.quotes calls = %d, want 0", len(reqs))
	}

	scoreReqs := h.model.called("score.fit")
	if len(scoreReqs) != 1 || scoreReqs[0].PromptVersion != 2 {
		t.Fatalf("score.fit calls = %+v, want 1 call at version 2", scoreReqs)
	}
	var scored struct {
		Brief    string              `json:"brief"`
		Findings []sitecheck.Finding `json:"findings"`
	}
	h.check(json.Unmarshal([]byte(scoreReqs[0].User), &scored), "decoding score.fit user message")
	if scored.Brief != websiteBrief {
		t.Errorf("score.fit brief = %q, want %q", scored.Brief, websiteBrief)
	}
	if !slices.ContainsFunc(scored.Findings, func(f sitecheck.Finding) bool { return f.Code == sitecheck.NotMobile }) {
		t.Errorf("score.fit findings = %+v, want not_mobile", scored.Findings)
	}
}

func TestDictatedStrategyNeedsApproval(t *testing.T) {
	t.Parallel()
	h := newStrategyHarness(t, espressoProfile)
	h.saveBrief(espressoBrief)

	filed := h.dictate(dictatedStrategyText)
	if filed.Status != "proposed" || filed.Origin != "dictated" || filed.DictatedText != dictatedStrategyText {
		t.Fatalf("dictated strategy = %+v, want proposed dictated strategy", filed)
	}
	if len(filed.Sections) != 1 || filed.Sections[0].Channel != "email" {
		t.Fatalf("filed sections = %+v, want one email section", filed.Sections)
	}
	fileReqs := h.model.called("strategy.file")
	if len(fileReqs) != 1 || !strings.Contains(fileReqs[0].User, dictatedStrategyText) {
		t.Fatalf("strategy.file calls = %+v, want one carrying the dictated text", fileReqs)
	}

	// Nothing runs across scheduled ticks while the dictated strategy waits.
	h.advance(time.Hour)
	h.advance(24 * time.Hour)
	if cs := h.listCampaigns(); len(cs) != 0 {
		t.Fatalf("campaigns before approval = %+v, want none", cs)
	}
	if h.overture.hits() != 0 || h.mapData.nominatimHits.Load() != 0 || h.mapData.overpassHits.Load() != 0 || h.sites.hits() != 0 {
		t.Fatalf("fakes were called before approval: overture=%d nominatim=%d overpass=%d sites=%d",
			h.overture.hits(), h.mapData.nominatimHits.Load(), h.mapData.overpassHits.Load(), h.sites.hits())
	}
	if ls := h.listLeads(); len(ls) != 0 {
		t.Fatalf("leads before approval = %+v, want none", ls)
	}

	h.approve(filed.ID)
	h.runOnce()
	cs := h.listCampaigns()
	if len(cs) != 1 || cs[0].StrategyID != filed.ID {
		t.Fatalf("campaigns after approval = %+v, want one with StrategyID %d", cs, filed.ID)
	}
	for _, host := range []string{copperKettleHost, pinecrestCoffeeHost} {
		if lead := h.leadAt(host); lead.Stage != leads.StageQualified {
			t.Errorf("%s stage after approval = %s, want qualified", host, lead.Stage)
		}
	}
}
