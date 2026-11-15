package store_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// execFails runs query and fails the test unless it returns an error
// containing want.
func execFails(t *testing.T, db *sql.DB, want, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: err = %v, want one containing %q", query, err, want)
	}
}

func TestActionsAreAppendOnly(t *testing.T) {
	db := storetest.New(t)
	id := mustExec(t, db, insertActionSQL, "success")

	execFails(t, db, "actions is append-only", `UPDATE actions SET reason = 'edited' WHERE id = ?`, id)
	execFails(t, db, "actions is append-only", `DELETE FROM actions WHERE id = ?`, id)
	execFails(t, db, "actions is append-only", `DELETE FROM actions`)

	var reason string
	if err := db.QueryRowContext(t.Context(), `SELECT reason FROM actions WHERE id = ?`, id).Scan(&reason); err != nil {
		t.Fatalf("reading the action back: %v", err)
	}
	if reason != "" {
		t.Errorf("reason = %q after a refused UPDATE, want it unchanged", reason)
	}
}

func TestSuppressionsCannotBeDeleted(t *testing.T) {
	db := storetest.New(t)
	id := mustExec(t, db, insertSuppressionSQL, "example.com")

	execFails(t, db, "suppressions are permanent", `DELETE FROM suppressions WHERE id = ?`, id)
	execFails(t, db, "suppressions are permanent", `DELETE FROM suppressions`)

	if n := countRows(t, db, "suppressions"); n != 1 {
		t.Errorf("%d suppressions after refused deletes, want 1", n)
	}
}

func TestUniqueConstraints(t *testing.T) {
	db := storetest.New(t)
	leadID := mustExec(t, db, insertLeadSQL, "node/1")
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	variantID := mustExec(t, db, insertVariantSQL, campaignID)
	messageID := mustExec(t, db, insertMessageSQL, leadID)

	cases := []struct {
		name  string
		query string
		args  []any
	}{
		{"send_ledger.message_id", insertLedgerSQL, []any{messageID}},
		{"lead_identities(channel, normalized)", insertIdentitySQL, []any{leadID}},
		{"jobs.dedupe_key", insertJobSQL, []any{"heartbeat"}},
		{"leads(source, source_ref)", insertLeadSQL, []any{"node/2"}},
		{"enrollments(lead_id, campaign_id)", insertEnrollmentSQL, []any{leadID, campaignID, variantID}},
		{"suppressions(kind, value)", insertSuppressionSQL, []any{"example.org"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mustExec(t, db, c.query, c.args...)
			execFails(t, db, "UNIQUE constraint failed", c.query, c.args...)
		})
	}
}

func TestJobsWithoutDedupeKeyDoNotConflict(t *testing.T) {
	db := storetest.New(t)

	mustExec(t, db, insertJobSQL, nil)
	mustExec(t, db, insertJobSQL, nil)
}

func TestForeignKeysEnforced(t *testing.T) {
	db := storetest.New(t)

	execFails(t, db, "FOREIGN KEY constraint failed", insertIdentitySQL, 999)
}

// enumCase sets one enumerated column. query takes the value as its first
// argument, followed by args.
type enumCase struct {
	column string
	query  string
	args   []any
	values []string // every value architecture.md allows
}

// enumCases inserts one row into each table with an enumerated column and
// returns a case per column that sets it on that row.
func enumCases(t *testing.T, db *sql.DB) []enumCase {
	t.Helper()
	leadID := mustExec(t, db, insertLeadSQL, "node/1")
	campaignID := mustExec(t, db, insertCampaignSQL, "Dentists")
	variantID := mustExec(t, db, insertVariantSQL, campaignID)
	messageID := mustExec(t, db, insertMessageSQL, leadID)
	jobID := mustExec(t, db, insertJobSQL, nil)
	itemID := mustExec(t, db, insertApprovalItemSQL, leadID)
	enrollmentID := mustExec(t, db, insertEnrollmentSQL, leadID, campaignID, variantID)
	callID := mustExec(t, db, insertLLMCallSQL)
	mustExec(t, db, insertCountrySQL, "US")

	return []enumCase{
		{"jobs.status", `UPDATE jobs SET status = ? WHERE id = ?`, []any{jobID},
			[]string{"queued", "running", "done", "failed", "dead"}},
		{"messages.direction", `UPDATE messages SET direction = ? WHERE id = ?`, []any{messageID},
			[]string{"out", "in"}},
		{"messages.status", `UPDATE messages SET status = ? WHERE id = ?`, []any{messageID},
			[]string{"draft", "approved", "rejected", "scheduled", "sending", "sent", "failed", "cancelled", "received"}},
		{"leads.stage", `UPDATE leads SET stage = ? WHERE id = ?`, []any{leadID},
			[]string{"found", "qualified", "contacted", "replied", "positive", "call_booked", "won", "lost", "disqualified", "do_not_contact"}},
		{"countries.email_mode", `UPDATE countries SET email_mode = ? WHERE code = ?`, []any{"US"},
			[]string{"on", "published_only", "companies_only", "off"}},
		{"approval_items.status", `UPDATE approval_items SET status = ? WHERE id = ?`, []any{itemID},
			[]string{"pending", "approved", "rejected", "snoozed"}},
		{"enrollments.status", `UPDATE enrollments SET status = ? WHERE id = ?`, []any{enrollmentID},
			[]string{"drafting", "pending_approval", "active", "stopped", "completed"}},
		{"llm_calls.status", `UPDATE llm_calls SET status = ? WHERE id = ?`, []any{callID},
			[]string{"ok", "error", "budget"}},
		{"actions.result", insertActionSQL, nil,
			[]string{"success", "failed", "skipped"}},
	}
}

func TestCheckConstraintsRejectUnknownValues(t *testing.T) {
	db := storetest.New(t)

	for _, c := range enumCases(t, db) {
		t.Run(c.column, func(t *testing.T) {
			execFails(t, db, "CHECK constraint failed", c.query, append([]any{"banana"}, c.args...)...)
		})
	}
}

func TestCheckConstraintsAcceptDocumentedValues(t *testing.T) {
	db := storetest.New(t)

	for _, c := range enumCases(t, db) {
		t.Run(c.column, func(t *testing.T) {
			for _, v := range c.values {
				if _, err := db.ExecContext(t.Context(), c.query, append([]any{v}, c.args...)...); err != nil {
					t.Errorf("%q: %v", v, err)
				}
			}
		})
	}
}
