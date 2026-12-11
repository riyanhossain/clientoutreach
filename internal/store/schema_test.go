package store_test

import (
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// architectureColumns is architecture §4 and architecture-fleet §13.1,
// §14.1, §15.2, §16.8 and §17.3, column for column and in order. A " NULL" suffix marks a nullable column, as §4
// does; every other column is NOT NULL.
var architectureColumns = map[string][]string{
	"settings":          {"key", "value_json", "updated_at"},
	"countries":         {"code", "name", "tier", "email_mode", "verified_at NULL", "note"},
	"uptime_spans":      {"id", "started_at", "last_seen_at"},
	"actions":           {"id", "at", "type", "channel", "campaign_id NULL", "lead_id NULL", "variant_id NULL", "prompt_id", "prompt_version", "model", "result", "reason", "duration_ms", "cost_micros", "detail_json"},
	"jobs":              {"id", "kind", "payload_json", "status", "run_at", "attempts", "max_attempts", "last_error", "locked_at NULL", "dedupe_key NULL", "created_at", "finished_at NULL"},
	"schedules":         {"name", "kind", "every_ms", "next_run_at", "last_run_at NULL"},
	"llm_calls":         {"id", "at", "task", "model", "prompt_id", "prompt_version", "input_tokens", "output_tokens", "cost_micros", "duration_ms", "lead_id NULL", "status", "error"},
	"alerts":            {"id", "at", "kind", "title", "body", "lead_id NULL", "read_at NULL"},
	"leads":             {"id", "kind", "name", "website", "domain", "country", "city", "segment", "stage", "score NULL", "score_reason", "source", "source_ref", "created_at", "updated_at"},
	"lead_identities":   {"id", "lead_id", "channel", "kind", "value", "normalized", "published"},
	"site_checks":       {"id", "lead_id", "checked_at", "final_url", "status", "load_ms", "findings_json", "emails_json"},
	"campaigns":         {"id", "name", "segment", "source", "source_config_json", "channel", "countries_json", "daily_cap", "min_score", "status", "created_at", "trust", "trust_since_at NULL", "strategy_id NULL"},
	"campaign_steps":    {"id", "campaign_id", "step_no", "offset_days", "brief"},
	"variants":          {"id", "campaign_id", "name", "brief", "active"},
	"enrollments":       {"id", "lead_id", "campaign_id", "variant_id", "status", "stop_reason", "created_at", "updated_at"},
	"messages":          {"id", "lead_id", "enrollment_id NULL", "channel", "direction", "step_no NULL", "to_addr", "from_addr", "subject", "body", "original_body NULL", "status", "scheduled_at NULL", "sent_at NULL", "external_id", "in_reply_to", "prompt_id", "prompt_version", "model", "classification", "created_at", "mailbox_id NULL", "action", "built_on"}, // migration 0007 gives messages its built_on
	"approval_items":    {"id", "kind", "enrollment_id NULL", "lead_id", "urgent", "status", "reject_reason", "snoozed_until NULL", "created_at", "decided_at NULL"},
	"approval_messages": {"item_id", "message_id"},
	"suppressions":      {"id", "kind", "value", "reason", "lead_id NULL", "source_message_id NULL", "created_at"},
	"send_ledger":       {"id", "message_id NULL", "channel", "action", "to_addr", "intent_at", "confirmed_at NULL", "failed_at NULL", "external_id", "fail_reason", "mailbox_id NULL", "post_target_id NULL"},
	"channel_state":     {"channel", "status", "reason", "last_success_at NULL", "last_error", "updated_at"},

	// architecture-fleet §13.1, migration 0002. Columns it adds to the tables
	// above come last in their lists, since ALTER TABLE appends.
	"mailboxes":      {"id", "way", "address", "login", "imap_addr", "smtp_addr", "domain", "cap_per_day", "status", "pause_reason", "paused_at NULL", "resumed_at NULL", "ramp_started_at NULL", "inbox_cursor_at NULL", "created_at"},
	"mailbox_events": {"id", "mailbox_id", "kind", "message_id", "names_server", "at"},
	"mail_domains":   {"domain", "dkim_selector", "checked_at NULL", "dns_ok", "result_json", "test_sent_at NULL", "test_passed_at NULL"},

	// architecture-fleet §14.1, migration 0003.
	"strategies": {"id", "version", "status", "origin", "based_on NULL", "dictated_text", "sections_json", "missing_json", "fail_reason", "created_at", "decided_at NULL"},
	"evidence":   {"id", "lead_id", "quote", "page_url", "bears_on", "found_at"},

	// architecture-fleet §15.2, migration 0004, which also rebuilds send_ledger.
	"posts":        {"id", "week_of", "body", "original_body NULL", "status", "scheduled_at", "missing_json", "prompt_id", "prompt_version", "model", "created_at", "decided_at NULL"},
	"post_targets": {"id", "post_id", "network", "status", "external_id", "url", "error", "published_at NULL", "updated_at"},

	// architecture-fleet §16.8, migration 0005, which also gives messages its action.
	"signals": {"id", "lead_id", "campaign_id NULL", "channel", "kind", "url", "text", "external_id", "at", "drafted_at NULL", "created_at"},

	// architecture-fleet §17.3, migration 0006.
	"experiments": {"id", "campaign_id", "variant_ids_json", "started_at", "ended_at NULL", "end_reason"},
	"reviews":     {"id", "week_at", "body_json", "created_at"},
	"suggestions": {"id", "review_id NULL", "kind", "campaign_id", "variant_id NULL", "step_no NULL", "new_name", "new_brief", "before_json", "evidence_json", "status", "created_at", "decided_at NULL"},

	// architecture-r9 §10, migration 0008.
	"recipient_domains": {"domain", "receives_mail", "checked_at"},

	// architecture-r9 §10, migration 0009.
	"verifications": {"id", "lead_id", "verdict", "decided_by", "reason", "signals_json", "sources_json", "model", "checked_at"},
	"web_searches":  {"query", "results_json", "searched_at"},

	// Not in §4: the migration runner's own table, from the CO-002 task spec.
	"schema_migrations": {"version", "applied_at"},
}

type column struct {
	name, typ string
	nullable  bool
}

// schemaColumns reads every table's columns, in declaration order.
func schemaColumns(t *testing.T, db *sql.DB) map[string][]column {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT m.name, p.name, p.type, p."notnull" = 0 AND p.pk = 0
		FROM sqlite_schema AS m, pragma_table_info(m.name) AS p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, p.cid`)
	if err != nil {
		t.Fatalf("reading columns: %v", err)
	}
	defer rows.Close()
	got := map[string][]column{}
	for rows.Next() {
		var table string
		var c column
		if err := rows.Scan(&table, &c.name, &c.typ, &c.nullable); err != nil {
			t.Fatalf("scanning column: %v", err)
		}
		got[table] = append(got[table], c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading columns: %v", err)
	}
	return got
}

func TestSchemaMatchesArchitecture(t *testing.T) {
	got := schemaColumns(t, storetest.New(t))

	if g, w := slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(architectureColumns)); !slices.Equal(g, w) {
		t.Fatalf("tables:\n got %v\nwant %v", g, w)
	}
	for table, want := range architectureColumns {
		var names []string
		for _, c := range got[table] {
			if c.nullable {
				names = append(names, c.name+" NULL")
			} else {
				names = append(names, c.name)
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s columns:\n got %v\nwant %v", table, names, want)
		}
	}
}

func TestColumnTypesFollowConventions(t *testing.T) {
	db := storetest.New(t)

	for table, cols := range schemaColumns(t, db) {
		for _, c := range cols {
			want := ""
			switch {
			case c.name == "id", strings.HasSuffix(c.name, "_at"), strings.HasSuffix(c.name, "_ms"),
				strings.HasSuffix(c.name, "_micros"), c.name == "snoozed_until":
				want = "INTEGER"
			case strings.HasSuffix(c.name, "_json"):
				want = "TEXT"
			}
			if want != "" && c.typ != want {
				t.Errorf("%s.%s is %s, want %s", table, c.name, c.typ, want)
			}
		}
	}

	// Declared types are only affinities unless the table is STRICT.
	rows, err := db.QueryContext(t.Context(),
		`SELECT name FROM pragma_table_list WHERE schema = 'main' AND type = 'table' AND NOT strict AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("listing tables: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scanning table name: %v", err)
		}
		t.Errorf("table %s is not STRICT", name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing tables: %v", err)
	}
}

