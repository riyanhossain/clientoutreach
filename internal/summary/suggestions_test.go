package summary_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSummaryCountsOpenSuggestions(t *testing.T) {
	e := newEnv(t)
	if got := e.now(t).NeedsYou.Suggestions; got != 0 {
		t.Fatalf("empty NeedsYou.Suggestions = %d, want 0", got)
	}

	campaign := e.exec(t, `INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES ('Dentists in Austin', 'A', 'osm', '{}', 'email', '[]', 10, 50, 'active', 0)`)
	vA := e.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'Angle A', 'secret angle A', 1)`, campaign)
	vB := e.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'Angle B', 'secret angle B', 1)`, campaign)
	_ = vA

	add := func(kind string, variantID, stepNo any, name, brief, status string) {
		var decided any
		if status != "open" {
			decided = store.Ms(t0)
		}
		e.exec(t, `INSERT INTO suggestions (kind, campaign_id, variant_id, step_no, new_name, new_brief,
			before_json, evidence_json, status, created_at, decided_at)
			VALUES (?, ?, ?, ?, ?, ?, '{"secret":"before"}', '{"secret":"evidence"}', ?, ?, ?)`,
			kind, campaign, variantID, stepNo, name, brief, status, store.Ms(yesterday), decided)
	}

	add("try_variant", nil, nil, "Secret new angle", "Secret new brief", "open")
	add("rewrite_step", nil, 2, "", "Secret step two brief", "open")
	add("retire_variant", vB, nil, "", "", "applied")
	add("rewrite_step", nil, 1, "", "Dismissed brief", "dismissed")
	add("rewrite_step", nil, 3, "", "Stale brief", "stale")

	sum := e.now(t)
	if sum.NeedsYou.Suggestions != 2 {
		t.Errorf("NeedsYou.Suggestions = %d, want 2 open suggestions", sum.NeedsYou.Suggestions)
	}

	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshalling summary: %v", err)
	}
	for _, forbidden := range []string{
		"Dentists in Austin",
		"Secret new angle",
		"Secret new brief",
		"Secret step two brief",
		"Dismissed brief",
		"Stale brief",
		"secret",
	} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("summary leaked suggestion text %q: %s", forbidden, raw)
		}
	}
}
