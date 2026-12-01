package web_test

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

type experimentsFixture struct {
	fixture
	campaigns   *campaign.Service
	results     *results.Service
	experiments *experiment.Service
	improve     *improve.Service
	leadSeq     int
}

type armSeed struct {
	name         string
	brief        string
	enrolled     int
	contacted    int
	counted      int
	replied      int
	positive     int
	stops        int
	enrolledAt   time.Time
	recentCount  int
	recentOffset time.Duration
}

func newExperimentsFixture(t *testing.T, start time.Time) *experimentsFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(start)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk, safety.WithRand(rand.New(halfway{})))
	ld := leads.New(db, log, clk)
	cs := campaign.New(db, st, ld, g, log, clk)
	ap := approval.New(db, st, log, clk)
	res := results.New(db, st, clk)
	exp := experiment.New(db, res, log, clk)
	imp := improve.New(db, cs, res, nil, nil, st, log, clk)

	srv := httptest.NewServer(web.New(web.Deps{
		DB:          db,
		Settings:    st,
		Log:         log,
		Jobs:        q,
		Clock:       clk,
		Leads:       ld,
		Guard:       g,
		Approvals:   ap,
		Notifier:    n,
		Campaigns:   cs,
		Results:     res,
		Experiments: exp,
		Improve:     imp,
	}).Handler())
	t.Cleanup(srv.Close)

	return &experimentsFixture{
		fixture:     fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		campaigns:   cs,
		results:     res,
		experiments: exp,
		improve:     imp,
	}
}

func (f *experimentsFixture) exec(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	res, err := f.db.ExecContext(t.Context(), q, args...)
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading insert id: %v", err)
	}
	return id
}

func (f *experimentsFixture) addCampaign(t *testing.T, name, channel, status string) int64 {
	t.Helper()
	return f.exec(t, `INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, 'A', 'manual', '{}', ?, '["US"]', 20, 0, ?, ?)`,
		name, channel, status, store.Ms(f.clk.Now()))
}

func (f *experimentsFixture) addVariant(t *testing.T, campaignID int64, name, brief string, active bool) int64 {
	t.Helper()
	act := 0
	if active {
		act = 1
	}
	return f.exec(t, `INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, ?, ?, ?)`,
		campaignID, name, brief, act)
}

