package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// Valid inserts for the social publishing tables, in the style of
// fixtures_test.go.
const (
	insertPostSQL = `INSERT INTO posts (week_of, body, status, scheduled_at, missing_json, prompt_id,
			prompt_version, model, created_at)
		VALUES ('2026-11-30', 'We now fit crowns in a day.', ?, 0, '[]', 'post_batch', 1, 'example/model', 0)`

	insertPostTargetSQL = `INSERT INTO post_targets (post_id, network, status, external_id, url, error, updated_at)
		VALUES (?, ?, ?, '', '', '', 0)`

	insertPostLedgerSQL = `INSERT INTO send_ledger (post_target_id, channel, action, to_addr, intent_at, external_id,
			fail_reason)
		VALUES (?, 'bluesky', 'post', 'bluesky', 0, '', '')`
)

func TestMigrationAddsPostTables(t *testing.T) {
	db := storetest.New(t)

	columns := schemaColumns(t, db)
	for table, want := range map[string][]string{
		"posts": {"id", "week_of", "body", "original_body NULL", "status", "scheduled_at", "missing_json",
			"prompt_id", "prompt_version", "model", "created_at", "decided_at NULL"},
		"post_targets": {"id", "post_id", "network", "status", "external_id", "url", "error",
			"published_at NULL", "updated_at"},
		"send_ledger": {"id", "message_id NULL", "channel", "action", "to_addr", "intent_at", "confirmed_at NULL",
			"failed_at NULL", "external_id", "fail_reason", "mailbox_id NULL", "post_target_id NULL"},
	} {
		var got []string
		for _, c := range columns[table] {
			if c.nullable {
				got = append(got, c.name+" NULL")
			} else {
				got = append(got, c.name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s columns:\n got %v\nwant %v", table, got, want)
		}
	}

	// Primary keys are left out: their indexes come with the PRIMARY KEY.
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
		indexes, foreignKeys []string // sorted
	}{
		{"posts", []string{"status,scheduled_at", "week_of"}, nil},
		{"post_targets", []string{"UNIQUE post_id,network"}, []string{"post_id -> posts.id"}},
		{"send_ledger", []string{"UNIQUE message_id", "UNIQUE post_target_id", "mailbox_id,intent_at"},
			[]string{"mailbox_id -> mailboxes.id", "message_id -> messages.id", "post_target_id -> post_targets.id"}},
	} {
		if g, w := indexes[c.table], c.indexes; !slices.Equal(g, w) {
			t.Errorf("%s indexes:\n got %v\nwant %v", c.table, g, w)
		}
		if g, w := foreignKeys[c.table], c.foreignKeys; !slices.Equal(g, w) {
			t.Errorf("%s foreign keys:\n got %v\nwant %v", c.table, g, w)
		}
	}

	postID := mustExec(t, db, insertPostSQL, "draft")
	refused := []struct {
		name, want, query string
		args              []any
	}{
		{"unknown post status", "CHECK constraint failed", insertPostSQL, []any{"scheduled"}},
		{"unknown target status", "CHECK constraint failed", insertPostTargetSQL, []any{postID, "bluesky", "sent"}},
		{"target of no post", "FOREIGN KEY constraint failed", insertPostTargetSQL, []any{999, "bluesky", "waiting"}},
		{"ledger row for no target", "FOREIGN KEY constraint failed", insertPostLedgerSQL, []any{999}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) { execFails(t, db, c.want, c.query, c.args...) })
	}

	for _, status := range []string{"approved", "rejected", "cancelled"} {
		mustExec(t, db, insertPostSQL, status)
	}
	for _, status := range []string{"waiting", "handed_over", "published", "failed", "cancelled"} {
		mustExec(t, db, insertPostTargetSQL, mustExec(t, db, insertPostSQL, "approved"), "bluesky", status)
	}
}

// versionThreeDatabase writes the schema at path exactly as R4 left it:
// migrations 0001 to 0003 and nothing after.
func versionThreeDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := versionOneDatabase(t, path)
	for i, name := range []string{"0002_sending_pool.sql", "0003_strategy_evidence.sql"} {
		body, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatalf("reading migration %s: %v", name, err)
		}
		mustExec(t, db, string(body))
		mustExec(t, db, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, 0)`, i+2)
	}
	return db
}

// ledgerRows returns every send_ledger row with every column R4 left it,
// in id order.
func ledgerRows(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT json_array(id, message_id, channel, action, to_addr, intent_at, confirmed_at, failed_at,
			external_id, fail_reason, mailbox_id)
		FROM send_ledger ORDER BY id`)
	if err != nil {
		t.Fatalf("reading send_ledger: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatalf("scanning send_ledger: %v", err)
		}
		got = append(got, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading send_ledger: %v", err)
	}
	return got
}

func TestSendLedgerRebuildKeepsEveryRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outreach.db")
	old := versionThreeDatabase(t, path)
	leadID := mustExec(t, old, insertLeadSQL, "node/1")
	mailboxID := mustExec(t, old, insertMailboxSQL, "gmail", "outreach@example.com", 20, "ok")
	for _, r := range []struct {
		confirmedAt, failedAt  any
		externalID, failReason string
	}{
		{1_700_000_002_000, nil, "<1@example.com>", ""},
		{nil, 1_700_000_003_000, "", "550 mailbox unavailable"},
		{nil, nil, "", ""}, // open: the outcome is unknown
	} {
		mustExec(t, old, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at,
				failed_at, external_id, fail_reason, mailbox_id)
			VALUES (?, 'email', 'first_contact', 'info@example.com', 1700000001000, ?, ?, ?, ?, ?)`,
			mustExec(t, old, insertMessageSQL, leadID), r.confirmedAt, r.failedAt, r.externalID, r.failReason, mailboxID)
	}
	before := ledgerRows(t, old)
	if err := old.Close(); err != nil {
		t.Fatalf("closing the version 3 database: %v", err)
	}

	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if after := ledgerRows(t, db); len(before) != 3 || !slices.Equal(after, before) {
		t.Errorf("send_ledger rows:\n got %v\nwant %v", after, before)
	}
	var withTarget int
	var index string
	if err := db.QueryRowContext(t.Context(), `SELECT
		(SELECT COUNT(*) FROM send_ledger WHERE post_target_id IS NOT NULL),
		(SELECT tbl_name FROM sqlite_schema WHERE type = 'index' AND name = 'send_ledger_mailbox_id_intent_at')
			|| ' ' || (SELECT group_concat(name, ',' ORDER BY seqno) FROM pragma_index_info('send_ledger_mailbox_id_intent_at'))`).
		Scan(&withTarget, &index); err != nil {
		t.Fatalf("reading the rebuilt send_ledger: %v", err)
	}
	if withTarget != 0 {
		t.Errorf("%d old rows name a post target, want none", withTarget)
	}
	if index != "send_ledger mailbox_id,intent_at" {
		t.Errorf("index send_ledger_mailbox_id_intent_at = %q, want on send_ledger (mailbox_id,intent_at)", index)
	}
}

func TestLedgerRowNamesExactlyOneOfMessageOrPostTarget(t *testing.T) {
	db := storetest.New(t)
	messageID := mustExec(t, db, insertMessageSQL, mustExec(t, db, insertLeadSQL, "node/1"))
	targetID := mustExec(t, db, insertPostTargetSQL, mustExec(t, db, insertPostSQL, "approved"), "bluesky", "waiting")
	const insert = `INSERT INTO send_ledger (message_id, post_target_id, channel, action, to_addr, intent_at,
			external_id, fail_reason)
		VALUES (?, ?, 'email', 'first_contact', 'info@example.com', 0, '', '')`

	execFails(t, db, "CHECK constraint failed", insert, nil, nil)
	execFails(t, db, "CHECK constraint failed", insert, messageID, targetID)
	mustExec(t, db, insert, messageID, nil)
	mustExec(t, db, insert, nil, targetID)
}

func TestPostTargetUniquePerPostAndNetwork(t *testing.T) {
	db := storetest.New(t)
	postID := mustExec(t, db, insertPostSQL, "approved")
	mustExec(t, db, insertPostTargetSQL, postID, "bluesky", "waiting")

	execFails(t, db, "UNIQUE constraint failed", insertPostTargetSQL, postID, "bluesky", "cancelled")
	mustExec(t, db, insertPostTargetSQL, postID, "mastodon", "waiting")
	mustExec(t, db, insertPostTargetSQL, mustExec(t, db, insertPostSQL, "approved"), "bluesky", "waiting")
}

func TestPostTargetHasOneLedgerRow(t *testing.T) {
	db := storetest.New(t)
	targetID := mustExec(t, db, insertPostTargetSQL, mustExec(t, db, insertPostSQL, "approved"), "bluesky", "waiting")
	mustExec(t, db, insertPostLedgerSQL, targetID)

	execFails(t, db, "UNIQUE constraint failed", insertPostLedgerSQL, targetID)
}
