package improve_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type reviewFixture struct {
	t     *testing.T
	db    *sql.DB
	clock *clock.Fake
	st    *settings.Store
	log   *actionlog.Log
	exp   *experiment.Service
	svc   *improve.Service
	leads int
}

// newReviewFixture builds the improvement and experiment services on a UTC
// working-hours clock so week boundaries are identical on every host.
func newReviewFixture(t *testing.T, start time.Time) *reviewFixture {
	t.Helper()
	db := storetest.New(t)
	st := settings.New(db)
	if err := st.Set(t.Context(), "working_hours", settings.WorkingHours{
		Timezone:  "UTC",
		StartHour: 9,
		EndHour:   17,
		Weekdays:  []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
	}); err != nil {
		t.Fatalf("setting working_hours: %v", err)
	}
	c := clock.NewFake(start)
	l := actionlog.New(db, c)
	res := results.New(db, st, c)
	cs := campaign.New(db, st, nil, nil, l, c)
	exp := experiment.New(db, res, l, c)
	svc := improve.New(db, cs, res, nil, nil, st, l, c)
	return &reviewFixture{t: t, db: db, clock: c, st: st, log: l, exp: exp, svc: svc}
}

func (f *reviewFixture) exec(q string, args ...any) int64 {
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

func (f *reviewFixture) addCampaign(name string, angles []string) (int64, []int64) {
	id := f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, 'A', 'manual', '{}', 'email', '["US"]', 10, 0,
		'active', 0)`, name)
	for i, offset := range []int{0, 4, 10} {
		f.exec(`INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, ?, ?, 'say hello')`,
			id, i+1, offset)
	}
	var variants []int64
	for _, a := range angles {
		variants = append(variants, f.exec(`INSERT INTO variants (campaign_id, name, brief, active)
			VALUES (?, ?, 'an angle brief', 1)`, id, a))
	}
	return id, variants
}

func (f *reviewFixture) seedArm(campaignID, variantID int64, at time.Time, total, positive, stops int) {
	f.t.Helper()
	err := store.InTx(f.t.Context(), f.db, func(tx *sql.Tx) error {
		atMs := store.Ms(at)
		replyMs := store.Ms(at.Add(time.Hour))
		for i := range total {
			f.leads++
			res, err := tx.ExecContext(f.t.Context(), `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
				source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '', 'A',
				'contacted', '', 'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", f.leads), fmt.Sprint(f.leads))
			if err != nil {
				return err
			}
			leadID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			res, err = tx.ExecContext(f.t.Context(), `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at,
				updated_at) VALUES (?, ?, ?, 'active', '', ?, ?)`, leadID, campaignID, variantID, atMs, atMs)
			if err != nil {
				return err
			}
			enrID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(f.t.Context(), `INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
				subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version,
				model, classification, created_at) VALUES (?, ?, 'email', 'out', 1, 'lead@example.com', 'me@example.com',
				'', 'hi', NULL, 'sent', ?, '', '', 'draft.sequence', 1, '', '', ?)`,
				leadID, enrID, atMs, atMs); err != nil {
				return err
			}
			if i < positive {
				if _, err := tx.ExecContext(f.t.Context(), `INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
					subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version,
					model, classification, created_at) VALUES (?, NULL, 'email', 'in', NULL, 'me@example.com',
					'lead@example.com', '', 'yes', NULL, 'received', ?, '', '', '', 0, '', 'interested', ?)`,
					leadID, replyMs, replyMs); err != nil {
					return err
				}
			} else if i < positive+stops {
				if _, err := tx.ExecContext(f.t.Context(), `INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
					subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version,
					model, classification, created_at) VALUES (?, NULL, 'email', 'in', NULL, 'me@example.com',
					'lead@example.com', '', 'stop', NULL, 'received', ?, '', '', '', 0, '', 'stop', ?)`,
					leadID, replyMs, replyMs); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		f.t.Fatalf("seeding arm: %v", err)
	}
}