func TestForeignKeysMatchArchitecture(t *testing.T) {
	want := map[string][]string{
		"lead_identities":   {"lead_id -> leads.id"},
		"site_checks":       {"lead_id -> leads.id"},
		"campaign_steps":    {"campaign_id -> campaigns.id"},
		"variants":          {"campaign_id -> campaigns.id"},
		"enrollments":       {"campaign_id -> campaigns.id", "lead_id -> leads.id", "variant_id -> variants.id"},
		"messages":          {"lead_id -> leads.id", "mailbox_id -> mailboxes.id"},
		"approval_items":    {"lead_id -> leads.id"},
		"approval_messages": {"item_id -> approval_items.id", "message_id -> messages.id"},
		"send_ledger":       {"mailbox_id -> mailboxes.id", "message_id -> messages.id", "post_target_id -> post_targets.id"},
		"mailbox_events":    {"mailbox_id -> mailboxes.id", "message_id -> messages.id"},
		"campaigns":         {"strategy_id -> strategies.id"},
		"strategies":        {"based_on -> strategies.id"},
		"evidence":          {"lead_id -> leads.id"},
		"post_targets":      {"post_id -> posts.id"},
		"signals":           {"lead_id -> leads.id"},
		"experiments":       {"campaign_id -> campaigns.id"},
		"suggestions":       {"campaign_id -> campaigns.id", "review_id -> reviews.id", "variant_id -> variants.id"},
		"verifications":     {"lead_id -> leads.id"},
	}
	got := schemaList(t, storetest.New(t), `
		SELECT m.name, f."from" || ' -> ' || f."table" || '.' || f."to"
		FROM sqlite_schema AS m, pragma_foreign_key_list(m.name) AS f
		WHERE m.type = 'table'`)

	for _, table := range slices.Sorted(maps.Keys(architectureColumns)) {
		if g, w := got[table], want[table]; !slices.Equal(g, w) {
			t.Errorf("%s foreign keys:\n got %v\nwant %v", table, g, w)
		}
	}
}

