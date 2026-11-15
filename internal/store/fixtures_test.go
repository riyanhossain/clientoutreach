package store_test

import (
	"database/sql"
	"testing"
)

// One valid insert per table. Every NOT NULL column is given, so when a test
// expects a statement to fail, the failure comes from the constraint under
// test and not from a missing value.
const (
	insertSettingSQL = `INSERT INTO settings (key, value_json, updated_at) VALUES (?, 'true', 0)`

	insertCountrySQL = `INSERT INTO countries (code, name, tier, email_mode, note)
		VALUES (?, 'United States', 1, 'on', '')`

	insertLeadSQL = `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage,
			score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'found', '', 'osm', ?, 0, 0)`

	insertIdentitySQL = `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
		VALUES (?, 'email', 'email', 'Info@Example.com', 'info@example.com', 1)`

	insertCampaignSQL = `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
			countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'osm', '{}', 'email', '["US"]', 20, 50, 'draft', 0)`

	insertVariantSQL = `INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'A', 'Lead with the slow site', 1)`

	insertEnrollmentSQL = `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason,
			created_at, updated_at)
		VALUES (?, ?, ?, 'drafting', '', 0, 0)`

	insertMessageSQL = `INSERT INTO messages (lead_id, channel, direction, to_addr, from_addr, subject, body,
			status, external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
		VALUES (?, 'email', 'out', 'info@example.com', 'hello@example.com', 'Hello', 'Hi there',
			'draft', '', '', '', 0, '', '', 0)`

	insertApprovalItemSQL = `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
		VALUES ('sequence', ?, 0, 'pending', '', 0)`

	insertJobSQL = `INSERT INTO jobs (kind, payload_json, status, run_at, attempts, max_attempts, last_error,
			dedupe_key, created_at)
		VALUES ('system.heartbeat', '{}', 'queued', 0, 0, 5, '', ?, 0)`

	insertLLMCallSQL = `INSERT INTO llm_calls (at, task, model, prompt_id, prompt_version, input_tokens,
			output_tokens, cost_micros, duration_ms, status, error)
		VALUES (0, 'score', 'example/model', '', 0, 0, 0, 0, 0, 'ok', '')`

	// result is the first argument so the CHECK tests can vary it: actions
	// rows cannot be updated, only inserted.
	insertActionSQL = `INSERT INTO actions (result, at, type, channel, prompt_id, prompt_version, model,
			reason, duration_ms, cost_micros, detail_json)
		VALUES (?, 0, 'system.started', '', '', 0, '', '', 0, 0, '{}')`

	insertSuppressionSQL = `INSERT INTO suppressions (kind, value, reason, created_at)
		VALUES ('domain', ?, 'stop reply', 0)`

	insertLedgerSQL = `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, external_id,
			fail_reason)
		VALUES (?, 'email', 'first_contact', 'info@example.com', 0, '', '')`
)

// mustExec runs a statement that has to succeed and returns the new row's id.
func mustExec(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	res, err := db.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading last insert id: %v", err)
	}
	return id
}

// countRows returns the number of rows in table.
func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}
