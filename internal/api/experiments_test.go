package api

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestImprovementScreensKeepAgentsApart(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Agent A"), f.create("Agent B")

	campaignID := seedImprovementCampaign(f, a.ID, "Experiment marker A")
	var variantID int64
	if err := f.svc(a.ID).DB.QueryRow(`SELECT id FROM variants WHERE campaign_id = ?`, campaignID).Scan(&variantID); err != nil {
		t.Fatalf("reading test angle: %v", err)
	}
	f.exec(a.ID, `INSERT INTO experiments (campaign_id, variant_ids_json, started_at, end_reason)
		VALUES (?, ?, ?, '')`, campaignID, fmt.Sprintf("[%d]", variantID), store.Ms(t0.Add(-24*time.Hour)))

	f.exec(a.ID, `INSERT INTO actions (at, type, channel, campaign_id, prompt_id, prompt_version, model, result,
		reason, duration_ms, cost_micros, detail_json)
		VALUES (?, 'approval.rejected', '', ?, 'quality marker a', 1, '', 'success', 'quality marker a', 0, 0, '{}')`,
		store.Ms(t0.Add(-time.Hour)), campaignID)

	saveRewriteSuggestion(t, f, a.ID, campaignID)

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/experiments", a.ID, b.ID, "Experiment marker A")
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/quality", a.ID, b.ID, "quality marker a")
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/suggestions", a.ID, b.ID, "Experiment marker A")
}

func TestApplyGoesThroughImprove(t *testing.T) {
	f := newFixture(t)
	a := f.create("Agent A")
	campaignID := seedImprovementCampaign(f, a.ID, "Austin clinics")
	suggestionID := saveRewriteSuggestion(t, f, a.ID, campaignID)

	rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/suggestions/"+jsonNumber(suggestionID)+"/apply", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST apply = %d %s, want 200", rec.Code, rec.Body)
	}
	got, err := f.svc(a.ID).Improve.Get(t.Context(), suggestionID)
	if err != nil || got.Status != "applied" {
		t.Fatalf("suggestion = %+v, %v; want applied through improve.Service", got, err)
	}
	var brief string
	if err := f.svc(a.ID).DB.QueryRow(`SELECT brief FROM campaign_steps WHERE campaign_id = ? AND step_no = 1`,
		campaignID).Scan(&brief); err != nil || brief != "Rewritten brief" {
		t.Errorf("step brief = %q, %v; want the suggestion's rewritten brief", brief, err)
	}
}

func TestSecondApplyRefusedAsDecided(t *testing.T) {
	f := newFixture(t)
	a := f.create("Agent A")
	campaignID := seedImprovementCampaign(f, a.ID, "Austin clinics")
	suggestionID := saveRewriteSuggestion(t, f, a.ID, campaignID)
	path := "/api/agents/" + a.ID + "/suggestions/" + jsonNumber(suggestionID) + "/apply"

	if rec := f.do(http.MethodPost, path, ""); rec.Code != http.StatusOK {
		t.Fatalf("first apply = %d %s, want 200", rec.Code, rec.Body)
	}
	rec := f.do(http.MethodPost, path, "")
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusConflict || body.Error.Code != "suggestion_decided" {
		t.Errorf("second apply = %d %q, want 409 suggestion_decided", rec.Code, body.Error.Code)
	}
}

func TestStaleSuggestionRefused(t *testing.T) {
	f := newFixture(t)
	a := f.create("Agent A")
	campaignID := seedImprovementCampaign(f, a.ID, "Austin clinics")
	suggestionID := saveRewriteSuggestion(t, f, a.ID, campaignID)
	f.exec(a.ID, `UPDATE campaign_steps SET brief = 'Owner edit' WHERE campaign_id = ? AND step_no = 1`, campaignID)

	rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/suggestions/"+jsonNumber(suggestionID)+"/apply", "")
	var body errorBody
	apitest.JSON(t, rec, &body)
	if rec.Code != http.StatusConflict || body.Error.Code != "suggestion_stale" {
		t.Fatalf("apply stale suggestion = %d %q, want 409 suggestion_stale", rec.Code, body.Error.Code)
	}
	got, err := f.svc(a.ID).Improve.Get(t.Context(), suggestionID)
	if err != nil || got.Status != "stale" {
		t.Errorf("suggestion = %+v, %v; want stale", got, err)
	}
	var brief string
	if err := f.svc(a.ID).DB.QueryRow(`SELECT brief FROM campaign_steps WHERE campaign_id = ? AND step_no = 1`,
		campaignID).Scan(&brief); err != nil || brief != "Owner edit" {
		t.Errorf("step brief = %q, %v; want owner's edit preserved", brief, err)
	}
}

