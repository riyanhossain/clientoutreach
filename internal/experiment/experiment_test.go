package experiment_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestTwoActiveAnglesStartAnExperiment(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	v1 := f.variant(c, "A", true)
	f.variant(c, "Inactive", false)

	f.watch()
	if got := f.list(); len(got) != 0 {
		t.Fatalf("with one active angle, List = %+v, want empty", got)
	}
	if _, ok, err := f.svc.FindRunning(t.Context(), c); err != nil || ok {
		t.Fatalf("FindRunning = (_, %v, %v), want false, nil", ok, err)
	}

	v2 := f.variant(c, "B", true)
	f.watch()

	exp, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("FindRunning = (%+v, %v, %v), want running experiment", exp, ok, err)
	}
	if exp.CampaignID != c || !slices.Equal(exp.VariantIDs, []int64{v1, v2}) {
		t.Errorf("experiment = %+v, want campaign %d variants [%d %d]", exp, c, v1, v2)
	}
	if !exp.StartedAt.Equal(t0) || !exp.EndedAt.IsZero() || exp.EndReason != "" {
		t.Errorf("timestamps/reason = (%v, %v, %q), want (%v, zero, empty)", exp.StartedAt, exp.EndedAt, exp.EndReason, t0)
	}

	acts := f.actions(actionlog.ExperimentStarted)
	if len(acts) != 1 {
		t.Fatalf("started actions = %d, want 1", len(acts))
	}
	if acts[0].CampaignID != c {
		t.Errorf("action CampaignID = %d, want %d", acts[0].CampaignID, c)
	}
	if gotID := int64(acts[0].Detail["experiment_id"].(float64)); gotID != exp.ID {
		t.Errorf("detail experiment_id = %d, want %d", gotID, exp.ID)
	}
	rawIDs, ok := acts[0].Detail["variant_ids"].([]any)
	if !ok || len(rawIDs) != 2 || int64(rawIDs[0].(float64)) != v1 || int64(rawIDs[1].(float64)) != v2 {
		t.Errorf("detail variant_ids = %#v, want [%d %d]", acts[0].Detail["variant_ids"], v1, v2)
	}
}

