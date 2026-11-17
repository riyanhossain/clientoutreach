package fleet_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// architectureColumns is architecture-fleet §5, column for column and in
// order. A " NULL" suffix marks a nullable column; every other column is NOT
// NULL.
var architectureColumns = map[string][]string{
	"bots":         {"slot", "slug", "name", "goal", "brief", "container", "port", "budget_micros", "created_at", "archived_at NULL"},
	"suppressions": {"id", "kind", "value", "reason", "slot", "created_at"},
	"contacts":     {"id", "kind", "value", "holder_slot", "first_at", "last_at", "replied"},
	"samples":      {"at", "container", "cpu_milli", "mem_bytes", "rx_bytes", "tx_bytes"},
	"events":       {"id", "at", "kind", "slot NULL", "detail_json"},

	// §13.4: one mail server across the fleet (CO-063).
	"server_sends":  {"server_ipv4", "day", "count"},
	"server_claims": {"slot", "message_id"},
	"server_pauses": {"id", "server_ipv4", "reason", "paused_at", "resumed_at NULL"},

	// Not in §5: the migration runner's own table, as in the instance database.
	"schema_migrations": {"version", "applied_at"},
}

// architectureIndexes is every index §5 asks for, as "table: [unique]
// [partial] (columns)". The slug is unique among active bots only, so an
// archived bot's name can be used again (PM decision on CO-033).
var architectureIndexes = []string{
	"bots: unique partial (slug)",
	"contacts: unique (kind, value)",
	"samples: (container, at)",
	"server_claims: unique (slot, message_id)",
	"server_sends: unique (server_ipv4, day)",
	"suppressions: unique (kind, value)",
}

func TestFleetSchemaMatchesArchitecture(t *testing.T) {
	s, _ := newStore(t)
	db := fleet.DB(s)

	rows, err := db.QueryContext(t.Context(), `
		SELECT m.name, p.name, p."notnull" = 0 AND p.pk = 0, m.sql LIKE '%) STRICT'
		FROM sqlite_schema AS m, pragma_table_info(m.name) AS p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
		ORDER BY m.name, p.cid`)
	if err != nil {
		t.Fatalf("reading columns: %v", err)
	}
	got := map[string][]string{}
	for rows.Next() {
		var table, name string
		var nullable, strict bool
		if err := rows.Scan(&table, &name, &nullable, &strict); err != nil {
			t.Fatalf("scanning a column: %v", err)
		}
		if !strict {
			t.Errorf("table %s is not STRICT", table)
		}
		if nullable {
			name += " NULL"
		}
		got[table] = append(got[table], name)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("reading columns: %v", err)
	}
	if g, w := slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(architectureColumns)); !slices.Equal(g, w) {
		t.Fatalf("tables:\n got %v\nwant %v", g, w)
	}
	for table, want := range architectureColumns {
		if !slices.Equal(got[table], want) {
			t.Errorf("%s columns:\n got %v\nwant %v", table, got[table], want)
		}
	}

	rows, err = db.QueryContext(t.Context(), `
		SELECT m.name, l."unique", l.partial,
			(SELECT group_concat(i.name, ', ' ORDER BY i.seqno) FROM pragma_index_info(l.name) AS i)
		FROM sqlite_schema AS m, pragma_index_list(m.name) AS l
		WHERE m.type = 'table'`)
	if err != nil {
		t.Fatalf("reading indexes: %v", err)
	}
	var indexes []string
	for rows.Next() {
		var table, cols string
		var unique, partial bool
		if err := rows.Scan(&table, &unique, &partial, &cols); err != nil {
			t.Fatalf("scanning an index: %v", err)
		}
		var flags strings.Builder
		if unique {
			flags.WriteString("unique ")
		}
		if partial {
			flags.WriteString("partial ")
		}
		indexes = append(indexes, fmt.Sprintf("%s: %s(%s)", table, flags.String(), cols))
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("reading indexes: %v", err)
	}
	if slices.Sort(indexes); !slices.Equal(indexes, architectureIndexes) {
		t.Errorf("indexes:\n got %v\nwant %v", indexes, architectureIndexes)
	}
}

func TestSchemaRefusesSlotsAndKindsOutsideArchitecture(t *testing.T) {
	s, _ := newStore(t)
	db := fleet.DB(s)

	for _, q := range []string{
		`INSERT INTO bots (slot, slug, name, goal, brief, container, port, budget_micros, created_at)
			VALUES (6, 'sixth', 'Sixth', 'book_calls', '', 'bot-6', 7806, 0, 1)`,
		`INSERT INTO suppressions (kind, value, reason, slot, created_at) VALUES ('handle', 'example', 'stop', 1, 1)`,
		`INSERT INTO contacts (kind, value, holder_slot, first_at, last_at, replied) VALUES ('lead', '7', 1, 1, 1, 0)`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("%s: err = %v, want a CHECK failure", q, err)
		}
	}
}

func TestSuppressionsCannotBeChangedOrDeleted(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Suppress(t.Context(), fleetclient.Suppression{Slot: 1, Kind: "email", Value: "info@example.com", Reason: "stop"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	db := fleet.DB(s)

	for _, q := range []string{
		`UPDATE suppressions SET value = 'other@example.com'`,
		`UPDATE suppressions SET reason = 'edited'`,
		`DELETE FROM suppressions WHERE kind = 'email'`,
		`DELETE FROM suppressions`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err == nil || !strings.Contains(err.Error(), "suppressions are permanent") {
			t.Errorf("%s: err = %v, want it refused", q, err)
		}
	}

	var value, reason string
	if err := db.QueryRowContext(t.Context(), `SELECT value, reason FROM suppressions`).Scan(&value, &reason); err != nil {
		t.Fatalf("reading the suppression back: %v", err)
	}
	if value != "info@example.com" || reason != "stop" {
		t.Errorf("suppression = %q, %q after refused changes, want it unchanged", value, reason)
	}
}
