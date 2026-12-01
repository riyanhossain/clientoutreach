package fleet_test

import (
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// architectureColumns is architecture-fleet §5, column for column and in
// order. A " NULL" suffix marks a nullable column; every other column is NOT
// NULL.
var architectureColumns = map[string][]string{
	"bots": {"slot", "slug", "name", "goal", "brief", "container", "port", "budget_micros", "created_at", "archived_at NULL",
		"env_slot NULL"}, // §16.8 adds env_slot (CO-111)
	"suppressions": {"id", "kind", "value", "reason", "slot", "created_at"},
	"contacts":     {"id", "kind", "value", "holder_slot", "first_at", "last_at", "replied"},
	"samples":      {"at", "container", "cpu_milli", "mem_bytes", "rx_bytes", "tx_bytes"},
	"events":       {"id", "at", "kind", "slot NULL", "detail_json"},

	// §13.4: one mail server across the fleet (CO-063).
	"server_sends":  {"server_ipv4", "day", "count"},
	"server_claims": {"slot", "message_id"},
	"server_pauses": {"id", "server_ipv4", "reason", "paused_at", "resumed_at NULL"},

	// §16.8: browser channels (CO-111).
	"environments": {"slot", "name", "container", "created_at", "archived_at NULL"},
	"accounts": {"env_slot", "network", "state", "stop_reason", "terms_accepted_at", "signed_in_at NULL", "live_at NULL",
		"stopped_at NULL", "updated_at"},
	"browser_acts": {"slot", "message_id", "env_slot", "network", "action", "day", "intent_at", "done_at NULL",
		"failed_at NULL", "external_id"},
	"browser_reads": {"env_slot", "network", "kind", "day", "count"},

	// Not in §5: the migration runner's own table, as in the instance database.
	"schema_migrations": {"version", "applied_at"},
}

// architectureIndexes is every index §5 asks for, as "table: [unique]
// [partial] (columns)". The slug is unique among active bots only, so an
// archived bot's name can be used again (PM decision on CO-033).
var architectureIndexes = []string{
	"accounts: unique (env_slot, network)",
	"bots: unique partial (slug)",
	"browser_acts: (env_slot, network, action, day)",
	"browser_acts: unique (slot, message_id)",
	"browser_reads: unique (env_slot, network, kind, day)",
	"contacts: unique (kind, value)",
	"environments: unique partial (name)",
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
		`INSERT INTO suppressions (kind, value, reason, slot, created_at) VALUES ('phone', '5550100', 'stop', 1, 1)`,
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

// fleetBeforeR6 returns the path of a fleet database migrated to 0002 only, as
// R5 left it, holding the rows seed inserts.
func fleetBeforeR6(t *testing.T, seed string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fleet.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening the R5 database: %v", err)
	}
	defer db.Close()
	stmts := []string{`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`}
	for v, name := range []string{"0001_init.sql", "0002_mail_server.sql"} {
		body, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		stmts = append(stmts, string(body), fmt.Sprintf(`INSERT INTO schema_migrations VALUES (%d, 0)`, v+1))
	}
	for _, q := range append(stmts, seed) {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("building the R5 database: %v", err)
		}
	}
	return path
}

// openStore opens the fleet store at path on clk, closed when the test ends.
func openStore(t *testing.T, path string, clk clock.Clock) *fleet.Store {
	t.Helper()
	s, err := fleet.Open(t.Context(), path, clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("closing the fleet store: %v", err)
		}
	})
	return s
}

