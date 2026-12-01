package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

func TestApplyFromTheScreen(t *testing.T) {
	f := newSuggestionsFixture(t)
	c, _, vars := f.saveCampaign(t, "Austin clinics", nil, []campaign.Variant{
		{Name: "Lead with the phone layout", Brief: "Open with what the booking page looks like on a phone.", Active: true},
		{Name: "Lead with footer year", Brief: "Open with the outdated copyright year in the site footer.", Active: true},
	})
	f.setTrusted(t, c.ID)

	id, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRetireVariant,
		CampaignID: c.ID,
		VariantID:  vars[1].ID,
		Evidence: improve.Evidence{
			From: suggestionsStart.AddDate(0, 0, -42),
			To:   suggestionsStart,
			Arms: []results.Arm{
				{CampaignID: c.ID, VariantID: vars[0].ID, Name: vars[0].Name, Counted: 140, Positive: 18, Replied: 24, Stops: 1},
				{CampaignID: c.ID, VariantID: vars[1].ID, Name: vars[1].Name, Counted: 130, Positive: 2, Replied: 7, Stops: 2},
			},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion: %v", err)
	}

	// A GET never changes anything.
	status, _ := f.getStatus(t, http.MethodGet, fmt.Sprintf("/suggestions/%d/apply", id), nil)
	if status == http.StatusOK || status == http.StatusSeeOther {
		t.Fatalf("GET /suggestions/%d/apply = %d, want method refused", id, status)
	}
	if sg, err := f.improve.Get(t.Context(), id); err != nil || sg.Status != "open" {
		t.Fatalf("suggestion after GET = %+v, %v; want still open", sg, err)
	}

	// Missing suggestion answers 404.
	if resp := f.post(t, "/suggestions/99999/apply", f.sameOrigin("/suggestions"), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST /suggestions/99999/apply = %d, want 404", resp.StatusCode)
	}

	raw := f.postAction(t, fmt.Sprintf("/suggestions/%d/apply", id))
	if strings.Contains(raw, "ZgotmplZ") {
		t.Error("applied page contains html/template sanitization marker ZgotmplZ")
	}
	page := text(raw)
	stringsJoinCheck(t, page,
		"Applied to Austin clinics:",
		`stopped using "Lead with footer year" for new leads`,
		"Austin clinics is back to review all, so its next sequences wait for your approval.",
	)

	sg, err := f.improve.Get(t.Context(), id)
	if err != nil || sg.Status != "applied" {
		t.Fatalf("suggestion after Apply = %+v, %v; want applied", sg, err)
	}
	if got := f.campaignTrustLevel(t, c.ID); got != "review_all" {
		t.Errorf("campaign trust = %q, want review_all", got)
	}
	_, _, afterVars, err := f.campaigns.Get(t.Context(), c.ID)
	if err != nil {
		t.Fatalf("getting campaign after Apply: %v", err)
	}
	if !afterVars[0].Active || afterVars[1].Active {
		t.Errorf("variants after Apply = %+v, want first active and second retired", afterVars)
	}

	// Pressing Apply again on an already-decided suggestion reports ErrNotOpen in plain words without applying twice.
	secondPage := text(f.postAction(t, fmt.Sprintf("/suggestions/%d/apply", id)))
	stringsJoinCheck(t, secondPage, "Already decided:", "already decided (applied)")
	applied, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SuggestionApplied}})
	if err != nil || len(applied) != 1 {
		t.Errorf("suggestion.applied entries = %+v, %v; want 1", applied, err)
	}
}