func TestIndexesMatchArchitecture(t *testing.T) {
	want := map[string][]string{
		"actions":         {"at", "lead_id,at", "type,at"},
		"jobs":            {"UNIQUE dedupe_key", "status,run_at"},
		"leads":           {"UNIQUE source,source_ref", "domain", "stage"},
		"lead_identities": {"UNIQUE channel,normalized"},
		"campaigns":       {"UNIQUE name"},
		"campaign_steps":  {"UNIQUE campaign_id,step_no"},
		"variants":        {"UNIQUE campaign_id,name"},
		"enrollments":     {"UNIQUE lead_id,campaign_id"},
		"messages":        {"external_id", "status,scheduled_at"},
		"suppressions":    {"UNIQUE kind,value"},
		"send_ledger":     {"UNIQUE message_id", "UNIQUE post_target_id", "mailbox_id,intent_at"},
		"mailboxes":       {"UNIQUE address"},
		"mailbox_events":  {"UNIQUE kind,message_id"},
		"strategies":      {"UNIQUE status", "UNIQUE version"}, // status: partial, approved rows only
		"evidence":        {"UNIQUE lead_id,page_url,quote"},
		"posts":           {"status,scheduled_at", "week_of"},
		"post_targets":    {"UNIQUE post_id,network"},
		"signals":         {"UNIQUE channel,kind,external_id", "drafted_at", "lead_id,channel"},
		"experiments":     {"UNIQUE campaign_id"}, // partial, running rows only
		"reviews":         {"UNIQUE week_at"},
		"suggestions":     {"UNIQUE kind,campaign_id"}, // partial, open rows only; the COALESCE parts are unnamed
		"verifications":   {"lead_id,checked_at"},
	}
	// Primary keys are left out: their indexes come with the PRIMARY KEY.
	got := schemaList(t, storetest.New(t), `
		SELECT m.name, iif(l."unique", 'UNIQUE ', '') || group_concat(i.name, ',' ORDER BY i.seqno)
		FROM sqlite_schema AS m, pragma_index_list(m.name) AS l, pragma_index_info(l.name) AS i
		WHERE m.type = 'table' AND l.origin != 'pk'
		GROUP BY m.name, l.name`)

	for _, table := range slices.Sorted(maps.Keys(architectureColumns)) {
		if g, w := got[table], want[table]; !slices.Equal(g, w) {
			t.Errorf("%s indexes:\n got %v\nwant %v", table, g, w)
		}
	}
}

// schemaList runs a query returning (table, description) rows and groups the
// descriptions by table, sorted.
func schemaList(t *testing.T, db *sql.DB, query string) map[string][]string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatalf("reading schema: %v", err)
	}
	defer rows.Close()
	got := map[string][]string{}
	for rows.Next() {
		var table, desc string
		if err := rows.Scan(&table, &desc); err != nil {
			t.Fatalf("scanning schema row: %v", err)
		}
		got[table] = append(got[table], desc)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading schema: %v", err)
	}
	for _, descs := range got {
		slices.Sort(descs)
	}
	return got
}

