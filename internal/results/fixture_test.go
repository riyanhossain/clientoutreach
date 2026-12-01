package results_test

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// now is a Monday noon, so day counts in the tests read plainly.
var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func daysAgo(d int) time.Time { return now.AddDate(0, 0, -d) }

type fixture struct {
	t     *testing.T
	db    *sql.DB
	st    *settings.Store
	svc   *results.Service
	leads int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := storetest.New(t)
	st := settings.New(db)
	return &fixture{t: t, db: db, st: st, svc: results.New(db, st, clock.NewFake(now))}
}

func (f *fixture) exec(q string, args ...any) int64 {
	f.t.Helper()
	res, err := f.db.ExecContext(f.t.Context(), q, args...)
	if err != nil {
		f.t.Fatalf("seeding: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		f.t.Fatalf("seeding: %v", err)
	}
	return id
}

func (f *fixture) campaign(name string) int64 {
	return f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, '', 'manual', '{}', 'email', '[]', 10, 0, 'active', 0)`, name)
}

func (f *fixture) variant(campaignID int64, name string) int64 {
	return f.exec(`INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, ?, '', 1)`, campaignID, name)
}

func (f *fixture) lead(stage string) int64 {
	f.leads++
	return f.exec(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '', '', ?, '',
		'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", f.leads), stage, fmt.Sprint(f.leads))
}

// enrol enrols a new lead in stage "contacted" and returns the enrolment
// and the lead.
func (f *fixture) enrol(campaignID, variantID int64, at time.Time) (int64, int64) {
	leadID := f.lead("contacted")
	id := f.exec(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at,
		updated_at) VALUES (?, ?, ?, 'active', '', ?, ?)`, leadID, campaignID, variantID, store.Ms(at), store.Ms(at))
	return id, leadID
}

func (f *fixture) message(leadID, enrollmentID int64, direction, status string, stepNo int, original any,
	sentAt time.Time, class string) int64 {
	var enr, step, sent any
	if enrollmentID != 0 {
		enr = enrollmentID
	}
	if stepNo != 0 {
		step = stepNo
	}
	if !sentAt.IsZero() {
		sent = store.Ms(sentAt)
	}
	return f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
		subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
		classification, created_at) VALUES (?, ?, 'email', ?, ?, 'lead@example.com', 'me@example.com', '', 'hi', ?,
		?, ?, '', '', 'draft.sequence', 1, '', ?, ?)`,
		leadID, enr, direction, step, original, status, sent, class, store.Ms(sentAt))
}

func (f *fixture) sent(enrollmentID, leadID int64, at time.Time) {
	f.message(leadID, enrollmentID, "out", "sent", 1, nil, at, "")
}

func (f *fixture) inbound(leadID int64, class string, at time.Time) {
	f.message(leadID, 0, "in", "received", 0, nil, at, class)
}

// contacted enrols a lead and sends its first message daysAgo days ago.
func (f *fixture) contacted(campaignID, variantID int64, days int) int64 {
	enr, lead := f.enrol(campaignID, variantID, daysAgo(days+1))
	f.sent(enr, lead, daysAgo(days))
	return lead
}

func (f *fixture) action(at time.Time, typ string, campaignID, leadID int64, result, reason, detail string) {
	var c, l any
	if campaignID != 0 {
		c = campaignID
	}
	if leadID != 0 {
		l = leadID
	}
	f.exec(`INSERT INTO actions (at, type, channel, campaign_id, lead_id, prompt_id, prompt_version, model, result,
		reason, duration_ms, cost_micros, detail_json) VALUES (?, ?, 'email', ?, ?, '', 0, '', ?, ?, 0, 0, ?)`,
		store.Ms(at), typ, c, l, result, reason, detail)
}