func TestStaleSuggestionSaysWhy(t *testing.T) {
	f := newSuggestionsFixture(t)
	c, steps, vars := f.saveCampaign(t, "Austin home services", nil, []campaign.Variant{
		{Name: "Phone speed opener", Brief: "Open with mobile load time.", Active: true},
	})

	id, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: c.ID,
		StepNo:     1,
		NewBrief:   "Proposed brief from weekly review.",
		Evidence: improve.Evidence{
			From:  suggestionsStart.AddDate(0, 0, -28),
			To:    suggestionsStart,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 30, Edited: 12}},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion: %v", err)
	}

	steps[0].Brief = "Owner's own hand-edited Step 1 brief."
	if _, err := f.campaigns.Save(t.Context(), c, steps, vars); err != nil {
		t.Fatalf("updating campaign: %v", err)
	}

	page := text(f.postAction(t, fmt.Sprintf("/suggestions/%d/apply", id)))
	const wantStale = "This campaign changed after the suggestion was made, so it wasn't applied."
	if !strings.Contains(page, wantStale) {
		t.Errorf("page after stale Apply lacks %q:\n%s", wantStale, page)
	}

	sg, err := f.improve.Get(t.Context(), id)
	if err != nil || sg.Status != "stale" {
		t.Fatalf("suggestion status = %+v, %v; want stale", sg, err)
	}
	_, stepsAfter, _, err := f.campaigns.Get(t.Context(), c.ID)
	if err != nil {
		t.Fatalf("getting campaign: %v", err)
	}
	if stepsAfter[0].Brief != "Owner's own hand-edited Step 1 brief." {
		t.Errorf("step 1 brief = %q, want owner's edit preserved", stepsAfter[0].Brief)
	}
}

func TestDismissFromTheScreen(t *testing.T) {
	f := newSuggestionsFixture(t)
	c, _, _ := f.saveCampaign(t, "Dallas dental", nil, []campaign.Variant{
		{Name: "Phone booking opener", Brief: "Open with phone booking friction.", Active: true},
	})

	id, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: c.ID,
		StepNo:     1,
		NewBrief:   "Shorter opener with one question.",
		Evidence: improve.Evidence{
			From:  suggestionsStart.AddDate(0, 0, -28),
			To:    suggestionsStart,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 25, Edited: 10}},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion: %v", err)
	}

	// A GET never dismisses.
	status, _ := f.getStatus(t, http.MethodGet, fmt.Sprintf("/suggestions/%d/dismiss", id), nil)
	if status == http.StatusOK || status == http.StatusSeeOther {
		t.Fatalf("GET /suggestions/%d/dismiss = %d, want method refused", id, status)
	}

	page := text(f.postAction(t, fmt.Sprintf("/suggestions/%d/dismiss", id)))
	stringsJoinCheck(t, page,
		"Dismissed",
		"Dallas dental",
		"28 days",
		"Mon 28 Dec",
	)

	sg, err := f.improve.Get(t.Context(), id)
	if err != nil || sg.Status != "dismissed" {
		t.Fatalf("suggestion after Dismiss = %+v, %v; want dismissed", sg, err)
	}
	openCount, err := f.improve.CountOpen(t.Context())
	if err != nil || openCount != 0 {
		t.Errorf("CountOpen = %d, %v; want 0", openCount, err)
	}

	// Dismissing again answers ErrNotOpen in plain words.
	secondPage := text(f.postAction(t, fmt.Sprintf("/suggestions/%d/dismiss", id)))
	stringsJoinCheck(t, secondPage, "Already decided:", "already decided (dismissed)")
}

func TestApplyRefusesAnotherOrigin(t *testing.T) {
	f := newSuggestionsFixture(t)
	c, _, _ := f.saveCampaign(t, "Austin clinics", nil, []campaign.Variant{
		{Name: "Phone opener", Brief: "Open with phone layout.", Active: true},
	})

	id, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: c.ID,
		StepNo:     1,
		NewBrief:   "Short direct opener.",
		Evidence: improve.Evidence{
			From:  suggestionsStart.AddDate(0, 0, -28),
			To:    suggestionsStart,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 30, Edited: 12}},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion: %v", err)
	}

	cases := []struct {
		name   string
		path   string
		header http.Header
	}{
		{"apply from foreign Origin", fmt.Sprintf("/suggestions/%d/apply", id), http.Header{"Origin": {"https://evil.example"}}},
		{"apply from foreign Referer", fmt.Sprintf("/suggestions/%d/apply", id), http.Header{"Referer": {"https://evil.example/attack"}}},
		{"apply with no Origin or Referer", fmt.Sprintf("/suggestions/%d/apply", id), http.Header{}},
		{"dismiss from foreign Origin", fmt.Sprintf("/suggestions/%d/dismiss", id), http.Header{"Origin": {"https://evil.example"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := f.post(t, tc.path, tc.header, "")
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST %s = %d, want 403 Forbidden", tc.path, resp.StatusCode)
			}
		})
	}

	sg, err := f.improve.Get(t.Context(), id)
	if err != nil || sg.Status != "open" {
		t.Fatalf("suggestion after cross-origin POSTs = %+v, %v; want still open", sg, err)
	}
}
