package approval_test

import (
	"database/sql"
	"fmt"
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
	campaignID   int64
	variantID    int64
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
	f.campaignID = f.newCampaign(t, "Dentists")
	f.variantID = f.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'a', '', 1)`,
		f.campaignID)
	f.enrollmentID = f.exec(t, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status,
		stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', 0, 0)`,
		f.leadID, f.campaignID, f.variantID)
	return f
}

// newCampaign stores an active email campaign at review all and returns its id.
func (f fixture) newCampaign(t *testing.T, name string) int64 {
	t.Helper()
	return f.exec(t, `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'osm', '{}', 'email', '[]', 10, 0, 'active', 0)`, name)
}

// enrol stores a new lead enrolled in the fixture's campaign and returns
// their ids.
func (f fixture) enrol(t *testing.T) (leadID, enrollmentID int64) {
	t.Helper()
	leadID = f.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage,
		score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Clinic', 'https://example.org', 'example.org', 'US', 'Austin', 'A',
			'found', '', 'osm', ?, 0, 0)`, fmt.Sprintf("node/%d", f.count(t, "leads")+1))
	enrollmentID = f.exec(t, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status,
		stop_reason, created_at, updated_at) VALUES (?, ?, ?, 'pending_approval', '', 0, 0)`,
		leadID, f.campaignID, f.variantID)
	return leadID, enrollmentID
}

// newSequence submits a two-step sequence for a new enrolment, with
// FactsMatched as given, and returns the item and message ids.
func (f fixture) newSequence(t *testing.T, factsMatched bool) (int64, []int64) {
	t.Helper()
	leadID, enrollmentID := f.enrol(t)
	ids := []int64{f.draftFor(t, leadID, enrollmentID, 1, "First email."),
		f.draftFor(t, leadID, enrollmentID, 2, "Second email.")}
	itemID, err := f.svc.Submit(t.Context(), approval.Item{Kind: "sequence", EnrollmentID: enrollmentID,
		LeadID: leadID, FactsMatched: factsMatched}, ids)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return itemID, ids
}

// decide submits a sequence for a new enrolment and decides it as the owner:
// "approve", "edit" (approve after an edit) or "reject".
func (f fixture) decide(t *testing.T, how string) {
	t.Helper()
	itemID, ids := f.newSequence(t, false)
	var err error
	switch how {
	case "approve":
		err = f.svc.Approve(t.Context(), itemID)
	case "edit":
		if err = f.svc.EditMessage(t.Context(), ids[0], "Step subject", "Edited."); err == nil {
			err = f.svc.Approve(t.Context(), itemID)
		}
	case "reject":
		err = f.svc.Reject(t.Context(), itemID, "Not for them.")
	default:
		t.Fatalf("unknown decision %q", how)
	}
	if err != nil {
		t.Fatalf("%s: %v", how, err)
	}
}

// sendWithoutReview sets the owner's send_without_review setting.
func (f fixture) sendWithoutReview(t *testing.T, on bool) {
	t.Helper()
	if err := f.settings.Set(t.Context(), "send_without_review", on); err != nil {
		t.Fatalf("setting send_without_review: %v", err)
	}
}

// setTrusted makes campaignID trusted in SQL, so no action is recorded.
func (f fixture) setTrusted(t *testing.T, campaignID int64) {
	t.Helper()
	f.exec(t, `UPDATE campaigns SET trust = 'trusted' WHERE id = ?`, campaignID)
}

func (f fixture) trust(t *testing.T, campaignID int64) (string, int) {
	t.Helper()
	level, streak, err := f.svc.Trust(t.Context(), campaignID)
	if err != nil {
		t.Fatalf("Trust: %v", err)
	}
	return level, streak
}

func (f fixture) trustSince(t *testing.T, campaignID int64) int64 {
	t.Helper()
	var at sql.NullInt64
	if err := f.db.QueryRowContext(t.Context(), `SELECT trust_since_at FROM campaigns WHERE id = ?`,
		campaignID).Scan(&at); err != nil {
		t.Fatalf("reading trust_since_at: %v", err)
	}
	return at.Int64
}

// wantTrustChanged checks the newest campaign.trust_changed action.
func (f fixture) wantTrustChanged(t *testing.T, campaignID int64, from, to, cause string) {
	t.Helper()
	es := f.actions(t, actionlog.CampaignTrustChanged)
	if len(es) == 0 {
		t.Fatal("no campaign.trust_changed action")
	}
	if e := es[0]; e.CampaignID != campaignID || e.Detail["from"] != from || e.Detail["to"] != to ||
		e.Detail["cause"] != cause {
		t.Errorf("campaign.trust_changed = campaign %d, detail %v; want campaign %d from %s to %s for %s",
			e.CampaignID, e.Detail, campaignID, from, to, cause)
	}
}

// spotCheck makes the fixture's campaign trusted, turns send_without_review
// on and submits ten sequences whose facts matched, so the tenth is also
// queued as a spot check. It returns the spot check and its messages: the
// first sent, the second scheduled.
func (f fixture) spotCheck(t *testing.T) (approval.Item, []int64) {
	t.Helper()
	f.setTrusted(t, f.campaignID)
	f.sendWithoutReview(t, true)
	var ids []int64
	for range 10 {
		_, ids = f.newSequence(t, true)
	}
	f.exec(t, `UPDATE messages SET status = 'sent' WHERE id = ?`, ids[0])
	f.exec(t, `UPDATE messages SET status = 'scheduled' WHERE id = ?`, ids[1])
	pending, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Kind != "spot_check" {
		t.Fatalf("Pending = %+v, want one spot check", pending)
	}
	return pending[0], ids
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
	return f.draftFor(t, f.leadID, f.enrollmentID, stepNo, body)
}

func (f fixture) draftFor(t *testing.T, leadID, enrollmentID int64, stepNo int, body string) int64 {
	t.Helper()
	id, err := f.messages.Insert(t.Context(), message.Message{
		LeadID: leadID, EnrollmentID: enrollmentID, Channel: "email",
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
	return f.enrollmentOf(t, f.enrollmentID)
}

func (f fixture) enrollmentOf(t *testing.T, id int64) (status, stopReason string) {
	t.Helper()
	err := f.db.QueryRowContext(t.Context(), `SELECT status, stop_reason FROM enrollments WHERE id = ?`,
		id).Scan(&status, &stopReason)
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
