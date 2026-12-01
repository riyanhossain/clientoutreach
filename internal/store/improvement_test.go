package store_test

import (
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// Valid inserts for the R7 improvement tables, in the style of
// fixtures_test.go.
const (
	insertExperimentSQL = `INSERT INTO experiments (campaign_id, variant_ids_json, started_at, end_reason)
		VALUES (?, '[1,2]', 0, '')`

	insertReviewSQL = `INSERT INTO reviews (week_at, body_json, created_at) VALUES (?, '{}', 0)`

	insertSuggestionSQL = `INSERT INTO suggestions (kind, campaign_id, variant_id, step_no, new_name, new_brief,
			before_json, evidence_json, status, created_at)
		VALUES (?, ?, ?, ?, '', '', '{}', '{}', 'open', 0)`

	endExperimentSQL = `UPDATE experiments SET ended_at = 1, end_reason = 'angles_changed' WHERE id = ?`
)

func TestImprovementMigrationAddsTables(t *testing.T) {
	db := storetest.New(t)

	columns := schemaColumns(t, db)
	indexes := schemaList(t, db, `
		SELECT m.name, iif(l."unique", 'UNIQUE ', '') || group_concat(i.name, ',' ORDER BY i.seqno)
		FROM sqlite_schema AS m, pragma_index_list(m.name) AS l, pragma_index_info(l.name) AS i
		WHERE m.type = 'table' AND l.origin != 'pk'
		GROUP BY m.name, l.name`)
	foreignKeys := schemaList(t, db, `
		SELECT m.name, f."from" || ' -> ' || f."table" || '.' || f."to"
		FROM sqlite_schema AS m, pragma_foreign_key_list(m.name) AS f
		WHERE m.type = 'table'`)
	for _, c := range []struct {
		table                string
		columns              []string
		indexes, foreignKeys []string // sorted
	}{
		{"experiments",
			[]string{"id", "campaign_id", "variant_ids_json", "started_at", "ended_at NULL", "end_reason"},
			[]string{"UNIQUE campaign_id"}, // partial: running rows only
			[]string{"campaign_id -> campaigns.id"}},
		{"reviews",
			[]string{"id", "week_at", "body_json", "created_at"},
			[]string{"UNIQUE week_at"}, nil},
		{"suggestions",
			[]string{"id", "review_id NULL", "kind", "campaign_id", "variant_id NULL", "step_no NULL", "new_name",
				"new_brief", "before_json", "evidence_json", "status", "created_at", "decided_at NULL"},
			// Partial, open rows only; the COALESCE parts are expressions, which
			// pragma_index_info leaves unnamed. TestOneOpenSuggestionPerTarget proves them.
			[]string{"UNIQUE kind,campaign_id"},
			[]string{"campaign_id -> campaigns.id", "review_id -> reviews.id", "variant_id -> variants.id"}},
	} {
		var got []string
		for _, col := range columns[c.table] {
			if col.nullable {
				got = append(got, col.name+" NULL")
			} else {
				got = append(got, col.name)
			}
		}
		if !slices.Equal(got, c.columns) {
			t.Errorf("%s columns:\n got %v\nwant %v", c.table, got, c.columns)
		}
		if g, w := indexes[c.table], c.indexes; !slices.Equal(g, w) {
			t.Errorf("%s indexes:\n got %v\nwant %v", c.table, g, w)
		}
		if g, w := foreignKeys[c.table], c.foreignKeys; !slices.Equal(g, w) {
			t.Errorf("%s foreign keys:\n got %v\nwant %v", c.table, g, w)
		}
	}
}

func TestImprovementTablesEnforceTheirConstraints(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	variantID := mustExec(t, db, insertVariantSQL, campaignID)
	experimentID := mustExec(t, db, insertExperimentSQL, campaignID)
	suggestionID := mustExec(t, db, insertSuggestionSQL, "try_variant", campaignID, nil, nil)
	refused := []struct {
		name, want, query string
		args              []any
	}{
		{"experiment of no campaign", "FOREIGN KEY constraint failed", insertExperimentSQL, []any{999}},
		{"unknown end reason", "CHECK constraint failed",
			`UPDATE experiments SET ended_at = 1, end_reason = 'paused' WHERE id = ?`, []any{experimentID}},
		{"ended with no reason", "CHECK constraint failed",
			`UPDATE experiments SET ended_at = 1 WHERE id = ?`, []any{experimentID}},
		{"reason while running", "CHECK constraint failed",
			`UPDATE experiments SET end_reason = 'angles_changed' WHERE id = ?`, []any{experimentID}},
		{"unknown kind", "CHECK constraint failed", insertSuggestionSQL, []any{"retire_campaign", campaignID, nil, nil}},
		{"suggestion for no campaign", "FOREIGN KEY constraint failed", insertSuggestionSQL,
			[]any{"retire_variant", 999, variantID, nil}},
		{"suggestion for no variant", "FOREIGN KEY constraint failed", insertSuggestionSQL,
			[]any{"retire_variant", campaignID, 999, nil}},
		{"suggestion from no review", "FOREIGN KEY constraint failed",
			`UPDATE suggestions SET review_id = 999 WHERE id = ?`, []any{suggestionID}},
		{"unknown status", "CHECK constraint failed",
			`UPDATE suggestions SET status = 'done', decided_at = 1 WHERE id = ?`, []any{suggestionID}},
		{"decided with no time", "CHECK constraint failed",
			`UPDATE suggestions SET status = 'applied' WHERE id = ?`, []any{suggestionID}},
		{"open with a decided time", "CHECK constraint failed",
			`UPDATE suggestions SET decided_at = 1 WHERE id = ?`, []any{suggestionID}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) { execFails(t, db, c.want, c.query, c.args...) })
	}

	reviewID := mustExec(t, db, insertReviewSQL, 0)
	mustExec(t, db, `UPDATE suggestions SET review_id = ? WHERE id = ?`, reviewID, suggestionID)
	mustExec(t, db, insertSuggestionSQL, "retire_variant", campaignID, variantID, nil)
	mustExec(t, db, insertSuggestionSQL, "rewrite_step", campaignID, nil, 2)
	mustExec(t, db, endExperimentSQL, experimentID)
}