func (f *reviewFixture) seedApproval(campaignID int64, at time.Time) {
	f.t.Helper()
	f.leads++
	leadID := f.exec(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '', 'A',
		'qualified', '', 'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", f.leads), fmt.Sprint(f.leads))
	msgID := f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
		subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version,
		model, classification, created_at) VALUES (?, NULL, 'email', 'out', 1, 'lead@example.com', 'me@example.com',
		'', 'hi', NULL, 'approved', NULL, '', '', 'draft.sequence', 1, '', '', ?)`, leadID, store.Ms(at))
	itemID := f.exec(`INSERT INTO approval_items (kind, enrollment_id, lead_id, urgent, status, reject_reason,
		snoozed_until, created_at, decided_at) VALUES ('sequence', NULL, ?, 0, 'approved', '', NULL, ?, ?)`,
		leadID, store.Ms(at), store.Ms(at))
	f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, itemID, msgID)
	f.exec(`INSERT INTO actions (at, type, channel, campaign_id, lead_id, prompt_id, prompt_version, model, result,
		reason, duration_ms, cost_micros, detail_json) VALUES (?, 'approval.approved', 'email', ?, ?, '', 0, '',
		'success', '', 0, 0, ?)`,
		store.Ms(at), campaignID, leadID, fmt.Sprintf(`{"item_id":%d,"kind":"sequence","edited":false}`, itemID))
}

func (f *reviewFixture) watch() {
	f.t.Helper()
	if err := f.exp.HandleWatch(f.t.Context(), nil); err != nil {
		f.t.Fatalf("HandleWatch: %v", err)
	}
}

func (f *reviewFixture) runWeekly() {
	f.t.Helper()
	if err := f.svc.HandleWeekly(f.exp)(f.t.Context(), nil); err != nil {
		f.t.Fatalf("HandleWeekly: %v", err)
	}
}

func (f *reviewFixture) reviewCount() int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.t.Context(), `SELECT COUNT(*) FROM reviews`).Scan(&n); err != nil {
		f.t.Fatalf("counting reviews: %v", err)
	}
	return n
}

func (f *reviewFixture) actions(typ string) []actionlog.Entry {
	f.t.Helper()
	entries, err := f.log.List(f.t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		f.t.Fatalf("listing actions: %v", err)
	}
	return entries
}

func (f *reviewFixture) snapshot(table string) string {
	f.t.Helper()
	rows, err := f.db.QueryContext(f.t.Context(), `SELECT * FROM `+table)
	if err != nil {
		f.t.Fatalf("snapshotting %s: %v", table, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		f.t.Fatalf("columns of %s: %v", table, err)
	}
	var b strings.Builder
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			f.t.Fatalf("scanning %s: %v", table, err)
		}
		fmt.Fprintf(&b, "%v\n", vals)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatalf("iterating %s: %v", table, err)
	}
	return b.String()
}

func TestWeeklyWritesOneReviewPerWeek(t *testing.T) {
	// Monday 2026-06-01 12:00 UTC -> last full week is Mon 25 May 00:00 UTC.
	f := newReviewFixture(t, now)
	f.addCampaign("Austin clinics", []string{"Phone layout"})

	f.runWeekly()
	rev, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
	}
	wantWeek := time.Date(2026, 5, 25, 0, 0, 0, 0, time.UTC)
	if !rev.WeekAt.Equal(wantWeek) || !rev.CreatedAt.Equal(now) {
		t.Errorf("review week=%v created=%v, want week=%v created=%v", rev.WeekAt, rev.CreatedAt, wantWeek, now)
	}

	// Running daily through Sunday of the same week writes nothing more.
	for range 6 {
		f.clock.Advance(24 * time.Hour)
		f.runWeekly()
	}
	if n := f.reviewCount(); n != 1 {
		t.Fatalf("reviews after 7 daily runs in one week = %d, want 1", n)
	}
	if got := f.actions(actionlog.ReviewWritten); len(got) != 1 ||
		got[0].Detail["review_id"] != float64(rev.ID) ||
		got[0].Detail["week_at"] != float64(store.Ms(wantWeek)) ||
		got[0].Detail["suggestions"] != float64(0) {
		t.Errorf("review.written = %+v, want one matching the review", got)
	}

	// Next Monday writes a second review, for the week of 1 Jun.
	f.clock.Advance(24 * time.Hour)
	f.runWeekly()
	if n := f.reviewCount(); n != 2 {
		t.Fatalf("reviews on the following Monday = %d, want 2", n)
	}
	latest, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", latest, ok, err)
	}
	wantNext := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if !latest.WeekAt.Equal(wantNext) {
		t.Errorf("latest review WeekAt = %v, want %v", latest.WeekAt, wantNext)
	}

	// Week boundaries follow the bot's configured working-hours time zone.
	t.Run("bot timezone", func(t *testing.T) {
		ny, err := time.LoadLocation("America/New_York")
		if err != nil {
			t.Fatalf("loading America/New_York: %v", err)
		}
		// Monday 2026-06-01 02:00 UTC is still Sunday 2026-05-31 22:00 EDT.
		tz := newReviewFixture(t, time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC))
		if err := tz.st.Set(t.Context(), "working_hours", settings.WorkingHours{
			Timezone:  "America/New_York",
			StartHour: 9,
			EndHour:   17,
			Weekdays:  []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
		}); err != nil {
			t.Fatalf("setting working_hours: %v", err)
		}
		tz.runWeekly()
		got, ok, err := tz.svc.FindLatestReview(t.Context())
		if err != nil || !ok {
			t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", got, ok, err)
		}
		// Still Sunday in New York, so the last full week is Mon 18 May 00:00 EDT.
		wantNY := time.Date(2026, 5, 18, 0, 0, 0, 0, ny)
		if !got.WeekAt.Equal(wantNY) {
			t.Errorf("WeekAt = %v, want %v (last full week in America/New_York)", got.WeekAt, wantNY)
		}
	})
}

func TestReviewAfterSleepCoversTheLastFullWeek(t *testing.T) {
	f := newReviewFixture(t, now)
	c, v := f.addCampaign("Austin clinics", []string{"Phone layout"})

	// Week 1 review (for Mon 25 May).
	f.runWeekly()
	if n := f.reviewCount(); n != 1 {
		t.Fatalf("initial review count = %d, want 1", n)
	}

	// Seed activity in an older skipped week (Mon 8 Jun), the last full week
	// (Mon 15 Jun), and the incomplete current week (Mon 22 Jun).
	skippedWeek := time.Date(2026, 6, 9, 10, 0, 0, 0, time.UTC)
	lastFullWeek := time.Date(2026, 6, 17, 10, 0, 0, 0, time.UTC)
	currentWeek := time.Date(2026, 6, 23, 10, 0, 0, 0, time.UTC)
	f.seedArm(c, v[0], skippedWeek, 5, 1, 0)
	f.seedArm(c, v[0], lastFullWeek, 3, 2, 0)
	f.seedArm(c, v[0], currentWeek, 7, 1, 0)
	f.seedApproval(c, skippedWeek)
	f.seedApproval(c, lastFullWeek)
	f.seedApproval(c, currentWeek)

	// Sleep 24 days until Thursday 25 Jun 12:00 UTC, then wake and run twice.
	f.clock.Advance(24 * 24 * time.Hour)
	f.runWeekly()
	f.clock.Advance(24 * time.Hour)
	f.runWeekly()

	// Exactly one new review was written (not one per missed week), for Mon 15 Jun.
	if n := f.reviewCount(); n != 2 {
		t.Fatalf("review count after 24-day sleep = %d, want 2", n)
	}
	rev, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
	}
	wantWeek := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	if !rev.WeekAt.Equal(wantWeek) {
		t.Errorf("WeekAt = %v, want %v", rev.WeekAt, wantWeek)
	}
	if len(rev.Campaigns) != 1 || rev.Campaigns[0].Activity.FirstContacts != 3 || rev.Campaigns[0].Activity.Positive != 2 {
		t.Errorf("Campaigns = %+v, want only last full week's 3 contacts / 2 positive", rev.Campaigns)
	}
	if len(rev.Quality) != 1 || rev.Quality[0].Unchanged != 1 {
		t.Errorf("Quality = %+v, want only last full week's 1 unchanged approval", rev.Quality)
	}
}

func TestClearExperimentSuggestsRetiringTheWorseAngle(t *testing.T) {
	started := now.AddDate(0, 0, -60)
	f := newReviewFixture(t, started)
	c, v := f.addCampaign("Austin clinics", []string{"Phone layout", "Footer year"})
	f.watch()

	// Contacts enrolled during the experiment and settled well before now.
	enrolAt := started.AddDate(0, 0, 5)
	f.seedArm(c, v[0], enrolAt, results.MinCounted, 25, 0) // clearly better
	f.seedArm(c, v[1], enrolAt, results.MinCounted, 2, 0)  // clearly worse

	f.clock.Advance(60 * 24 * time.Hour)
	f.runWeekly()

	rev, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
	}
	if len(rev.Campaigns) != 1 || rev.Campaigns[0].Experiment == nil {
		t.Fatalf("Campaigns = %+v, want one campaign with a running experiment outcome", rev.Campaigns)
	}
	if got := rev.Campaigns[0].Experiment.Verdict; got.State != "clear" {
		t.Fatalf("experiment verdict = %+v, want clear", got)
	}

	open, err := f.svc.List(t.Context(), "open")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(open) != 1 {
		t.Fatalf("open suggestions = %d, want 1", len(open))
	}
	sg := open[0]
	if sg.Kind != improve.KindRetireVariant || sg.CampaignID != c || sg.VariantID != v[1] || sg.ReviewID != rev.ID {
		t.Errorf("suggestion = %+v, want retire_variant of worse angle %d on review %d", sg, v[1], rev.ID)
	}
	if !sg.Evidence.From.Equal(started) || !sg.Evidence.To.Equal(now) ||
		len(sg.Evidence.Arms) != 2 || sg.Evidence.Verdict.State != "clear" {
		t.Errorf("Evidence = %+v, want experiment window, both arms and clear verdict", sg.Evidence)
	}
	if len(sg.Before.Variants) != 2 {
		t.Errorf("Before.Variants = %+v, want both active angles", sg.Before.Variants)
	}

	if made := f.actions(actionlog.SuggestionMade); len(made) != 1 {
		t.Errorf("suggestion.made count = %d, want 1", len(made))
	}
	if written := f.actions(actionlog.ReviewWritten); len(written) != 1 || written[0].Detail["suggestions"] != float64(1) {
		t.Errorf("review.written = %+v, want suggestions=1", written)
	}
}

func TestNoSuggestionWhileTooEarly(t *testing.T) {
	started := now.AddDate(0, 0, -60)
	enrolAt := started.AddDate(0, 0, 5)

	cases := []struct {
		name             string
		aN, aPos, aStops int
		bN, bPos, bStops int
		wantState        string
		wantNote         bool
	}{
		{name: "too early", aN: 40, aPos: 20, bN: 40, bPos: 0, wantState: "too_early"},
		{name: "no clear difference", aN: results.MinCounted, aPos: 12, bN: results.MinCounted, bPos: 10, wantState: "no_clear_difference"},
		{name: "mixed", aN: results.MinCounted, aPos: 25, aStops: 35, bN: results.MinCounted, bPos: 2, wantState: "mixed", wantNote: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newReviewFixture(t, started)
			c, v := f.addCampaign(tc.name, []string{"A", "B"})
			f.watch()
			f.seedArm(c, v[0], enrolAt, tc.aN, tc.aPos, tc.aStops)
			f.seedArm(c, v[1], enrolAt, tc.bN, tc.bPos, tc.bStops)

			f.clock.Advance(60 * 24 * time.Hour)
			f.runWeekly()

			if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
				t.Fatalf("CountOpen = (%d, %v), want (0, nil)", n, err)
			}
			rev, ok, err := f.svc.FindLatestReview(t.Context())
			if err != nil || !ok {
				t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
			}
			if len(rev.Campaigns) != 1 || rev.Campaigns[0].Experiment == nil ||
				rev.Campaigns[0].Experiment.Verdict.State != tc.wantState {
				t.Errorf("campaign experiment = %+v, want state %q", rev.Campaigns[0].Experiment, tc.wantState)
			}
			if tc.wantNote && len(rev.Notes) == 0 {
				t.Error("Notes is empty, want a note explaining the mixed experiment was not retired")
			}
		})
	}

	// An ended experiment is not included in the review and makes no suggestion.
	t.Run("ended experiment", func(t *testing.T) {
		f := newReviewFixture(t, started)
		c, v := f.addCampaign("Ended", []string{"A", "B"})
		f.watch()
		f.seedArm(c, v[0], enrolAt, results.MinCounted, 25, 0)
		f.seedArm(c, v[1], enrolAt, results.MinCounted, 2, 0)
		f.clock.Advance(30 * 24 * time.Hour)
		f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
		f.watch() // ends the experiment
		f.clock.Advance(30 * 24 * time.Hour)
		f.runWeekly()

		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Fatalf("CountOpen = (%d, %v), want (0, nil)", n, err)
		}
		rev, ok, err := f.svc.FindLatestReview(t.Context())
		if err != nil || !ok {
			t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
		}
		if rev.Campaigns[0].Experiment != nil {
			t.Errorf("ended experiment appeared in CampaignWeek.Experiment: %+v", rev.Campaigns[0].Experiment)
		}
	})

	// If the worse angle was already deactivated before experiment.watch ended
	// the experiment, ErrNoEvidence is skipped and the review still succeeds.
	t.Run("already retired skips ErrNoEvidence", func(t *testing.T) {
		f := newReviewFixture(t, started)
		c, v := f.addCampaign("Stale", []string{"A", "B"})
		f.watch()
		f.seedArm(c, v[0], enrolAt, results.MinCounted, 25, 0)
		f.seedArm(c, v[1], enrolAt, results.MinCounted, 2, 0)
		f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1]) // no watch yet
		f.clock.Advance(60 * 24 * time.Hour)
		f.runWeekly()

		if n := f.reviewCount(); n != 1 {
			t.Fatalf("review count = %d, want 1", n)
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Fatalf("CountOpen = (%d, %v), want (0, nil)", n, err)
		}
	})
}

func TestNoRepeatOfAnOpenOrRecentlyDismissedSuggestion(t *testing.T) {
	started := now.AddDate(0, 0, -60)
	f := newReviewFixture(t, started)
	c, v := f.addCampaign("Austin clinics", []string{"Phone layout", "Footer year"})
	f.watch()

	enrolAt := started.AddDate(0, 0, 5)
	f.seedArm(c, v[0], enrolAt, results.MinCounted, 25, 0)
	f.seedArm(c, v[1], enrolAt, results.MinCounted, 2, 0)

	// Week 1: makes the suggestion.
	f.clock.Advance(60 * 24 * time.Hour)
	f.runWeekly()
	open, err := f.svc.List(t.Context(), "open")
	if err != nil || len(open) != 1 {
		t.Fatalf("week 1 open suggestions = (%d, %v), want 1", len(open), err)
	}

	// Week 2: still open -> review is written, repeat is skipped without error.
	f.clock.Advance(7 * 24 * time.Hour)
	f.runWeekly()
	if n := f.reviewCount(); n != 2 {
		t.Fatalf("review count week 2 = %d, want 2", n)
	}
	if all, err := f.svc.List(t.Context(), ""); err != nil || len(all) != 1 {
		t.Fatalf("all suggestions week 2 = (%d, %v), want 1", len(all), err)
	}

	// Dismiss, then run weekly while inside QuietDays (28 days).
	if err := f.svc.Dismiss(t.Context(), open[0].ID); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	f.clock.Advance(14 * 24 * time.Hour)
	f.runWeekly()
	if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
		t.Fatalf("open suggestions inside QuietDays = (%d, %v), want 0", n, err)
	}

	// Past QuietDays (14 + 21 = 35 days since dismissal): suggested again.
	f.clock.Advance(21 * 24 * time.Hour)
	f.runWeekly()
	if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 1 {
		t.Fatalf("open suggestions after QuietDays = (%d, %v), want 1", n, err)
	}
}

func TestTrendSaysImprovedOrDeclinedOnlyWhenClear(t *testing.T) {
	// Last full week ends weekEnd = Mon 2026-06-01 00:00 UTC.
	// Recent 28 days: [weekEnd-42d, weekEnd-14d). Earlier 28 days: [weekEnd-70d, weekEnd-42d).
	weekEnd := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	recentAt := weekEnd.AddDate(0, 0, -results.SettleDays-10)
	earlierAt := weekEnd.AddDate(0, 0, -results.SettleDays-28-10)
	unsettledAt := weekEnd.AddDate(0, 0, -5) // inside SettleDays: must not count in Recent

	cases := []struct {
		name                       string
		recN, recPos, recStops     int
		earN, earPos, earStops     int
		wantState                  string
		wantBetter                 int
		wantImproved, wantDeclined bool
	}{
		{name: "Improved", recN: results.MinCounted, recPos: 25, earN: results.MinCounted, earPos: 2, wantState: "clear", wantBetter: 0, wantImproved: true},
		{name: "Declined", recN: results.MinCounted, recPos: 2, earN: results.MinCounted, earPos: 25, wantState: "clear", wantBetter: 1, wantDeclined: true},
		{name: "No difference", recN: results.MinCounted, recPos: 12, earN: results.MinCounted, earPos: 10, wantState: "no_clear_difference", wantBetter: -1},
		{name: "Too early", recN: 30, recPos: 15, earN: 30, earPos: 1, wantState: "too_early", wantBetter: -1},
		{name: "Mixed", recN: results.MinCounted, recPos: 25, recStops: 35, earN: results.MinCounted, earPos: 2, wantState: "mixed", wantBetter: -1},
	}

	for _, want := range cases {
		t.Run(want.name, func(t *testing.T) {
			f := newReviewFixture(t, now)
			id, v := f.addCampaign(want.name, []string{"Default"})
			f.seedArm(id, v[0], recentAt, want.recN, want.recPos, want.recStops)
			f.seedArm(id, v[0], earlierAt, want.earN, want.earPos, want.earStops)
			// Unsettled recent leads must be ignored by the trend windows.
			f.seedArm(id, v[0], unsettledAt, 20, 20, 0)

			f.runWeekly()
			rev, ok, err := f.svc.FindLatestReview(t.Context())
			if err != nil || !ok {
				t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
			}
			cw := rev.Campaigns[0]
			if cw.Recent.Counted != want.recN || cw.Earlier.Counted != want.earN {
				t.Errorf("counted recent=%d earlier=%d, want %d/%d", cw.Recent.Counted, cw.Earlier.Counted, want.recN, want.earN)
			}
			if cw.Trend.State != want.wantState || cw.Trend.Better != want.wantBetter {
				t.Errorf("trend = %+v, want state=%q better=%d", cw.Trend, want.wantState, want.wantBetter)
			}
			lower := strings.ToLower(cw.Trend.Words)
			if got := strings.Contains(lower, "improved"); got != want.wantImproved {
				t.Errorf("Words=%q contains improved=%v, want %v", cw.Trend.Words, got, want.wantImproved)
			}
			if got := strings.Contains(lower, "declined"); got != want.wantDeclined {
				t.Errorf("Words=%q contains declined=%v, want %v", cw.Trend.Words, got, want.wantDeclined)
			}
		})
	}
}

func TestWeeklyChangesNoStrategyOrCampaign(t *testing.T) {
	started := now.AddDate(0, 0, -60)
	f := newReviewFixture(t, started)
	f.exec(`INSERT INTO strategies (version, status, origin, based_on, dictated_text, sections_json, missing_json,
		fail_reason, created_at, decided_at) VALUES (1, 'approved', 'bot', NULL, '', '[]', '[]', '', 0, 0)`)
	c, v := f.addCampaign("Austin clinics", []string{"Phone layout", "Footer year"})
	f.watch()

	enrolAt := started.AddDate(0, 0, 5)
	f.seedArm(c, v[0], enrolAt, results.MinCounted, 25, 0)
	f.seedArm(c, v[1], enrolAt, results.MinCounted, 2, 0)
	f.clock.Advance(60 * 24 * time.Hour)

	tables := []string{"strategies", "campaigns", "campaign_steps", "variants", "experiments", "settings"}
	before := map[string]string{}
	for _, tbl := range tables {
		before[tbl] = f.snapshot(tbl)
	}

	f.runWeekly()

	// Prove the run actually wrote both a review and a retire_variant suggestion.
	if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 1 {
		t.Fatalf("CountOpen = (%d, %v), want (1, nil)", n, err)
	}
	for _, tbl := range tables {
		if after := f.snapshot(tbl); after != before[tbl] {
			t.Errorf("table %s changed during weekly review:\nbefore:\n%s\nafter:\n%s", tbl, before[tbl], after)
		}
	}
}

func TestEmptyBotGetsAnEmptyReview(t *testing.T) {
	f := newReviewFixture(t, now)

	if _, ok, err := f.svc.FindLatestReview(t.Context()); err != nil || ok {
		t.Fatalf("FindLatestReview before first run = (ok=%v, err=%v), want (false, nil)", ok, err)
	}

	f.runWeekly()

	rev, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%+v, %v, %v), want ok", rev, ok, err)
	}
	if rev.ID == 0 || !rev.WeekAt.Equal(time.Date(2026, 5, 25, 0, 0, 0, 0, time.UTC)) || !rev.CreatedAt.Equal(now) {
		t.Errorf("review header = (id=%d week=%v created=%v)", rev.ID, rev.WeekAt, rev.CreatedAt)
	}
	if len(rev.Campaigns) != 0 || len(rev.Quality) != 0 {
		t.Errorf("empty bot review had campaigns=%d quality=%d, want 0/0", len(rev.Campaigns), len(rev.Quality))
	}
	if len(rev.Notes) == 0 || !strings.Contains(strings.ToLower(rev.Notes[0]), "nothing to compare") {
		t.Errorf("Notes = %v, want a plain note saying nothing to compare yet", rev.Notes)
	}
	if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
		t.Errorf("CountOpen = (%d, %v), want (0, nil)", n, err)
	}
}