func TestChangedAnglesEndAndStartAgain(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	v1 := f.variant(c, "A", true)
	v2 := f.variant(c, "B", true)

	f.watch()
	first, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("first FindRunning = (%+v, %v, %v)", first, ok, err)
	}

	// Enrol, contact and settle leads during the first experiment so the
	// experiment.ended action carries their final counts.
	enr1, lead1 := f.enrol(c, v1, t0.Add(time.Hour))
	f.sent(enr1, lead1, t0.Add(2*time.Hour))
	f.inbound(lead1, "interested", t0.Add(24*time.Hour))
	enr2, lead2 := f.enrol(c, v2, t0.Add(time.Hour))
	f.sent(enr2, lead2, t0.Add(2*time.Hour))
	f.inbound(lead2, "stop", t0.Add(24*time.Hour))

	// Advance past SettleDays and add a third active angle.
	f.clock.Advance(20 * 24 * time.Hour)
	tEnd1 := f.clock.Now()
	v3 := f.variant(c, "C", true)
	f.watch()

	second, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("second FindRunning = (%+v, %v, %v)", second, ok, err)
	}
	if second.ID == first.ID || !slices.Equal(second.VariantIDs, []int64{v1, v2, v3}) {
		t.Fatalf("second experiment = %+v, want new id with [%d %d %d]", second, v1, v2, v3)
	}
	if !second.StartedAt.Equal(tEnd1) {
		t.Errorf("second.StartedAt = %v, want %v", second.StartedAt, tEnd1)
	}

	// Deactivate v2 so [v1, v3] remain: ends second and starts third.
	f.clock.Advance(2 * time.Hour)
	tEnd2 := f.clock.Now()
	f.setVariantActive(v2, false)
	f.watch()

	all := f.list()
	if len(all) != 3 {
		t.Fatalf("List len = %d, want 3: %+v", len(all), all)
	}
	// Running first, then ended, newest first.
	if !all[0].EndedAt.IsZero() || !slices.Equal(all[0].VariantIDs, []int64{v1, v3}) {
		t.Errorf("all[0] = %+v, want running [%d %d]", all[0], v1, v3)
	}
	if all[1].ID != second.ID || !all[1].EndedAt.Equal(tEnd2) || all[1].EndReason != "angles_changed" {
		t.Errorf("all[1] = %+v, want ended second at %v", all[1], tEnd2)
	}
	if all[2].ID != first.ID || !all[2].EndedAt.Equal(tEnd1) || all[2].EndReason != "angles_changed" {
		t.Errorf("all[2] = %+v, want ended first at %v", all[2], tEnd1)
	}

	ended := f.actions(actionlog.ExperimentEnded)
	if len(ended) != 2 {
		t.Fatalf("ended actions = %d, want 2", len(ended))
	}
	// Actions are newest first, so ended[1] is the first experiment's end.
	firstEnd := ended[1]
	if firstEnd.CampaignID != c || firstEnd.Detail["reason"] != "angles_changed" {
		t.Errorf("firstEnd = %+v", firstEnd)
	}
	if gotID := int64(firstEnd.Detail["experiment_id"].(float64)); gotID != first.ID {
		t.Errorf("firstEnd experiment_id = %d, want %d", gotID, first.ID)
	}
	arms, ok := firstEnd.Detail["arms"].([]any)
	if !ok || len(arms) != 2 {
		t.Fatalf("firstEnd arms = %#v, want 2 entries", firstEnd.Detail["arms"])
	}
	a0 := arms[0].(map[string]any)
	a1 := arms[1].(map[string]any)
	if int64(a0["variant_id"].(float64)) != v1 || int(a0["counted"].(float64)) != 1 ||
		int(a0["positive"].(float64)) != 1 || int(a0["stops"].(float64)) != 0 {
		t.Errorf("arm 0 detail = %#v, want variant %d counted 1 positive 1 stops 0", a0, v1)
	}
	if int64(a1["variant_id"].(float64)) != v2 || int(a1["counted"].(float64)) != 1 ||
		int(a1["positive"].(float64)) != 0 || int(a1["stops"].(float64)) != 1 {
		t.Errorf("arm 1 detail = %#v, want variant %d counted 1 positive 0 stops 1", a1, v2)
	}
}

func TestOneAngleLeftEndsTheExperiment(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	f.variant(c, "A", true)
	v2 := f.variant(c, "B", true)

	f.watch()
	f.clock.Advance(3 * time.Hour)
	endAt := f.clock.Now()
	f.setVariantActive(v2, false)
	f.watch()

	if _, ok, err := f.svc.FindRunning(t.Context(), c); err != nil || ok {
		t.Fatalf("FindRunning = (_, %v, %v), want false, nil", ok, err)
	}
	all := f.list()
	if len(all) != 1 || !all[0].EndedAt.Equal(endAt) || all[0].EndReason != "angles_changed" {
		t.Fatalf("List = %+v, want 1 ended experiment at %v", all, endAt)
	}
	if started := f.actions(actionlog.ExperimentStarted); len(started) != 1 {
		t.Errorf("started actions = %d, want 1", len(started))
	}
	if ended := f.actions(actionlog.ExperimentEnded); len(ended) != 1 {
		t.Errorf("ended actions = %d, want 1", len(ended))
	}
}

func TestPausingACampaignEndsNothing(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	f.variant(c, "A", true)
	f.variant(c, "B", true)

	f.watch()
	running, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("FindRunning = (%+v, %v, %v)", running, ok, err)
	}

	f.clock.Advance(2 * time.Hour)
	f.exec(`UPDATE campaigns SET status = 'paused' WHERE id = ?`, c)
	f.watch()

	after, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok || after.ID != running.ID {
		t.Fatalf("after pause FindRunning = (%+v, %v, %v), want experiment %d still running", after, ok, err, running.ID)
	}
	if ended := f.actions(actionlog.ExperimentEnded); len(ended) != 0 {
		t.Errorf("ended actions = %d, want 0", len(ended))
	}
}

