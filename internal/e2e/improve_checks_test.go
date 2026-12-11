package e2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// suggestionsScreen is what the Suggestions screen shows.
type suggestionsScreen struct {
	OpenCount int              `json:"open_count"`
	Open      []openSuggestion `json:"open"`
}

type openSuggestion struct {
	ID       int64 `json:"id"`
	Evidence struct {
		Steps []stepEdits `json:"steps"`
	} `json:"evidence"`
}

// stepEdits is how many of a step's emails the owner decided and edited.
type stepEdits struct {
	StepNo  int `json:"step_no"`
	Decided int `json:"decided"`
	Edited  int `json:"edited"`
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
