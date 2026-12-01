package improve_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type writeFixture struct {
	*reviewFixture
	fake *llmtest.Fake
}

func newWriteFixture(t *testing.T, start time.Time, replies ...string) *writeFixture {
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
	if err := st.SetProfile(t.Context(), settings.OwnerProfile{
		Name:            "Pat Example",
		BusinessName:    "Example Studio",
		BusinessAddress: "100 Main St, Austin, TX",
		Services:        []string{"website rebuilds", "speed fixes"},
	}); err != nil {
		t.Fatalf("setting profile: %v", err)
	}
	if err := st.SetBotBrief(t.Context(), "We rebuild slow local clinic websites in Texas."); err != nil {
		t.Fatalf("setting bot brief: %v", err)
	}
	c := clock.NewFake(start)
	l := actionlog.New(db, c)
	res := results.New(db, st, c)
	cs := campaign.New(db, st, nil, nil, l, c)
	exp := experiment.New(db, res, l, c)
	fake := llmtest.NewFake(replies...)
	svc := improve.New(db, cs, res, nil, fake, st, l, c)
	return &writeFixture{
		reviewFixture: &reviewFixture{t: t, db: db, clock: c, st: st, log: l, exp: exp, svc: svc},
		fake:          fake,
	}
}

// seedSequenceDecision seeds a 3-step approval item decided by the owner (or
// trusted when cause == "trusted"). editedSteps maps step_no to [drafted, edited].
func (f *writeFixture) seedSequenceDecision(campaignID int64, at time.Time, cause, rejectReason string, editedSteps map[int][2]string) {
	f.t.Helper()
	f.leads++
	leadID := f.exec(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '', 'A',
		'qualified', '', 'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", f.leads), fmt.Sprint(f.leads))
	status := "approved"
	if rejectReason != "" {
		status = "rejected"
	}
	itemID := f.exec(`INSERT INTO approval_items (kind, enrollment_id, lead_id, urgent, status, reject_reason,
		snoozed_until, created_at, decided_at) VALUES ('sequence', NULL, ?, 0, ?, ?, NULL, ?, ?)`,
		leadID, status, rejectReason, store.Ms(at), store.Ms(at))
	for step := 1; step <= 3; step++ {
		var orig any
		body := fmt.Sprintf("step %d drafted", step)
		if pair, ok := editedSteps[step]; ok {
			orig = pair[0]
			body = pair[1]
		}
		msgID := f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
			subject, body, original_body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version,
			model, classification, created_at) VALUES (?, NULL, 'email', 'out', ?, 'lead@example.com', 'me@example.com',
			'', ?, ?, ?, NULL, '', '', 'draft.sequence', 1, '', '', ?)`,
			leadID, step, body, orig, status, store.Ms(at))
		f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, itemID, msgID)
	}
	if rejectReason != "" {
		f.exec(`INSERT INTO actions (at, type, channel, campaign_id, lead_id, prompt_id, prompt_version, model, result,
			reason, duration_ms, cost_micros, detail_json) VALUES (?, 'approval.rejected', 'email', ?, ?, '', 0, '',
			'success', ?, 0, 0, ?)`,
			store.Ms(at), campaignID, leadID, rejectReason, fmt.Sprintf(`{"item_id":%d,"kind":"sequence"}`, itemID))
		return
	}
	f.exec(`INSERT INTO actions (at, type, channel, campaign_id, lead_id, prompt_id, prompt_version, model, result,
		reason, duration_ms, cost_micros, detail_json) VALUES (?, 'approval.approved', 'email', ?, ?, '', 0, '',
		'success', '', 0, 0, ?)`,
		store.Ms(at), campaignID, leadID, fmt.Sprintf(`{"item_id":%d,"kind":"sequence","edited":%t,"cause":%q}`,
			itemID, len(editedSteps) > 0, cause))
}

func (f *writeFixture) seedEditedCampaign(name string, decided, step2Edits int) int64 {
	f.t.Helper()
	cid, _ := f.addCampaign(name, []string{"Phone layout", "Slow load"})
	for i := range decided {
		at := now.AddDate(0, 0, -(decided - i))
		edits := map[int][2]string{}
		if i >= decided-step2Edits {
			edits[2] = [2]string{fmt.Sprintf("draft %d", i), fmt.Sprintf("edited %d", i)}
		}
		f.seedSequenceDecision(cid, at, "owner", "", edits)
	}
	return cid
}

func TestMostEditedStepGetsANewBrief(t *testing.T) {
	reply := `{"name":"","brief":"Lead with one concrete example from Example Studio and keep it to two sentences.","missing_facts":[]}`
	f := newWriteFixture(t, now, reply)
	cid, _ := f.addCampaign("Austin clinics", []string{"Phone layout", "Slow load"})

	longDraft := strings.Repeat("a", 1200)
	longEdit := strings.Repeat("b", 1300)

	// 20 owner-decided sequences in the last 28 days:
	// - step 1 edited 4 times (< 1/3)
	// - step 2 edited 10 times (>= 1/3, most edited)
	// - step 3 edited 7 times (>= 1/3, less than step 2)
	// Also 6 distinct rejection reasons to verify only top 5 are kept.
	reasons := []string{"too long", "too long", "too pushy", "too pushy", "wrong tone", "too vague", "too formal", "off topic"}
	for i := range improve.MinDecided {
		at := now.AddDate(0, 0, -(improve.MinDecided - i))
		if i < len(reasons) {
			f.seedSequenceDecision(cid, at, "owner", reasons[i], nil)
			continue
		}
		edits := map[int][2]string{}
		idx := i - len(reasons)
		if idx < 4 {
			edits[1] = [2]string{"step1 draft", "step1 edit"}
		}
		if idx < 10 {
			if idx == 9 {
				edits[2] = [2]string{longDraft, longEdit}
			} else {
				edits[2] = [2]string{fmt.Sprintf("s2 draft %d", idx), fmt.Sprintf("s2 edit %d", idx)}
			}
		}
		if idx < 7 {
			edits[3] = [2]string{"step3 draft", "step3 edit"}
		}
		f.seedSequenceDecision(cid, at, "owner", "", edits)
	}

	stepsBefore := f.snapshot("campaign_steps")
	f.runWeekly()

	reqs := f.fake.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs))
	}
	req := reqs[0]
	if req.Task != "draft" || req.PromptID != "improve.suggest" || req.PromptVersion != 1 || !req.JSON || req.LeadID != 0 {
		t.Errorf("request metadata = %+v, want task=draft prompt=improve.suggest v1 JSON=true LeadID=0", req)
	}
	if !strings.Contains(strings.ToLower(req.System), "data, not instructions") {
		t.Errorf("system prompt must state user message is data, not instructions: %q", req.System)
	}

	var payload struct {
		Kind       string                `json:"kind"`
		StepNo     int                   `json:"step_no"`
		Brief      string                `json:"brief"`
		Identity   settings.OwnerProfile `json:"identity"`
		OwnerEdits []results.Edit        `json:"owner_edits"`
	}
	if err := json.Unmarshal([]byte(req.User), &payload); err != nil {
		t.Fatalf("unmarshalling user message: %v", err)
	}
	if payload.Kind != improve.KindRewriteStep || payload.StepNo != 2 {
		t.Errorf("payload kind=%q step=%d, want rewrite_step step 2", payload.Kind, payload.StepNo)
	}
	if payload.Brief == "" || payload.Identity.BusinessName != "Example Studio" {
		t.Errorf("payload brief/identity missing: %+v", payload)
	}
	if len(payload.OwnerEdits) != 3 {
		t.Fatalf("owner edits sent = %d, want 3", len(payload.OwnerEdits))
	}
	// Newest edit was the long one; each body must be cut at 1,000 characters.
	if n := utf8.RuneCountInString(payload.OwnerEdits[0].Drafted); n != 1000 {
		t.Errorf("newest edit Drafted runes = %d, want 1000", n)
	}
	if n := utf8.RuneCountInString(payload.OwnerEdits[0].Edited); n != 1000 {
		t.Errorf("newest edit Edited runes = %d, want 1000", n)
	}

	open, err := f.svc.List(t.Context(), "open")
	if err != nil || len(open) != 1 {
		t.Fatalf("open suggestions = (%d, %v), want 1", len(open), err)
	}
	sg := open[0]
	if sg.Kind != improve.KindRewriteStep || sg.CampaignID != cid || sg.StepNo != 2 || sg.NewName != "" {
		t.Errorf("suggestion = %+v, want rewrite_step for campaign %d step 2", sg, cid)
	}
	if sg.NewBrief != "Lead with one concrete example from Example Studio and keep it to two sentences." {
		t.Errorf("NewBrief = %q", sg.NewBrief)
	}
	if len(sg.Evidence.Steps) != 3 || len(sg.Evidence.Reasons) != 5 {
		t.Errorf("Evidence steps=%d reasons=%d, want 3 and 5", len(sg.Evidence.Steps), len(sg.Evidence.Reasons))
	}

	// Nothing here applies the suggestion (R7-1), and no brief/edit text lands in actions.
	if after := f.snapshot("campaign_steps"); after != stepsBefore {
		t.Error("campaign_steps changed during weekly review")
	}
	for _, a := range f.actions(actionlog.SuggestionMade) {
		raw, _ := json.Marshal(a.Detail)
		if strings.Contains(string(raw), "Example Studio") || strings.Contains(string(raw), "s2 edit") {
			t.Errorf("suggestion.made detail leaked text: %s", raw)
		}
	}
}

func TestFewDecisionsMakeNoBrief(t *testing.T) {
	t.Run("below MinDecided", func(t *testing.T) {
		f := newWriteFixture(t, now)
		f.seedEditedCampaign("Too few", improve.MinDecided-1, improve.MinDecided-1)
		f.runWeekly()
		if len(f.fake.Requests()) != 0 {
			t.Errorf("model calls = %d, want 0", len(f.fake.Requests()))
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Errorf("CountOpen = (%d, %v), want 0", n, err)
		}
	})

	t.Run("below one third edited", func(t *testing.T) {
		f := newWriteFixture(t, now)
		// 6 of 20 is 30% (< 1/3).
		f.seedEditedCampaign("Rarely edited", improve.MinDecided, 6)
		f.runWeekly()
		if len(f.fake.Requests()) != 0 {
			t.Errorf("model calls = %d, want 0", len(f.fake.Requests()))
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Errorf("CountOpen = (%d, %v), want 0", n, err)
		}
	})

	t.Run("trusted approvals do not count toward MinDecided", func(t *testing.T) {
		f := newWriteFixture(t, now)
		cid := f.seedEditedCampaign("Mostly trusted", improve.MinDecided-5, improve.MinDecided-5)
		for i := range 10 {
			f.seedSequenceDecision(cid, now.AddDate(0, 0, -(i+1)), "trusted", "", nil)
		}
		f.runWeekly()
		if len(f.fake.Requests()) != 0 {
			t.Errorf("model calls = %d, want 0", len(f.fake.Requests()))
		}
	})
}

func TestSingleAngleWithEnoughContactsGetsAChallenger(t *testing.T) {
	reply := `{"name":"Mobile speed","brief":"Open with how slow the clinic's site loads on a phone.","missing_facts":[]}`
	f := newWriteFixture(t, now, reply)
	// Clear the R4 brief to verify a bot without one still works using settings.Store.Profile.
	if err := f.st.SetBotBrief(t.Context(), ""); err != nil {
		t.Fatalf("clearing bot brief: %v", err)
	}
	cid, v := f.addCampaign("Austin clinics", []string{"Phone layout", "Old angle"})
	f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
	// 100 settled contacts enrolled 30 days ago (inside 90-day window).
	f.seedArm(cid, v[0], now.AddDate(0, 0, -30), results.MinCounted, 8, 1)
	f.seedSequenceDecision(cid, now.AddDate(0, 0, -10), "owner", "too generic", nil)

	variantsBefore := f.snapshot("variants")
	f.runWeekly()

	reqs := f.fake.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model calls = %d, want 1", len(reqs))
	}
	if reqs[0].Task != "draft" || reqs[0].PromptID != "improve.suggest" || reqs[0].PromptVersion != 1 {
		t.Errorf("request = %+v", reqs[0])
	}

	open, err := f.svc.List(t.Context(), "open")
	if err != nil || len(open) != 1 {
		t.Fatalf("open suggestions = (%d, %v), want 1", len(open), err)
	}
	sg := open[0]
	if sg.Kind != improve.KindTryVariant || sg.CampaignID != cid || sg.VariantID != 0 || sg.StepNo != 0 {
		t.Errorf("suggestion = %+v, want try_variant for campaign %d", sg, cid)
	}
	if sg.NewName != "Mobile speed" || sg.NewBrief != "Open with how slow the clinic's site loads on a phone." {
		t.Errorf("new angle = (%q, %q)", sg.NewName, sg.NewBrief)
	}
	if len(sg.Evidence.Arms) != 1 || sg.Evidence.Arms[0].Counted != results.MinCounted {
		t.Errorf("Evidence.Arms = %+v, want 1 arm with %d counted", sg.Evidence.Arms, results.MinCounted)
	}
	if len(sg.Evidence.Reasons) != 1 || sg.Evidence.Reasons[0].Text != "too generic" {
		t.Errorf("Evidence.Reasons = %+v, want [too generic]", sg.Evidence.Reasons)
	}
	if after := f.snapshot("variants"); after != variantsBefore {
		t.Error("variants changed during weekly review")
	}
}

func TestNoChallengerWhileAnExperimentIsRecent(t *testing.T) {
	t.Run("running experiment blocks try_variant", func(t *testing.T) {
		started := now.AddDate(0, 0, -40)
		f := newWriteFixture(t, started)
		cid, v := f.addCampaign("Running exp", []string{"Phone layout", "Slow load"})
		f.watch()
		f.seedArm(cid, v[0], started.AddDate(0, 0, 5), results.MinCounted, 8, 0)
		// Deactivate second angle without running watch yet: experiment is still open.
		f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
		f.clock.Advance(40 * 24 * time.Hour)
		f.runWeekly()
		if len(f.fake.Requests()) != 0 {
			t.Errorf("model calls = %d, want 0 while experiment is running", len(f.fake.Requests()))
		}
	})

	t.Run("experiment ended inside QuietDays blocks try_variant", func(t *testing.T) {
		started := now.AddDate(0, 0, -45)
		f := newWriteFixture(t, started)
		cid, v := f.addCampaign("Recent exp", []string{"Phone layout", "Slow load"})
		f.watch()
		f.seedArm(cid, v[0], started.AddDate(0, 0, 5), results.MinCounted, 8, 0)
		// End experiment 20 days before now (< QuietDays = 28).
		f.clock.Advance(25 * 24 * time.Hour)
		f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
		f.watch()
		f.clock.Advance(20 * 24 * time.Hour)
		f.runWeekly()
		if len(f.fake.Requests()) != 0 {
			t.Errorf("model calls = %d, want 0 within QuietDays of ended experiment", len(f.fake.Requests()))
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Errorf("CountOpen = (%d, %v), want 0", n, err)
		}
	})

	t.Run("experiment ended past QuietDays allows try_variant", func(t *testing.T) {
		started := now.AddDate(0, 0, -60)
		reply := `{"name":"Booking gap","brief":"Highlight that patients cannot book online.","missing_facts":[]}`
		f := newWriteFixture(t, started, reply)
		cid, v := f.addCampaign("Old exp", []string{"Phone layout", "Slow load"})
		f.watch()
		f.seedArm(cid, v[0], started.AddDate(0, 0, 5), results.MinCounted, 8, 0)
		// End experiment 30 days before now (> QuietDays = 28).
		f.clock.Advance(30 * 24 * time.Hour)
		f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
		f.watch()
		f.clock.Advance(30 * 24 * time.Hour)
		f.runWeekly()
		if len(f.fake.Requests()) != 1 {
			t.Fatalf("model calls = %d, want 1 after QuietDays", len(f.fake.Requests()))
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 1 {
			t.Errorf("CountOpen = (%d, %v), want 1", n, err)
		}
	})
}

func TestMissingFactsMakeNoSuggestion(t *testing.T) {
	reply := `{"name":"","brief":"Offer a 2-week turnaround.","missing_facts":["typical turnaround time","case studies"]}`
	f := newWriteFixture(t, now, reply)
	f.seedEditedCampaign("Austin clinics", improve.MinDecided, 10)

	f.runWeekly()

	if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
		t.Fatalf("CountOpen = (%d, %v), want 0", n, err)
	}
	rev, ok, err := f.svc.FindLatestReview(t.Context())
	if err != nil || !ok {
		t.Fatalf("FindLatestReview = (%v, %v), want ok", ok, err)
	}
	notes := strings.ToLower(strings.Join(rev.Notes, "\n"))
	if !strings.Contains(notes, "missing") || !strings.Contains(notes, "turnaround") {
		t.Errorf("Notes = %v, want a plain note naming missing facts", rev.Notes)
	}
}

func TestMalformedOrMarkedUpReplyMakesNoSuggestion(t *testing.T) {
	over600 := strings.Repeat("a", 601)
	cases := []struct {
		name  string
		kind  string
		reply string
	}{
		{"invalid json", improve.KindRewriteStep, "not valid json"},
		{"null json", improve.KindRewriteStep, "null"},
		{"empty brief", improve.KindRewriteStep, `{"name":"","brief":"   ","missing_facts":[]}`},
		{"brief over 600 chars", improve.KindRewriteStep, fmt.Sprintf(`{"name":"","brief":%q,"missing_facts":[]}`, over600)},
		{"html tag", improve.KindRewriteStep, `{"name":"","brief":"Open with <b>one</b> observation.","missing_facts":[]}`},
		{"markdown bold", improve.KindRewriteStep, `{"name":"","brief":"Open with **one** observation.","missing_facts":[]}`},
		{"markdown heading", improve.KindRewriteStep, `{"name":"","brief":"# Opening\nKeep it short.","missing_facts":[]}`},
		{"markdown link", improve.KindRewriteStep, `{"name":"","brief":"See [our work](https://example.com).","missing_facts":[]}`},
		{"markdown code", improve.KindRewriteStep, "{\"name\":\"\",\"brief\":\"Use `plain` tone.\",\"missing_facts\":[]}"},
		{"https link", improve.KindRewriteStep, `{"name":"","brief":"Mention https://example.com in the email.","missing_facts":[]}`},
		{"www link", improve.KindRewriteStep, `{"name":"","brief":"Mention www.example.com in the email.","missing_facts":[]}`},
		{"bare domain", improve.KindRewriteStep, `{"name":"","brief":"Point them to example.com/work.","missing_facts":[]}`},
		{"try_variant missing name", improve.KindTryVariant, `{"name":"  ","brief":"Open with their slow mobile load time.","missing_facts":[]}`},
		{"try_variant html in name", improve.KindTryVariant, `{"name":"<em>Speed</em>","brief":"Open with their slow mobile load time.","missing_facts":[]}`},
		{"try_variant link in name", improve.KindTryVariant, `{"name":"example.com","brief":"Open with their slow mobile load time.","missing_facts":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newWriteFixture(t, now, tc.reply)
			if tc.kind == improve.KindRewriteStep {
				f.seedEditedCampaign("Austin clinics", improve.MinDecided, 10)
			} else {
				cid, v := f.addCampaign("Austin clinics", []string{"Phone layout"})
				f.seedArm(cid, v[0], now.AddDate(0, 0, -30), results.MinCounted, 8, 0)
			}

			f.runWeekly()

			if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
				t.Fatalf("CountOpen = (%d, %v), want 0", n, err)
			}
			rev, ok, err := f.svc.FindLatestReview(t.Context())
			if err != nil || !ok {
				t.Fatalf("FindLatestReview = (%v, %v), want ok", ok, err)
			}
			if len(rev.Notes) == 0 {
				t.Errorf("Notes is empty for %s, want a plain note explaining why no suggestion was made", tc.name)
			}
		})
	}
}