// rows returns each row of q as one string.
func rows(t *testing.T, db *sql.DB, q string) []string {
	t.Helper()
	r, err := db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer r.Close()
	var got []string
	for r.Next() {
		var row string
		if err := r.Scan(&row); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		got = append(got, row)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return got
}

func TestMigrationAddsBrowserTables(t *testing.T) {
	path := fleetBeforeR6(t, `INSERT INTO bots (slot, slug, name, goal, brief, container, port, budget_micros, created_at)
		VALUES (1, 'bot-1-job', 'Job 1', 'book_calls', '', 'bot-1', 7801, 0, 1)`)

	s := openStore(t, path, clock.NewFake(start))

	if b := mustBot(t, s, 1); b.EnvSlot != 0 {
		t.Errorf("Bot(1).EnvSlot = %d after the migration, want 0: an R5 bot uses no environment", b.EnvSlot)
	}
	if got := rows(t, fleet.DB(s), `SELECT MAX(version) FROM schema_migrations`); !slices.Equal(got, []string{"3"}) {
		t.Errorf("schema version = %v, want 3", got)
	}
	for _, table := range []string{"environments", "accounts", "browser_acts", "browser_reads"} {
		if n := count(t, s, table); n != 0 {
			t.Errorf("%s holds %d rows after the migration, want 0", table, n)
		}
	}
	for _, q := range []string{
		`INSERT INTO environments (slot, name, container, created_at) VALUES (6, 'Sixth', 'browser-6', 1)`,
		`UPDATE bots SET env_slot = 6`,
		`INSERT INTO accounts (env_slot, network, state, stop_reason, terms_accepted_at, updated_at)
			VALUES (1, 'linkedin', 'banned', '', 1, 1)`,
		`INSERT INTO accounts (env_slot, network, state, stop_reason, terms_accepted_at, updated_at)
			VALUES (1, 'linkedin', 'stopped', 'tired', 1, 1)`,
	} {
		if _, err := fleet.DB(s).ExecContext(t.Context(), q); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("%s: err = %v, want a CHECK failure", q, err)
		}
	}
}

func TestRebuildKeepsEverySuppressionAndContact(t *testing.T) {
	path := fleetBeforeR6(t, `
		INSERT INTO suppressions (id, kind, value, reason, slot, created_at) VALUES
			(3, 'email', 'info@example.com', 'stop', 1, 10),
			(7, 'domain', 'example.org', 'bounce', 2, 20);
		INSERT INTO contacts (id, kind, value, holder_slot, first_at, last_at, replied) VALUES
			(4, 'email', 'owner@example.net', 2, 30, 40, 1),
			(9, 'domain', 'example.net', 2, 30, 40, 0);`)

	s := openStore(t, path, clock.NewFake(start))
	db := fleet.DB(s)

	wantSuppressions := []string{"3 email info@example.com stop 1 10", "7 domain example.org bounce 2 20"}
	if got := rows(t, db, `SELECT concat_ws(' ', id, kind, value, reason, slot, created_at)
		FROM suppressions ORDER BY id`); !slices.Equal(got, wantSuppressions) {
		t.Errorf("suppressions after the rebuild:\n got %v\nwant %v", got, wantSuppressions)
	}
	wantContacts := []string{"4 email owner@example.net 2 30 40 1", "9 domain example.net 2 30 40 0"}
	if got := rows(t, db, `SELECT concat_ws(' ', id, kind, value, holder_slot, first_at, last_at, replied)
		FROM contacts ORDER BY id`); !slices.Equal(got, wantContacts) {
		t.Errorf("contacts after the rebuild:\n got %v\nwant %v", got, wantContacts)
	}
	for _, q := range []string{`UPDATE suppressions SET reason = 'edited'`, `DELETE FROM suppressions WHERE id = 3`} {
		if _, err := db.ExecContext(t.Context(), q); err == nil || !strings.Contains(err.Error(), "suppressions are permanent") {
			t.Errorf("%s: err = %v, want it refused", q, err)
		}
	}
	// Email's check reads the rebuilt list as before.
	res, err := s.Check(t.Context(), fleetclient.CheckRequest{Slot: 2, To: "info@example.com"})
	if err != nil || res.Reason != "suppressed" {
		t.Errorf("Check(a suppressed address) = %+v, %v, want suppressed", res, err)
	}
}

func TestHandleIsAKindOfBothLists(t *testing.T) {
	s, _ := newStore(t)
	db := fleet.DB(s)

	for _, q := range []string{
		`INSERT INTO suppressions (kind, value, reason, slot, created_at) VALUES ('handle', 'in/example', 'stop', 1, 1)`,
		`INSERT INTO contacts (kind, value, holder_slot, first_at, last_at, replied) VALUES ('handle', 'in/example', 2, 1, 1, 0)`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Errorf("%s: %v, want a handle accepted", q, err)
		}
		if _, err := db.ExecContext(t.Context(), q); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Errorf("%s again: err = %v, want the handle unique", q, err)
		}
	}
}