func TestSuggestionActionsStayWithinTheAddressedAgent(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Agent A"), f.create("Agent B")
	campaignA := seedImprovementCampaign(f, a.ID, "Agent A campaign")
	campaignB := seedImprovementCampaign(f, b.ID, "Agent B campaign")
	applyA := saveRewriteSuggestion(t, f, a.ID, campaignA)
	applyB := saveRewriteSuggestion(t, f, b.ID, campaignB)
	dismissA := saveRewriteSuggestion(t, f, a.ID, seedImprovementCampaign(f, a.ID, "Agent A second campaign"))
	dismissB := saveRewriteSuggestion(t, f, b.ID, seedImprovementCampaign(f, b.ID, "Agent B second campaign"))
	if applyA != applyB || dismissA != dismissB {
		t.Fatalf("test suggestions have different ids between agents: apply %d/%d, dismiss %d/%d", applyA, applyB, dismissA, dismissB)
	}

	if rec := f.do(http.MethodPost, "/api/agents/"+b.ID+"/suggestions/"+jsonNumber(applyA)+"/apply", ""); rec.Code != http.StatusOK {
		t.Fatalf("POST agent B apply = %d %s, want 200", rec.Code, rec.Body)
	}
	if rec := f.do(http.MethodPost, "/api/agents/"+b.ID+"/suggestions/"+jsonNumber(dismissA)+"/dismiss", ""); rec.Code != http.StatusOK {
		t.Fatalf("POST agent B dismiss = %d %s, want 200", rec.Code, rec.Body)
	}
	for _, check := range []struct {
		agentID string
		id      int64
		want    string
	}{
		{a.ID, applyA, "open"}, {a.ID, dismissA, "open"},
		{b.ID, applyB, "applied"}, {b.ID, dismissB, "dismissed"},
	} {
		got, err := f.svc(check.agentID).Improve.Get(t.Context(), check.id)
		if err != nil || got.Status != check.want {
			t.Errorf("agent %s suggestion %d = %q, %v; want %q", check.agentID, check.id, got.Status, err, check.want)
		}
	}
}

func TestDaysToGoWordsExplainTheEstimateAndNoPace(t *testing.T) {
	for _, tc := range []struct {
		days   int
		paused bool
		want   string
	}{
		{days: 21, want: "About 3 more weeks at this pace (21 days, including 14 days for replies to arrive)"},
		{days: -1, want: "No new leads in the last two weeks, so days to go cannot be estimated"},
		{days: -1, paused: true, want: "No new leads in the last two weeks (campaign is paused, so days to go cannot be estimated)"},
	} {
		if got := daysToGoWords(tc.days, tc.paused); got != tc.want {
			t.Errorf("daysToGoWords(%d, %t) = %q, want %q", tc.days, tc.paused, got, tc.want)
		}
	}
}

func seedImprovementCampaign(f *fixture, agentID, name string) int64 {
	f.t.Helper()
	campaignID := f.exec(agentID, `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'manual', '{}', 'email', '[]', 5, 0, 'active', ?)`, name, store.Ms(t0))
	f.exec(agentID, `INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief)
		VALUES (?, 1, 0, 'Original brief')`, campaignID)
	f.exec(agentID, `INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'Angle A', 'An existing angle', 1)`, campaignID)
	return campaignID
}

func saveRewriteSuggestion(t *testing.T, f *fixture, agentID string, campaignID int64) int64 {
	t.Helper()
	id, err := f.svc(agentID).Improve.Save(t.Context(), improve.Suggestion{
		Kind: improve.KindRewriteStep, CampaignID: campaignID, StepNo: 1, NewBrief: "Rewritten brief",
		Evidence: improve.Evidence{
			From: t0.AddDate(0, 0, -28), To: t0,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 30, Edited: 12}},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion: %v", err)
	}
	return id
}

func jsonNumber(value int64) string {
	return strconv.FormatInt(value, 10)
}