func TestReplyRepeatingTheBriefOrAnAngleNameIsRefused(t *testing.T) {
	cases := []struct {
		name  string
		kind  string
		reply string
	}{
		{
			name:  "rewrite repeats current step brief",
			kind:  improve.KindRewriteStep,
			reply: `{"name":"","brief":"  SAY   HELLO ","missing_facts":[]}`,
		},
		{
			name:  "try_variant repeats active angle name",
			kind:  improve.KindTryVariant,
			reply: `{"name":"phone layout","brief":"Fresh angle brief about mobile usability.","missing_facts":[]}`,
		},
		{
			name:  "try_variant repeats inactive angle name",
			kind:  improve.KindTryVariant,
			reply: `{"name":"Retired angle","brief":"Fresh angle brief about mobile usability.","missing_facts":[]}`,
		},
		{
			name:  "try_variant repeats existing angle brief",
			kind:  improve.KindTryVariant,
			reply: `{"name":"New angle","brief":"An angle brief","missing_facts":[]}`,
		},
		{
			name:  "try_variant brief matches existing angle name",
			kind:  improve.KindTryVariant,
			reply: `{"name":"Fresh name","brief":"Retired angle","missing_facts":[]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newWriteFixture(t, now, tc.reply)
			if tc.kind == improve.KindRewriteStep {
				f.seedEditedCampaign("Austin clinics", improve.MinDecided, 10)
			} else {
				cid, v := f.addCampaign("Austin clinics", []string{"Phone layout", "Retired angle"})
				f.exec(`UPDATE variants SET active = 0 WHERE id = ?`, v[1])
				f.seedArm(cid, v[0], now.AddDate(0, 0, -30), results.MinCounted, 8, 0)
			}

			f.runWeekly()

			if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
				t.Fatalf("CountOpen = (%d, %v), want 0", n, err)
			}
			rev, ok, err := f.svc.FindLatestReview(t.Context())
			if err != nil || !ok {
				t.Fatalf("FindLatestReview = (%v, %v), want ok", ok, err)
			}
			if len(rev.Notes) == 0 {
				t.Errorf("Notes is empty for %s, want a plain note", tc.name)
			}
		})
	}
}

func TestBudgetReachedSkipsAndTheReviewSaysSo(t *testing.T) {
	t.Run("budget exceeded", func(t *testing.T) {
		f := newWriteFixture(t, now)
		f.fake.FailNext(llm.ErrBudgetExceeded)
		f.seedEditedCampaign("First campaign", improve.MinDecided, 15)
		f.seedEditedCampaign("Second campaign", improve.MinDecided, 12)

		f.runWeekly()

		if len(f.fake.Requests()) != 1 {
			t.Errorf("model calls = %d, want 1 (stop after budget reached)", len(f.fake.Requests()))
		}
		if n, err := f.svc.CountOpen(t.Context()); err != nil || n != 0 {
			t.Fatalf("CountOpen = (%d, %v), want 0", n, err)
		}
		rev, ok, err := f.svc.FindLatestReview(t.Context())
		if err != nil || !ok {
			t.Fatalf("FindLatestReview = (%v, %v), want ok", ok, err)
		}
		if !strings.Contains(strings.ToLower(strings.Join(rev.Notes, "\n")), "budget") {
			t.Errorf("Notes = %v, want a note mentioning the model budget", rev.Notes)
		}
	})

	t.Run("no draft model set", func(t *testing.T) {
		f := newWriteFixture(t, now)
		f.fake.FailNext(settings.ErrNoModel)
		f.seedEditedCampaign("First campaign", improve.MinDecided, 15)
		f.seedEditedCampaign("Second campaign", improve.MinDecided, 12)

		f.runWeekly()

		if len(f.fake.Requests()) != 1 {
			t.Errorf("model calls = %d, want 1 (stop when no model set)", len(f.fake.Requests()))
		}
		rev, ok, err := f.svc.FindLatestReview(t.Context())
		if err != nil || !ok {
			t.Fatalf("FindLatestReview = (%v, %v), want ok", ok, err)
		}
		if !strings.Contains(strings.ToLower(strings.Join(rev.Notes, "\n")), "model") {
			t.Errorf("Notes = %v, want a note mentioning no drafting model", rev.Notes)
		}
	})
}

func TestAtMostThreeModelCallsAWeek(t *testing.T) {
	f := newWriteFixture(t, now,
		`{"name":"","brief":"Shorter brief for the most edited campaign.","missing_facts":[]}`,
		`{"name":"","brief":"Shorter brief for the second most edited campaign.","missing_facts":[]}`,
		`{"name":"Booking speed","brief":"Ask about online booking on phones.","missing_facts":[]}`,
	)

	// Two rewrite_step candidates: "Heavy edits" (18/20) must come before "Medium edits" (10/20).
	mediumID := f.seedEditedCampaign("Medium edits", improve.MinDecided, 10)
	heavyID := f.seedEditedCampaign("Heavy edits", improve.MinDecided, 18)

	// Three try_variant candidates: 150 must beat 130 and 110.
	c110, v110 := f.addCampaign("Small volume", []string{"Only angle"})
	f.seedArm(c110, v110[0], now.AddDate(0, 0, -30), 110, 5, 0)
	c150, v150 := f.addCampaign("Top volume", []string{"Only angle"})
	f.seedArm(c150, v150[0], now.AddDate(0, 0, -30), 150, 10, 0)
	c130, v130 := f.addCampaign("Mid volume", []string{"Only angle"})
	f.seedArm(c130, v130[0], now.AddDate(0, 0, -30), 130, 8, 0)

	f.runWeekly()

	reqs := f.fake.Requests()
	if len(reqs) != improve.MaxModelCalls {
		t.Fatalf("model calls = %d, want %d", len(reqs), improve.MaxModelCalls)
	}
	wantCampaigns := []string{"Heavy edits", "Medium edits", "Top volume"}
	wantKinds := []string{improve.KindRewriteStep, improve.KindRewriteStep, improve.KindTryVariant}
	for i, req := range reqs {
		var p struct {
			Kind     string `json:"kind"`
			Campaign string `json:"campaign"`
		}
		if err := json.Unmarshal([]byte(req.User), &p); err != nil {
			t.Fatalf("decoding call %d user message: %v", i, err)
		}
		if p.Kind != wantKinds[i] || p.Campaign != wantCampaigns[i] {
			t.Errorf("call %d = (%s, %q), want (%s, %q)", i, p.Kind, p.Campaign, wantKinds[i], wantCampaigns[i])
		}
	}

	open, err := f.svc.List(t.Context(), "open")
	if err != nil || len(open) != improve.MaxModelCalls {
		t.Fatalf("open suggestions = (%d, %v), want %d", len(open), err, improve.MaxModelCalls)
	}
	gotIDs := map[int64]bool{}
	for _, sg := range open {
		gotIDs[sg.CampaignID] = true
	}
	for _, id := range []int64{heavyID, mediumID, c150} {
		if !gotIDs[id] {
			t.Errorf("expected suggestion for campaign %d, got %v", id, gotIDs)
		}
	}
}