// Valid inserts for the migration 0002 tables, in the style of fixtures_test.go.
const (
	insertMailboxSQL = `INSERT INTO mailboxes (way, address, login, imap_addr, smtp_addr, domain, cap_per_day,
			status, pause_reason, created_at)
		VALUES (?, ?, 'outreach@example.com', 'imap.example.com:993', 'smtp.example.com:587', 'example.com',
			?, ?, '', 0)`

	insertMailboxEventSQL = `INSERT INTO mailbox_events (mailbox_id, kind, message_id, names_server, at)
		VALUES (?, ?, ?, 0, 0)`
)

// versionOneDatabase writes the schema at path exactly as version 1 left it:
// migration 0001 and nothing after.
func versionOneDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	init, err := os.ReadFile(filepath.Join("migrations", "0001_init.sql"))
	if err != nil {
		t.Fatalf("reading migration 0001: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening the file directly: %v", err)
	}
	mustExec(t, db, string(init))
	mustExec(t, db, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`)
	mustExec(t, db, `INSERT INTO schema_migrations (version, applied_at) VALUES (1, 0)`)
	return db
}

func TestMigration0002AddsPoolTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")
	v1 := versionOneDatabase(t, path)
	leadID := mustExec(t, v1, insertLeadSQL, "node/1")
	mustExec(t, v1, insertCampaignSQL, "Dentists")
	mustExec(t, v1, insertLedgerSQL, mustExec(t, v1, insertMessageSQL, leadID))
	if err := v1.Close(); err != nil {
		t.Fatalf("closing the version 1 database: %v", err)
	}

	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var versions string
	if err := db.QueryRowContext(t.Context(),
		`SELECT group_concat(version, ' ' ORDER BY version) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatalf("reading schema_migrations: %v", err)
	}
	if !strings.HasPrefix(versions, "1 2") {
		t.Errorf("applied migrations = %q, want them to start \"1 2\"", versions)
	}
	for table, want := range map[string]int{"mailboxes": 0, "mailbox_events": 0, "mail_domains": 0,
		"leads": 1, "campaigns": 1, "messages": 1, "send_ledger": 1} {
		if n := countRows(t, db, table); n != want {
			t.Errorf("%s has %d rows, want %d", table, n, want)
		}
	}

	var messageMailbox, ledgerMailbox, trustSince sql.NullInt64
	var trust string
	if err := db.QueryRowContext(t.Context(), `SELECT (SELECT mailbox_id FROM messages),
		(SELECT mailbox_id FROM send_ledger), trust, trust_since_at FROM campaigns`).
		Scan(&messageMailbox, &ledgerMailbox, &trust, &trustSince); err != nil {
		t.Fatalf("reading the upgraded rows: %v", err)
	}
	if messageMailbox.Valid || ledgerMailbox.Valid {
		t.Errorf("old rows have mailbox %v and %v before pool.Adopt, want NULL", messageMailbox, ledgerMailbox)
	}
	if trust != "review_all" || trustSince.Valid {
		t.Errorf("old campaign trust = %q since %v, want review_all since NULL", trust, trustSince)
	}
}

