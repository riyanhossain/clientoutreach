package e2e

import (
	"encoding/json"
	"html"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestOwnerAppliesASuggestionFromEvidence(t *testing.T) {
	h := newImproveHarness(t, "")
	exp := h.startExperiment()
	if !slices.Equal(exp.VariantIDs, sortedIDs(h.betterID, h.worseID)) {
		t.Fatalf("running experiment variants = %v, want [%d %d]", exp.VariantIDs, h.betterID, h.worseID)
	}
	h.seedClearExperiment()
	h.check(h.app.Approvals().SetTrust(h.ctx, h.campaignID, "trusted", "streak"), "setting campaign trusted")

	// Contacts from day 1 are not settled after 7 days; week 2 settles them.
	h.advance(7 * 24 * time.Hour)
	if open := h.openSuggestions(); len(open) != 0 {
		t.Fatalf("open suggestions before settle = %+v, want none", open)
	}
	h.advance(7 * 24 * time.Hour)

	rev, ok, err := h.improve.FindLatestReview(h.ctx)
	h.check(err, "reading latest review")
	if !ok || rev.CreatedAt.IsZero() || len(rev.Campaigns) != 1 || rev.Campaigns[0].Experiment == nil {
		t.Fatalf("latest review = %+v (ok=%v), want review with running experiment outcome", rev, ok)
	}
	sg := requireSingleOpen(t, h, improve.KindRetireVariant)
	if sg.VariantID != h.worseID {
		t.Fatalf("retire_variant target = %d, want worse angle %d", sg.VariantID, h.worseID)
	}
	requireRetireEvidence(t, sg, h.betterID, h.worseID)
	requireContainsAll(t, "GET /suggestions", h.getOK("/suggestions"),
		angleDowntime, angleWater, "100 counted", "/suggestions/"+strconv.FormatInt(sg.ID, 10)+"/apply")

	_, inflightEnID := h.seedApprovedSequence("inflight-cafe", h.worseID)
	h.runUntilSent(1)

	v1 := h.approvedStrategy()
	loc := h.postRedirect("/suggestions/"+strconv.FormatInt(sg.ID, 10)+"/apply", nil)
	if !strings.Contains(loc, "notice=applied") || !strings.Contains(h.getOK(loc), "back to review all") {
		t.Fatalf("Apply redirect = %q, want applied notice confirming review all", loc)
	}
	dupLoc := h.postRedirect("/suggestions/"+strconv.FormatInt(sg.ID, 10)+"/apply", nil)
	if !strings.Contains(dupLoc, "notice=decided") || !strings.Contains(h.getOK(dupLoc), "Already decided") {
		t.Fatalf("second Apply redirect = %q, want already decided notice", dupLoc)
	}

	requireAppliedThroughStrategy(t, h, v1, sg.ID)
	h.runOnce()
	requireCampaignAfterRetire(t, h, inflightEnID)
}

func requireCampaignAfterRetire(t *testing.T, h *improveHarness, inflightEnID int64) {
	t.Helper()
	camp, _, variants := h.campaignState()
	v2 := h.approvedStrategy()
	if camp.StrategyID != v2.ID || !slices.Equal(activeVariantNames(variants), []string{angleDowntime}) {
		t.Fatalf("campaign = strategy %d active %v, want %d [%q]",
			camp.StrategyID, activeVariantNames(variants), v2.ID, angleDowntime)
	}
	if level, streak, err := h.app.Approvals().Trust(h.ctx, h.campaignID); err != nil || level != "review_all" || streak != 0 {
		t.Fatalf("trust after apply = (%s, %d, %v), want (review_all, 0)", level, streak, err)
	}

	h.advance(time.Hour)
	if _, running, err := h.experiments.FindRunning(h.ctx, h.campaignID); err != nil || running {
		t.Fatalf("running experiment after retirement = %v, %v; want none", running, err)
	}
	exps, err := h.experiments.List(h.ctx)
	h.check(err, "listing experiments")
	if len(exps) != 1 || exps[0].EndReason != "angles_changed" {
		t.Fatalf("experiments = %+v, want one ended with angles_changed", exps)
	}

	var newLeadIDs []int64
	for i := range 5 {
		newLeadIDs = append(newLeadIDs, h.seedQualifiedLead("fresh-cafe-"+strconv.Itoa(i+1)).ID)
	}
	h.advance(time.Hour)
	for _, lid := range newLeadIDs {
		var vid int64
		h.check(h.db().QueryRowContext(h.ctx, `SELECT variant_id FROM enrollments WHERE lead_id = ?`, lid).Scan(&vid),
			"reading new lead variant")
		if vid != h.betterID {
			t.Errorf("new lead %d got variant %d, want better angle %d", lid, vid, h.betterID)
		}
	}
	pending, err := h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	if len(pending) != len(newLeadIDs) {
		t.Fatalf("pending approvals = %d, want %d while back to review_all", len(pending), len(newLeadIDs))
	}

	h.advance(3 * 24 * time.Hour)
	sent := h.runUntilSent(2)
	if len(sent) != 2 || !slices.Contains(sent[1].To, "hello@inflight-cafe.example") {
		t.Fatalf("sent messages = %+v, want step 2 delivered to inflight-cafe", sent)
	}
	en, err := h.campaigns.Enrollment(h.ctx, inflightEnID)
	h.check(err, "reading inflight enrollment")
	if en.Status != "completed" {
		t.Fatalf("inflight enrollment status = %s, want completed", en.Status)
	}
}

func TestSmallSampleMakesNoSuggestion(t *testing.T) {
	h := newImproveHarness(t, "")
	h.startExperiment()

	// 5 seeded + 4 approved from seedOwnerDecisions = 9 counted on betterID; 8 on worseID (17 total < 20).
	h.advance(24 * time.Hour)
	h.seedArm(h.betterID, 5, 3, 1, 0)
	h.seedArm(h.worseID, 8, 1, 1, 0)
	h.seedOwnerDecisions(5, 3, 1, "Too generic")

	h.advance(7 * 24 * time.Hour)
	h.advance(7 * 24 * time.Hour)

	all, err := h.improve.List(h.ctx, "")
	h.check(err, "listing suggestions")
	if len(all) != 0 {
		t.Fatalf("suggestions on small sample = %+v, want none", all)
	}

	missingBetter := angleDowntime + " has 9 of the 100 contacts needed"
	missingWorse := angleWater + " has 8 of the 100 contacts needed"
	missingPos := "the angles have 4 of the 10 positive replies needed"

	requireContainsAll(t, "GET /suggestions", h.getOK("/suggestions"),
		"Too early", missingBetter, missingWorse, missingPos, "No open suggestions")
	requireContainsAll(t, "GET /experiments", h.getOK("/experiments"),
		"Too early", missingBetter, missingWorse, missingPos, "too few to say")
	requireContainsAll(t, "GET /campaigns", h.getOK("/campaigns"), "too few to say", "4 of 17")
	requireContainsAll(t, "GET /quality", h.getOK("/quality"), "too few to say")
}

func TestEditedStepGetsANewBrief(t *testing.T) {
	h := newImproveHarness(t, "")
	h.startExperiment()
	h.setSuggest(rewriteStepJSON)

	h.advance(24 * time.Hour)
	h.seedOwnerDecisions(21, 10, 3, "Too wordy on follow-up")
	h.advance(7 * 24 * time.Hour)

	reqs := h.model.called("improve.suggest")
	if len(reqs) != 1 || reqs[0].Task != "draft" || reqs[0].PromptVersion != 1 || !reqs[0].JSON {
		t.Fatalf("improve.suggest calls = %+v, want 1 draft v1 JSON call", reqs)
	}
	var payload struct {
		Kind       string         `json:"kind"`
		StepNo     int            `json:"step_no"`
		OwnerEdits []results.Edit `json:"owner_edits"`
	}
	h.check(json.Unmarshal([]byte(reqs[0].User), &payload), "decoding improve.suggest input")
	if payload.Kind != improve.KindRewriteStep || payload.StepNo != 2 || len(payload.OwnerEdits) == 0 {
		t.Fatalf("improve.suggest payload = %+v, want rewrite_step step 2 with owner edits", payload)
	}

	sg := requireSingleOpen(t, h, improve.KindRewriteStep)
	if sg.StepNo != 2 || sg.NewBrief != newStep2Brief {
		t.Fatalf("rewrite_step suggestion = %+v, want step 2 with new brief", sg)
	}
	requireContainsAll(t, "GET /suggestions", h.getOK("/suggestions"), newStep2Brief, "10 of 21")
	requireContainsAll(t, "GET /quality", h.getOK("/quality"), "Often edited", "too wordy on follow-up")

	campBefore, stepsBefore, variantsBefore := h.campaignState()
	v1 := h.approvedStrategy()
	if loc := h.postRedirect("/suggestions/"+strconv.FormatInt(sg.ID, 10)+"/apply", nil); !strings.Contains(loc, "notice=applied") {
		t.Fatalf("Apply redirect = %q, want notice=applied", loc)
	}
	h.runOnce()

	v2 := h.approvedStrategy()
	campAfter, stepsAfter, variantsAfter := h.campaignState()
	if v2.ID == v1.ID || v2.BasedOn != v1.ID || v2.Sections[0].Steps[1].Brief != newStep2Brief {
		t.Fatalf("approved strategy after apply = %+v, want new version with updated step 2 brief", v2)
	}
	wantSteps := slices.Clone(stepsBefore)
	wantSteps[1].Brief = newStep2Brief
	campBefore.StrategyID = v2.ID
	if !reflect.DeepEqual(campAfter, campBefore) || !slices.EqualFunc(stepsAfter, wantSteps, sameCampaignStep) ||
		!slices.Equal(variantsAfter, variantsBefore) {
		t.Fatalf("campaign changed beyond step 2 brief: after=%+v steps=%+v variants=%+v", campAfter, stepsAfter, variantsAfter)
	}
}

func TestStaleSuggestionIsRefused(t *testing.T) {
	h := newImproveHarness(t, "")
	h.startExperiment()
	h.seedClearExperiment()
	h.advance(7 * 24 * time.Hour)
	h.advance(7 * 24 * time.Hour)

	sg := requireSingleOpen(t, h, improve.KindRetireVariant)

	// Owner changes the angles first through the strategy edit + approve flow.
	v1 := h.approvedStrategy()
	h.postOK("/strategy/"+strconv.FormatInt(v1.ID, 10)+"/edit", url.Values{
		"who": {v1.Sections[0].Who}, "places": {"Springfield, US"}, "categories": {"amenity=cafe"},
		"evidence": {campaign.EvidenceQuotes}, "fit": {v1.Sections[0].Fit},
		"angle_1": {angleDowntime}, "angle_2": {angleAlt},
		"step_1_day": {"0"}, "step_1_brief": {step1Brief}, "step_2_day": {"3"}, "step_2_brief": {step2Brief},
		"daily_volume": {"10"}, "stop_when": {v1.Sections[0].StopWhen}, "success": {v1.Sections[0].Success},
	})
	v2, ok, err := h.strategies.Latest(h.ctx)
	h.check(err, "reading owner-edited strategy")
	if !ok || v2.ID == v1.ID {
		t.Fatalf("expected new owner-edited strategy version, got %+v", v2)
	}
	h.postOK("/strategy/"+strconv.FormatInt(v2.ID, 10)+"/approve", nil)
	h.runOnce()

	loc := h.postRedirect("/suggestions/"+strconv.FormatInt(sg.ID, 10)+"/apply", nil)
	if !strings.Contains(loc, "notice=stale") {
		t.Fatalf("Apply redirect on stale suggestion = %q, want notice=stale", loc)
	}
	requireContainsAll(t, "stale notice", html.UnescapeString(h.getOK(loc)),
		"This campaign changed after the suggestion was made, so it wasn't applied.")

	got, err := h.improve.Get(h.ctx, sg.ID)
	h.check(err, "reading stale suggestion")
	if got.Status != "stale" || got.DecidedAt.IsZero() {
		t.Fatalf("suggestion after refused Apply = %+v, want stale with decided_at", got)
	}
	if applied := h.actionsByType(actionlog.SuggestionApplied); len(applied) != 0 {
		t.Errorf("suggestion.applied actions = %+v, want none", applied)
	}
	if stale := h.actionsByType(actionlog.SuggestionStale); len(stale) != 1 {
		t.Errorf("suggestion.stale actions = %+v, want 1", stale)
	}
	_, _, variants := h.campaignState()
	if !slices.Equal(activeVariantNames(variants), []string{angleDowntime, angleAlt}) {
		t.Errorf("active angles = %v, want owner's angles preserved", activeVariantNames(variants))
	}
}

func TestBudgetReachedStillReviews(t *testing.T) {
	h := newImproveHarness(t, "")
	h.startExperiment()
	h.seedClearExperiment()

	h.advance(7 * 24 * time.Hour)
	h.seedOwnerDecisions(21, 10, 2, "Too long")
	h.failSuggest(llm.ErrBudgetExceeded)
	h.advance(7 * 24 * time.Hour)

	rev, ok, err := h.improve.FindLatestReview(h.ctx)
	h.check(err, "reading review after budget reached")
	if !ok || !slices.ContainsFunc(rev.Notes, func(n string) bool { return strings.Contains(n, "budget") }) {
		t.Fatalf("latest review = %+v (ok=%v), want review noting budget reached", rev, ok)
	}
	sg := requireSingleOpen(t, h, improve.KindRetireVariant)
	if sg.VariantID != h.worseID {
		t.Fatalf("open suggestion target = %d, want worse angle %d", sg.VariantID, h.worseID)
	}
	requireContainsAll(t, "GET /suggestions", h.getOK("/suggestions"), "budget was reached", angleWater)
}

func TestNothingChangesWithoutTheOwner(t *testing.T) {
	h := newImproveHarness(t, "")
	h.startExperiment()
	h.setSuggest(rewriteStepJSON)
	h.seedClearExperiment()
	h.seedOwnerDecisions(21, 10, 2, "Too wordy")

	before := h.snapshot()
	for range 28 {
		h.advance(24 * time.Hour)
	}

	var reviewCount int
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM reviews`).Scan(&reviewCount), "counting reviews")
	if reviewCount < 4 {
		t.Fatalf("reviews written over 4 weeks = %d, want at least 4", reviewCount)
	}
	if open := h.openSuggestions(); len(open) != 2 {
		t.Fatalf("open suggestions after 4 weeks = %d, want 2", len(open))
	}
	if applied := h.actionsByType(actionlog.SuggestionApplied); len(applied) != 0 {
		t.Fatalf("suggestion.applied actions = %+v, want none without the owner", applied)
	}
	if after := h.snapshot(); !reflect.DeepEqual(after, before) {
		t.Fatalf("state changed without the owner:\nbefore=%+v\nafter=%+v", before, after)
	}
}

func TestFleetSummaryCountsOpenSuggestions(t *testing.T) {
	h := newImproveHarness(t, "r7-e2e-fleet-token")
	h.startExperiment()
	h.setSuggest(rewriteStepJSON)

	if sum := h.getSummary(); sum.Slot != 1 || sum.NeedsYou.Suggestions != 0 {
		t.Fatalf("initial summary = {slot:%d suggestions:%d}, want {1 0}", sum.Slot, sum.NeedsYou.Suggestions)
	}
	h.seedClearExperiment()
	h.advance(7 * 24 * time.Hour)
	h.seedOwnerDecisions(21, 10, 2, "Too wordy")
	h.advance(7 * 24 * time.Hour)

	open := h.openSuggestions()
	if len(open) != 2 {
		t.Fatalf("open suggestions = %d, want 2", len(open))
	}
	if sum := h.getSummary(); sum.NeedsYou.Suggestions != 2 {
		t.Fatalf("summary with 2 open suggestions = %d, want 2", sum.NeedsYou.Suggestions)
	}
	h.postRedirect("/suggestions/"+strconv.FormatInt(open[0].ID, 10)+"/dismiss", nil)
	if sum := h.getSummary(); sum.NeedsYou.Suggestions != 1 {
		t.Fatalf("summary after dismiss = %d, want 1", sum.NeedsYou.Suggestions)
	}
	h.postRedirect("/suggestions/"+strconv.FormatInt(open[1].ID, 10)+"/apply", nil)
	if sum := h.getSummary(); sum.NeedsYou.Suggestions != 0 {
		t.Fatalf("summary after apply = %d, want 0", sum.NeedsYou.Suggestions)
	}
}

func requireSingleOpen(t *testing.T, h *improveHarness, kind string) improve.Suggestion {
	t.Helper()
	open := h.openSuggestions()
	if len(open) != 1 || open[0].Kind != kind {
		t.Fatalf("open suggestions = %+v, want one %s", open, kind)
	}
	return open[0]
}

func requireContainsAll(t *testing.T, label, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("%s missing %q", label, want)
		}
	}
}

func requireRetireEvidence(t *testing.T, sg improve.Suggestion, betterID, worseID int64) {
	t.Helper()
	if sg.Evidence.Verdict.State != "clear" || len(sg.Evidence.Arms) != 2 {
		t.Fatalf("retire evidence = %+v, want clear verdict with two arms", sg.Evidence)
	}
	better, worse := sg.Evidence.Arms[sg.Evidence.Verdict.Better], sg.Evidence.Arms[sg.Evidence.Verdict.Worse]
	if better.VariantID != betterID || worse.VariantID != worseID ||
		better.Counted != 100 || better.Positive != 20 || worse.Counted != 100 || worse.Positive != 3 {
		t.Fatalf("evidence arms = better %+v worse %+v, want 20/100 and 3/100", better, worse)
	}
	if better.PositiveRate().Low <= worse.PositiveRate().High {
		t.Fatalf("positive ranges overlap: better=%+v worse=%+v", better.PositiveRate(), worse.PositiveRate())
	}
}

func requireAppliedThroughStrategy(t *testing.T, h *improveHarness, v1 strategy.Version, suggestionID int64) {
	t.Helper()
	v2 := h.approvedStrategy()
	if v2.ID == v1.ID || v2.Origin != "owner" || v2.BasedOn != v1.ID ||
		!slices.Equal(v2.Sections[0].Angles, []string{angleDowntime}) {
		t.Fatalf("approved strategy after apply = %+v, want owner version based on %d with [%q]", v2, v1.ID, angleDowntime)
	}
	applied := h.actionsByType(actionlog.SuggestionApplied)
	if len(applied) != 1 || applied[0].Detail["through"] != "strategy" ||
		int64(applied[0].Detail["suggestion_id"].(float64)) != suggestionID {
		t.Fatalf("suggestion.applied actions = %+v, want one through strategy for %d", applied, suggestionID)
	}
}

func activeVariantNames(variants []campaign.Variant) []string {
	var names []string
	for _, v := range variants {
		if v.Active {
			names = append(names, v.Name)
		}
	}
	return names
}

func sortedIDs(a, b int64) []int64 {
	ids := []int64{a, b}
	slices.Sort(ids)
	return ids
}

func sameCampaignStep(a, b campaign.Step) bool {
	return a.StepNo == b.StepNo && a.OffsetDays == b.OffsetDays && a.Brief == b.Brief
}
