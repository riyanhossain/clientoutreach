package store_test

import (
	"database/sql"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// architectureColumns is architecture §4, column for column and in order. A
// " NULL" suffix marks a nullable column, as §4 does; every other column is
// NOT NULL.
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
	"campaigns":         {"id", "name", "segment", "source", "source_config_json", "channel", "countries_json", "daily_cap", "min_score", "status", "created_at"},
	"campaign_steps":    {"id", "campaign_id", "step_no", "offset_days", "brief"},
	"variants":          {"id", "campaign_id", "name", "brief", "active"},
	"enrollments":       {"id", "lead_id", "campaign_id", "variant_id", "status", "stop_reason", "created_at", "updated_at"},
	"messages":          {"id", "lead_id", "enrollment_id NULL", "channel", "direction", "step_no NULL", "to_addr", "from_addr", "subject", "body", "original_body NULL", "status", "scheduled_at NULL", "sent_at NULL", "external_id", "in_reply_to", "prompt_id", "prompt_version", "model", "classification", "created_at"},
	"approval_items":    {"id", "kind", "enrollment_id NULL", "lead_id", "urgent", "status", "reject_reason", "snoozed_until NULL", "created_at", "decided_at NULL"},
	"approval_messages": {"item_id", "message_id"},
	"suppressions":      {"id", "kind", "value", "reason", "lead_id NULL", "source_message_id NULL", "created_at"},
	"send_ledger":       {"id", "message_id", "channel", "action", "to_addr", "intent_at", "confirmed_at NULL", "failed_at NULL", "external_id", "fail_reason"},
	"channel_state":     {"channel", "status", "reason", "last_success_at NULL", "last_error", "updated_at"},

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
		"messages":          {"lead_id -> leads.id"},
		"approval_items":    {"lead_id -> leads.id"},
		"approval_messages": {"item_id -> approval_items.id", "message_id -> messages.id"},
		"send_ledger":       {"message_id -> messages.id"},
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
		"send_ledger":     {"UNIQUE message_id"},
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
