package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// Valid inserts for the migration 0003 tables, in the style of fixtures_test.go.
const (
	insertStrategySQL = `INSERT INTO strategies (version, status, origin, dictated_text, sections_json,
			missing_json, fail_reason, created_at)
		VALUES (?, ?, ?, '', '[]', '[]', '', 0)`

	insertEvidenceSQL = `INSERT INTO evidence (lead_id, quote, page_url, bears_on, found_at)
		VALUES (?, ?, 'https://example.com/about', ?, 0)`
)

func TestMigration0003AddsStrategyAndEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")
	old := versionOneDatabase(t, path)
	mustExec(t, old, insertCampaignSQL, "Dentists")
	if err := old.Close(); err != nil {
		t.Fatalf("closing the old database: %v", err)
	}

	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	for table, want := range map[string]int{"strategies": 0, "evidence": 0, "campaigns": 1} {
		if n := countRows(t, db, table); n != want {
			t.Errorf("%s has %d rows, want %d", table, n, want)
		}
	}
	var strategyID sql.NullInt64
	if err := db.QueryRowContext(t.Context(), `SELECT strategy_id FROM campaigns`).Scan(&strategyID); err != nil {
		t.Fatalf("reading the old campaign: %v", err)
	}
	if strategyID.Valid {
		t.Errorf("old campaign's strategy_id = %d, want NULL", strategyID.Int64)
	}
}

func TestOnlyOneApprovedStrategy(t *testing.T) {
	db := storetest.New(t)
	mustExec(t, db, insertStrategySQL, 1, "approved", "bot")

	execFails(t, db, "UNIQUE constraint failed", insertStrategySQL, 2, "approved", "owner")
	proposed := mustExec(t, db, insertStrategySQL, 2, "proposed", "owner")
	execFails(t, db, "UNIQUE constraint failed", `UPDATE strategies SET status = 'approved' WHERE id = ?`, proposed)

	// Approving supersedes the old version first, as strategy.Approve does.
	mustExec(t, db, `UPDATE strategies SET status = 'superseded' WHERE version = 1`)
	mustExec(t, db, `UPDATE strategies SET status = 'approved' WHERE id = ?`, proposed)
}

func TestStrategyAndEvidenceTablesEnforceTheirConstraints(t *testing.T) {
	db := storetest.New(t)
	leadID := mustExec(t, db, insertLeadSQL, "node/1")
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	strategyID := mustExec(t, db, insertStrategySQL, 1, "proposed", "bot")
	mustExec(t, db, insertEvidenceSQL, leadID, "We fit crowns in a day.", "what")

	refused := []struct {
		name, want, query string
		args              []any
	}{
		{"unknown status", "CHECK constraint failed", insertStrategySQL, []any{2, "pending", "bot"}},
		{"unknown origin", "CHECK constraint failed", insertStrategySQL, []any{2, "proposed", "model"}},
		{"version twice", "UNIQUE constraint failed", insertStrategySQL, []any{1, "proposed", "owner"}},
		{"based on no version", "FOREIGN KEY constraint failed", `UPDATE strategies SET based_on = 999 WHERE id = ?`, []any{strategyID}},
		{"applied by no version", "FOREIGN KEY constraint failed", `UPDATE campaigns SET strategy_id = 999 WHERE id = ?`, []any{campaignID}},
		{"unknown bears_on", "CHECK constraint failed", insertEvidenceSQL, []any{leadID, "Open on Sundays.", "price"}},
		{"quote twice", "UNIQUE constraint failed", insertEvidenceSQL, []any{leadID, "We fit crowns in a day.", "who"}},
		{"quote for no lead", "FOREIGN KEY constraint failed", insertEvidenceSQL, []any{999, "Open on Sundays.", "need"}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) { execFails(t, db, c.want, c.query, c.args...) })
	}

	// Every status but approved may repeat.
	accepted := []struct {
		query string
		args  []any
	}{
		{insertStrategySQL, []any{2, "proposed", "owner"}},
		{insertStrategySQL, []any{3, "writing", "dictated"}},
		{insertStrategySQL, []any{4, "superseded", "bot"}},
		{insertStrategySQL, []any{5, "superseded", "bot"}},
		{insertStrategySQL, []any{6, "discarded", "bot"}},
		{insertStrategySQL, []any{7, "failed", "bot"}},
		{`UPDATE strategies SET based_on = ? WHERE version = 2`, []any{strategyID}},
		{`UPDATE campaigns SET strategy_id = ? WHERE id = ?`, []any{strategyID, campaignID}},
		{insertEvidenceSQL, []any{leadID, "Open on Sundays.", "who"}},
		{insertEvidenceSQL, []any{leadID, "Free parking for patients.", "need"}},
	}
	for _, c := range accepted {
		mustExec(t, db, c.query, c.args...)
	}
}