func TestWatchTwiceChangesNothing(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	f.variant(c, "A", true)
	f.variant(c, "B", true)

	f.watch()
	beforeExps := f.list()
	beforeActs := f.actions()

	f.clock.Advance(time.Hour)
	f.watch()

	afterExps := f.list()
	afterActs := f.actions()
	if len(afterExps) != len(beforeExps) || afterExps[0].ID != beforeExps[0].ID ||
		!afterExps[0].StartedAt.Equal(beforeExps[0].StartedAt) || !afterExps[0].EndedAt.IsZero() {
		t.Fatalf("experiments changed on second watch:\nbefore: %+v\nafter:  %+v", beforeExps, afterExps)
	}
	if len(afterActs) != len(beforeActs) {
		t.Fatalf("second watch wrote actions: before %d, after %d", len(beforeActs), len(afterActs))
	}
}

func TestExperimentChangesNothingElse(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Dentists", "active")
	f.exec(`UPDATE campaigns SET trust = 'trusted', trust_since_at = ? WHERE id = ?`, store.Ms(t0), c)
	v1 := f.variant(c, "A", true)
	v2 := f.variant(c, "B", true)
	f.exec(`INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, 1, 0, 'Say hello')`, c)
	enr, lead := f.enrol(c, v1, t0.Add(-24*time.Hour))
	f.sent(enr, lead, t0.Add(-23*time.Hour))
	f.exec(`INSERT INTO settings (key, value_json, updated_at) VALUES ('caps', '[{"channel":"email","action":"first_contact","per_day":10}]', 0)`)

	snapshot := func() map[string]string {
		tables := []struct {
			name, query string
		}{
			{"campaigns", `SELECT id, name, status, daily_cap, trust, trust_since_at FROM campaigns ORDER BY id`},
			{"variants", `SELECT id, campaign_id, name, brief, active FROM variants ORDER BY id`},
			{"steps", `SELECT id, campaign_id, step_no, offset_days, brief FROM campaign_steps ORDER BY id`},
			{"enrollments", `SELECT id, lead_id, campaign_id, variant_id, status, stop_reason, created_at FROM enrollments ORDER BY id`},
			{"messages", `SELECT id, lead_id, enrollment_id, status, sent_at FROM messages ORDER BY id`},
			{"settings", `SELECT key, value_json, updated_at FROM settings ORDER BY key`},
			{"approvals", `SELECT COUNT(*) FROM approval_items`},
			{"ledger", `SELECT COUNT(*) FROM send_ledger`},
		}
		out := make(map[string]string, len(tables))
		for _, tb := range tables {
			rows, err := f.db.QueryContext(t.Context(), tb.query)
			if err != nil {
				t.Fatalf("snapshot %s: %v", tb.name, err)
			}
			cols, _ := rows.Columns()
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			var buf string
			for rows.Next() {
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					t.Fatalf("scan %s: %v", tb.name, err)
				}
				for _, v := range vals {
					buf += "|" + fmt.Sprintf("%T:%v", v, v)
				}
				buf += "\n"
			}
			rows.Close()
			out[tb.name] = buf
		}
		return out
	}

	before := snapshot()
	f.watch()
	exp, ok, err := f.svc.FindRunning(t.Context(), c)
	if err != nil || !ok {
		t.Fatalf("FindRunning = (%+v, %v, %v)", exp, ok, err)
	}
	if _, err := f.svc.Outcome(t.Context(), exp); err != nil {
		t.Fatalf("Outcome: %v", err)
	}
	after := snapshot()

	for name, want := range before {
		if after[name] != want {
			t.Errorf("after start, table %s changed:\nbefore: %q\nafter:  %q", name, want, after[name])
		}
	}

	// Ending an experiment also changes nothing outside experiments and actions.
	f.setVariantActive(v2, false)
	beforeEnd := snapshot()
	f.clock.Advance(time.Hour)
	f.watch()
	afterEnd := snapshot()
	for name, want := range beforeEnd {
		if afterEnd[name] != want {
			t.Errorf("after end, table %s changed:\nbefore: %q\nafter:  %q", name, want, afterEnd[name])
		}
	}
}