func (f *experimentsFixture) setVariantActive(t *testing.T, variantID int64, active bool) {
	t.Helper()
	act := 0
	if active {
		act = 1
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE variants SET active = ? WHERE id = ?`, act, variantID); err != nil {
		t.Fatalf("updating variant %d: %v", variantID, err)
	}
}

func (f *experimentsFixture) watch(t *testing.T) {
	t.Helper()
	if err := f.experiments.HandleWatch(t.Context(), nil); err != nil {
		t.Fatalf("HandleWatch: %v", err)
	}
}

type armStmts struct {
	lead *sql.Stmt
	enr  *sql.Stmt
	out  *sql.Stmt
	in   *sql.Stmt
}

func prepareArmStmts(t *testing.T, tx *sql.Tx) armStmts {
	t.Helper()
	prep := func(q string) *sql.Stmt {
		s, err := tx.PrepareContext(t.Context(), q)
		if err != nil {
			t.Fatalf("preparing statement: %v", err)
		}
		return s
	}
	return armStmts{
		lead: prep(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
			source, source_ref, created_at, updated_at) VALUES ('business', ?, 'https://example.com', 'example.com',
			'US', 'Austin', 'A', 'contacted', '', 'manual', ?, 0, 0)`),
		enr: prep(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at,
			updated_at) VALUES (?, ?, ?, 'active', '', ?, ?)`),
		out: prep(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
			subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
			classification, created_at) VALUES (?, ?, ?, 'out', 1, 'hello@example.com', 'bot@example.com', 'Hello',
			'Hi', NULL, 'sent', ?, '', '', 'draft.sequence', 1, '', '', ?)`),
		in: prep(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
			subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
			classification, created_at) VALUES (?, NULL, ?, 'in', NULL, 'bot@example.com', 'hello@example.com',
			'Re: Hello', 'Reply', NULL, 'received', ?, '', '', '', 0, '', ?, ?)`),
	}
}

func (s armStmts) close() {
	s.lead.Close()
	s.enr.Close()
	s.out.Close()
	s.in.Close()
}

func (f *experimentsFixture) enrolStmt(t *testing.T, s armStmts, campaignID, variantID int64, at time.Time) (int64, int64) {
	t.Helper()
	f.leadSeq++
	res, err := s.lead.ExecContext(t.Context(), fmt.Sprintf("Clinic %d", f.leadSeq), fmt.Sprintf("ref-%d@example.com", f.leadSeq))
	if err != nil {
		t.Fatalf("inserting lead: %v", err)
	}
	leadID, _ := res.LastInsertId()
	ms := store.Ms(at)
	res, err = s.enr.ExecContext(t.Context(), leadID, campaignID, variantID, ms, ms)
	if err != nil {
		t.Fatalf("inserting enrollment: %v", err)
	}
	enrID, _ := res.LastInsertId()
	return enrID, leadID
}

func (f *experimentsFixture) sendStmt(t *testing.T, s armStmts, enrID, leadID int64, channel string, at time.Time) {
	t.Helper()
	ms := store.Ms(at)
	if _, err := s.out.ExecContext(t.Context(), leadID, enrID, channel, ms, ms); err != nil {
		t.Fatalf("inserting outbound message: %v", err)
	}
}

func (f *experimentsFixture) recvStmt(t *testing.T, s armStmts, leadID int64, channel, class string, at time.Time) {
	t.Helper()
	ms := store.Ms(at)
	if _, err := s.in.ExecContext(t.Context(), leadID, channel, ms, class, ms); err != nil {
		t.Fatalf("inserting inbound message: %v", err)
	}
}

// seedArm populates settled, waiting, and uncontacted enrolments matching spec
// inside one transaction so hundreds of rows insert in milliseconds. Positive
// and stop inbound messages also count as replies in results.Arm; if
// positive+stops exceeds spec.replied, stops overlap with interested leads.
func (f *experimentsFixture) seedArm(t *testing.T, campaignID, variantID int64, channel string, spec armSeed) {
	t.Helper()
	settledAt := spec.enrolledAt
	sentAt := settledAt.Add(time.Hour)
	replyAt := sentAt.Add(2 * time.Hour)
	now := f.clk.Now()

	otherReplies := max(0, spec.replied-spec.positive-spec.stops)
	overlapStops := max(0, spec.positive+spec.stops-spec.replied)
	standaloneStops := spec.stops - overlapStops

	err := store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		s := prepareArmStmts(t, tx)
		defer s.close()
		for i := range spec.counted {
			enrID, leadID := f.enrolStmt(t, s, campaignID, variantID, settledAt)
			f.sendStmt(t, s, enrID, leadID, channel, sentAt)
			switch {
			case i < spec.positive:
				f.recvStmt(t, s, leadID, channel, "interested", replyAt)
				if i < overlapStops {
					f.recvStmt(t, s, leadID, channel, "stop", replyAt.Add(time.Minute))
				}
			case i < spec.positive+standaloneStops:
				f.recvStmt(t, s, leadID, channel, "stop", replyAt)
			case i < spec.positive+standaloneStops+otherReplies:
				f.recvStmt(t, s, leadID, channel, "question", replyAt)
			}
		}

		for i := range spec.contacted - spec.counted {
			at := settledAt
			sent := now.Add(-5 * 24 * time.Hour)
			if i < spec.recentCount {
				at = now.Add(-spec.recentOffset)
				sent = at.Add(time.Hour)
			}
			enrID, leadID := f.enrolStmt(t, s, campaignID, variantID, at)
			f.sendStmt(t, s, enrID, leadID, channel, sent)
		}

		for range spec.enrolled - spec.contacted {
			f.enrolStmt(t, s, campaignID, variantID, settledAt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seeding arm: %v", err)
	}
}