func TestOneRunningExperimentPerCampaign(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	runningID := mustExec(t, db, insertExperimentSQL, campaignID)

	execFails(t, db, "UNIQUE constraint failed", insertExperimentSQL, campaignID)
	mustExec(t, db, insertExperimentSQL, mustExec(t, db, insertCampaignSQL, "Plumbers"))

	mustExec(t, db, endExperimentSQL, runningID)
	mustExec(t, db, endExperimentSQL, mustExec(t, db, insertExperimentSQL, campaignID))
	mustExec(t, db, insertExperimentSQL, campaignID)
}

func TestEndedExperimentNeverChanges(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	id := mustExec(t, db, insertExperimentSQL, campaignID)
	mustExec(t, db, endExperimentSQL, id)

	const want = "an ended experiment never changes"
	execFails(t, db, want, `UPDATE experiments SET ended_at = NULL, end_reason = '' WHERE id = ?`, id)
	execFails(t, db, want, `UPDATE experiments SET ended_at = 2 WHERE id = ?`, id)
	execFails(t, db, want, `UPDATE experiments SET variant_ids_json = '[1,3]' WHERE id = ?`, id)
}

func TestOneOpenSuggestionPerTarget(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	otherCampaignID := mustExec(t, db, insertCampaignSQL, "Plumbers")
	variantID := mustExec(t, db, insertVariantSQL, campaignID)
	otherVariantID := mustExec(t, db, `INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'B', 'Lead with the reviews', 1)`, campaignID)

	targets := [][]any{
		{"try_variant", campaignID, nil, nil}, // no variant and no step: NULLs must still collide
		{"retire_variant", campaignID, variantID, nil},
		{"rewrite_step", campaignID, nil, 2},
	}
	for _, target := range targets {
		mustExec(t, db, insertSuggestionSQL, target...)
	}
	for _, target := range targets {
		execFails(t, db, "UNIQUE constraint failed", insertSuggestionSQL, target...)
	}

	for _, other := range [][]any{
		{"try_variant", otherCampaignID, nil, nil},
		{"retire_variant", campaignID, otherVariantID, nil},
		{"rewrite_step", campaignID, nil, 3},
		{"rewrite_step", campaignID, variantID, 2},
	} {
		mustExec(t, db, insertSuggestionSQL, other...)
	}

	mustExec(t, db, `UPDATE suggestions SET status = 'dismissed', decided_at = 1 WHERE kind = 'try_variant'
		AND campaign_id = ?`, campaignID)
	mustExec(t, db, insertSuggestionSQL, targets[0]...)
}

func TestDecidedSuggestionNeverChanges(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")

	const want = "a decided suggestion never changes"
	for step, status := range []string{"applied", "dismissed", "stale"} {
		id := mustExec(t, db, insertSuggestionSQL, "rewrite_step", campaignID, nil, step+1)
		mustExec(t, db, `UPDATE suggestions SET status = ?, decided_at = 1 WHERE id = ?`, status, id)

		execFails(t, db, want, `UPDATE suggestions SET status = 'open', decided_at = NULL WHERE id = ?`, id)
		execFails(t, db, want, `UPDATE suggestions SET status = 'applied', decided_at = 2 WHERE id = ?`, id)
		execFails(t, db, want, `UPDATE suggestions SET new_brief = 'Ask about the booking page' WHERE id = ?`, id)
	}
}

func TestNoImprovementRowIsDeleted(t *testing.T) {
	db := storetest.New(t)
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	running := mustExec(t, db, insertExperimentSQL, campaignID)
	ended := mustExec(t, db, insertExperimentSQL, mustExec(t, db, insertCampaignSQL, "Plumbers"))
	mustExec(t, db, endExperimentSQL, ended)
	open := mustExec(t, db, insertSuggestionSQL, "try_variant", campaignID, nil, nil)
	decided := mustExec(t, db, insertSuggestionSQL, "rewrite_step", campaignID, nil, 1)
	mustExec(t, db, `UPDATE suggestions SET status = 'dismissed', decided_at = 1 WHERE id = ?`, decided)
	review := mustExec(t, db, insertReviewSQL, 0)

	for _, c := range []struct {
		table, want string
		id          int64
	}{
		{"experiments", "experiments are never deleted", running},
		{"experiments", "experiments are never deleted", ended},
		{"suggestions", "suggestions are never deleted", open},
		{"suggestions", "suggestions are never deleted", decided},
		{"reviews", "reviews is append-only", review},
	} {
		execFails(t, db, c.want, "DELETE FROM "+c.table+" WHERE id = ?", c.id)
	}
}

func TestReviewNeverChanges(t *testing.T) {
	db := storetest.New(t)
	id := mustExec(t, db, insertReviewSQL, 0)

	execFails(t, db, "reviews is append-only", `UPDATE reviews SET body_json = '{"campaigns":[]}' WHERE id = ?`, id)
}

func TestReviewWeekIsUnique(t *testing.T) {
	db := storetest.New(t)
	const week = 1_764_547_200_000 // a Monday 00:00, in ms
	mustExec(t, db, insertReviewSQL, week)

	execFails(t, db, "UNIQUE constraint failed", insertReviewSQL, week)
	mustExec(t, db, insertReviewSQL, week+7*24*60*60*1000)
}
