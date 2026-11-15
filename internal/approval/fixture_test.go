package approval_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

type fixture struct {
	db           *sql.DB
	clk          *clock.Fake
	settings     *settings.Store
	log          *actionlog.Log
	messages     *message.Store
	svc          *approval.Service
	leadID       int64
	enrollmentID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(start)
	st := settings.New(db)
	l := actionlog.New(db, clk)
	f := fixture{
		db: db, clk: clk, settings: st, log: l,
		messages: message.New(db, clk),
		svc:      approval.New(db, st, l, clk),
	}
	f.leadID = f.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage,
		score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'found', '', 'osm', 'node/1', 0, 0)`)
	campaignID := f.exec(t, `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES ('Dentists', 'A', 'osm', '{}', 'email', '[]', 10, 0, 'active', 0)`)
	variantID := f.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'a', '', 1)`,
		campaignID)
	f.enrollmentID = f.exec(t, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status,
		stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', 0, 0)`,
		f.leadID, campaignID, variantID)
	return f
}

func (f fixture) exec(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	res, err := f.db.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading id: %v", err)
	}
	return id
}

// draft stores an outbound draft for sequence step stepNo (0 for a reply)
// and returns its id.
func (f fixture) draft(t *testing.T, stepNo int, body string) int64 {
	t.Helper()
	id, err := f.messages.Insert(t.Context(), message.Message{
		LeadID: f.leadID, EnrollmentID: f.enrollmentID, Channel: "email",
		Direction: message.DirectionOut, StepNo: stepNo, To: "info@example.com",
		From: "hello@example.net", Subject: "Step subject", Body: body, Status: message.StatusDraft,
	})
	if err != nil {
		t.Fatalf("inserting draft: %v", err)
	}
	return id
}

// submitSequence submits a two-step sequence item and returns its id and
// the message ids.
func (f fixture) submitSequence(t *testing.T) (int64, []int64) {
	t.Helper()
	ids := []int64{f.draft(t, 1, "First email."), f.draft(t, 2, "Second email.")}
	itemID, err := f.svc.Submit(t.Context(), f.sequenceItem(), ids)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return itemID, ids
}

func (f fixture) sequenceItem() approval.Item {
	return approval.Item{Kind: "sequence", EnrollmentID: f.enrollmentID, LeadID: f.leadID}
}

func (f fixture) message(t *testing.T, id int64) message.Message {
	t.Helper()
	m, err := f.messages.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("getting message: %v", err)
	}
	return m
}

func (f fixture) item(t *testing.T, id int64) approval.Item {
	t.Helper()
	it, _, err := f.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return it
}

func (f fixture) enrollment(t *testing.T) (status, stopReason string) {
	t.Helper()
	err := f.db.QueryRowContext(t.Context(), `SELECT status, stop_reason FROM enrollments WHERE id = ?`,
		f.enrollmentID).Scan(&status, &stopReason)
	if err != nil {
		t.Fatalf("reading enrollment: %v", err)
	}
	return status, stopReason
}

func (f fixture) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	es, err := f.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return es
}

func (f fixture) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(t.Context(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}

func (f fixture) statuses(t *testing.T, ids []int64) []string {
	t.Helper()
	var got []string
	for _, id := range ids {
		got = append(got, f.message(t, id).Status)
	}
	return got
}
