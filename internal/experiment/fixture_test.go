package experiment_test

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	t     *testing.T
	db    *sql.DB
	clock *clock.Fake
	log   *actionlog.Log
	svc   *experiment.Service
	leads int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	log := actionlog.New(db, clk)
	res := results.New(db, settings.New(db), clk)
	return &fixture{
		t:     t,
		db:    db,
		clock: clk,
		log:   log,
		svc:   experiment.New(db, res, log, clk),
	}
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

func (f *fixture) campaign(name, status string) int64 {
	return f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, 'A', 'manual', '{}', 'email', '["US"]', 10, 0, ?, 0)`,
		name, status)
}

func (f *fixture) variant(campaignID int64, name string, active bool) int64 {
	a := 0
	if active {
		a = 1
	}
	return f.exec(`INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, ?, '', ?)`,
		campaignID, name, a)
}

func (f *fixture) setVariantActive(variantID int64, active bool) {
	a := 0
	if active {
		a = 1
	}
	f.exec(`UPDATE variants SET active = ? WHERE id = ?`, a, variantID)
}

func (f *fixture) lead() int64 {
	f.leads++
	return f.exec(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '', '',
		'contacted', '', 'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", f.leads), fmt.Sprint(f.leads))
}

func (f *fixture) enrol(campaignID, variantID int64, at time.Time) (int64, int64) {
	leadID := f.lead()
	id := f.exec(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at,
		updated_at) VALUES (?, ?, ?, 'active', '', ?, ?)`, leadID, campaignID, variantID, store.Ms(at), store.Ms(at))
	return id, leadID
}

func (f *fixture) sent(enrollmentID, leadID int64, at time.Time) {
	f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
		subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
		classification, created_at) VALUES (?, ?, 'email', 'out', 1, 'lead@example.com', 'me@example.com', '', 'hi',
		NULL, 'sent', ?, '', '', 'draft.sequence', 1, '', '', ?)`,
		leadID, enrollmentID, store.Ms(at), store.Ms(at))
}

func (f *fixture) inbound(leadID int64, class string, at time.Time) {
	f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
		subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
		classification, created_at) VALUES (?, NULL, 'email', 'in', NULL, 'me@example.com', 'lead@example.com', '',
		'reply', NULL, 'received', ?, '', '', '', 0, '', ?, ?)`,
		leadID, store.Ms(at), class, store.Ms(at))
}

func (f *fixture) watch() {
	f.t.Helper()
	if err := f.svc.HandleWatch(f.t.Context(), nil); err != nil {
		f.t.Fatalf("HandleWatch: %v", err)
	}
}

func (f *fixture) list() []experiment.Experiment {
	f.t.Helper()
	got, err := f.svc.List(f.t.Context())
	if err != nil {
		f.t.Fatalf("List: %v", err)
	}
	return got
}

func (f *fixture) actions(types ...string) []actionlog.Entry {
	f.t.Helper()
	got, err := f.log.List(f.t.Context(), actionlog.Filter{Types: types})
	if err != nil {
		f.t.Fatalf("actionlog.List: %v", err)
	}
	return got
}