func TestPoolTablesEnforceTheirConstraints(t *testing.T) {
	db := storetest.New(t)
	messageID := mustExec(t, db, insertMessageSQL, mustExec(t, db, insertLeadSQL, "node/1"))
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	mailboxID := mustExec(t, db, insertMailboxSQL, "gmail", "outreach@example.com", 20, "ok")
	eventID := mustExec(t, db, insertMailboxEventSQL, mailboxID, "bounce", messageID)

	refused := []struct {
		name, want, query string
		args              []any
	}{
		{"unknown way", "CHECK constraint failed", insertMailboxSQL, []any{"pigeon", "a@example.com", 20, "ok"}},
		{"unknown status", "CHECK constraint failed", insertMailboxSQL, []any{"gmail", "b@example.com", 20, "lost"}},
		{"cap of 0", "CHECK constraint failed", insertMailboxSQL, []any{"gmail", "c@example.com", 0, "ok"}},
		{"cap of 51", "CHECK constraint failed", insertMailboxSQL, []any{"gmail", "c@example.com", 51, "ok"}},
		{"address twice", "UNIQUE constraint failed", insertMailboxSQL, []any{"other", "outreach@example.com", 20, "ok"}},
		{"unknown event kind", "CHECK constraint failed", insertMailboxEventSQL, []any{mailboxID, "complaint", messageID}},
		{"event twice", "UNIQUE constraint failed", insertMailboxEventSQL, []any{mailboxID, "bounce", messageID}},
		{"event for no mailbox", "FOREIGN KEY constraint failed", insertMailboxEventSQL, []any{999, "stop", messageID}},
		{"event edited", "mailbox_events is append-only", `UPDATE mailbox_events SET names_server = 1 WHERE id = ?`, []any{eventID}},
		{"event deleted", "mailbox_events is append-only", `DELETE FROM mailbox_events WHERE id = ?`, []any{eventID}},
		{"message from no mailbox", "FOREIGN KEY constraint failed", `UPDATE messages SET mailbox_id = 999 WHERE id = ?`, []any{messageID}},
		{"unknown trust", "CHECK constraint failed", `UPDATE campaigns SET trust = 'blind' WHERE id = ?`, []any{campaignID}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) { execFails(t, db, c.want, c.query, c.args...) })
	}

	accepted := []struct {
		query string
		args  []any
	}{
		{insertMailboxSQL, []any{"other", "d@example.com", 1, "paused"}},
		{insertMailboxSQL, []any{"own_server", "e@example.com", 50, "removed"}},
		{insertMailboxEventSQL, []any{mailboxID, "stop", messageID}},
		{insertMailboxEventSQL, []any{mailboxID, "refusal", messageID}},
		{`UPDATE campaigns SET trust = 'trusted' WHERE id = ?`, []any{campaignID}},
		{`UPDATE messages SET mailbox_id = ? WHERE id = ?`, []any{mailboxID, messageID}},
	}
	for _, c := range accepted {
		mustExec(t, db, c.query, c.args...)
	}
}

// insertSignalSQL is a valid signals row, in the style of fixtures_test.go.
const insertSignalSQL = `INSERT INTO signals (lead_id, channel, kind, url, text, external_id, at, created_at)
	VALUES (?, 'linkedin', ?, 'https://example.com/posts/1', 'Who builds booking pages?', ?, 0, 0)`

func TestMigrationAddsSignalsAndMessageAction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")
	old := versionOneDatabase(t, path)
	leadID := mustExec(t, old, insertLeadSQL, "node/1")
	mustExec(t, old, insertMessageSQL, leadID)
	if err := old.Close(); err != nil {
		t.Fatalf("closing the old database: %v", err)
	}
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var action string
	if err := db.QueryRowContext(t.Context(), `SELECT action FROM messages`).Scan(&action); err != nil {
		t.Fatalf("reading the old message: %v", err)
	}
	if n := countRows(t, db, "signals"); action != "" || n != 0 {
		t.Errorf("old message's action = %q and signals has %d rows, want empty and none", action, n)
	}

	for _, kind := range []string{"intent_post", "comment_reply", "connection_accepted", "message"} {
		mustExec(t, db, insertSignalSQL, leadID, kind, "urn:1")
	}
	execFails(t, db, "CHECK constraint failed", insertSignalSQL, leadID, "like", "urn:2")
	execFails(t, db, "UNIQUE constraint failed", insertSignalSQL, leadID, "message", "urn:1")
	execFails(t, db, "FOREIGN KEY constraint failed", insertSignalSQL, 999, "message", "urn:3")
}

func TestVerificationsAreAppendOnlyAndChecked(t *testing.T) {
	db := storetest.New(t)
	insert := `INSERT INTO verifications (lead_id, verdict, decided_by, reason, signals_json, sources_json, model, checked_at)
		VALUES (?, ?, ?, '', '{}', '[]', '', 0)`
	id := mustExec(t, db, insert, mustExec(t, db, insertLeadSQL, "node/1"), "verified", "agent")

	execFails(t, db, "CHECK constraint failed", insert, 1, "maybe", "agent")
	execFails(t, db, "CHECK constraint failed", insert, 1, "unsure", "model")
	execFails(t, db, "FOREIGN KEY constraint failed", insert, 999, "reject", "owner")
	execFails(t, db, "verifications is append-only", `UPDATE verifications SET verdict = 'reject' WHERE id = ?`, id)
	execFails(t, db, "verifications is append-only", `DELETE FROM verifications WHERE id = ?`, id)
}
