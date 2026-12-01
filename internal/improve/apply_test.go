package improve_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestApplyToACampaignWithoutAStrategyUsesSave(t *testing.T) {
	f := newApplyFixture(t)
	c, v := f.newCampaign("A", "B")
	id := f.mustSave(retire(c, v[0], v[1]))
	before, steps, _ := f.get(c)

	f.mustApply(id)

	after, stepsAfter, variants := f.get(c)
	if got := activeNames(variants); !slices.Equal(got, []string{"A"}) {
		t.Errorf("active angles = %q, want only A", got)
	}
	if !slices.Equal(stepsAfter, steps) || after.Name != before.Name || after.DailyCap != before.DailyCap {
		t.Errorf("campaign = %+v with steps %+v, want everything but the angle as it was", after, stepsAfter)
	}
	if got := f.status(id); got != "applied" {
		t.Errorf("status = %s, want applied", got)
	}
	applied := f.actions(actionlog.SuggestionApplied)
	if len(applied) != 1 || applied[0].CampaignID != c || applied[0].VariantID != v[1] ||
		applied[0].Detail["suggestion_id"] != float64(id) || applied[0].Detail["kind"] != improve.KindRetireVariant ||
		applied[0].Detail["through"] != "campaign" {
		t.Errorf("suggestion.applied = %+v, want one through campaign", applied)
	}
	if n := f.versions(); n != 0 {
		t.Errorf("%d strategy versions, want none", n)
	}
}

func TestApplyTryVariantAddsAnAngle(t *testing.T) {
	t.Run("campaign", func(t *testing.T) {
		f := newApplyFixture(t)
		c, v := f.newCampaign("A")
		f.mustApply(f.mustSave(try(c, v[0], "Delivery")))

		_, _, variants := f.get(c)
		want := []campaign.Variant{
			{ID: v[0], CampaignID: c, Name: "A", Brief: "the A angle", Active: true},
			{ID: variants[len(variants)-1].ID, CampaignID: c, Name: "Delivery", Brief: "lead with the delivery times",
				Active: true},
		}
		if !slices.Equal(variants, want) {
			t.Errorf("variants = %+v, want A and the new active Delivery", variants)
		}
	})
	t.Run("strategy", func(t *testing.T) {
		f := newApplyFixture(t)
		c, v := f.strategyCampaign(sectionOf("Open with the hours lost"))
		first := f.approved()
		f.mustApply(f.mustSave(try(c, v[0], "Delivery")))

		got := f.approved()
		want := first.Sections[0]
		want.Angles = []string{"Open with the hours lost", "lead with the delivery times"}
		if got.Origin != "owner" || got.BasedOn != first.ID || !reflect.DeepEqual(got.Sections, []strategy.Section{want}) {
			t.Errorf("approved = %+v, want the owner's version of %d with the new brief as a second angle", got, first.ID)
		}
		f.run()
		if _, _, variants := f.get(c); !slices.Equal(activeNames(variants), want.Angles) {
			t.Errorf("active angles = %q, want %q", activeNames(variants), want.Angles)
		}
	})
}

func TestApplyRewriteStepChangesOnlyThatBrief(t *testing.T) {
	t.Run("campaign", func(t *testing.T) {
		f := newApplyFixture(t)
		c, _ := f.newCampaign("A")
		_, steps, variants := f.get(c)
		f.mustApply(f.mustSave(rewrite(c)))

		_, stepsAfter, variantsAfter := f.get(c)
		want := slices.Clone(steps)
		want[1].Brief = "ask one short question"
		if !slices.EqualFunc(stepsAfter, want, sameStep) {
			t.Errorf("steps = %+v, want only step 2's brief changed", stepsAfter)
		}
		if !slices.Equal(variantsAfter, variants) {
			t.Errorf("variants = %+v, want them as they were", variantsAfter)
		}
	})
	t.Run("strategy", func(t *testing.T) {
		f := newApplyFixture(t)
		c, _ := f.strategyCampaign(sectionOf("Open with the hours lost"))
		first := f.approved()
		f.mustApply(f.mustSave(rewrite(c)))

		want := first.Sections[0]
		want.Steps = slices.Clone(want.Steps)
		want.Steps[1].Brief = "ask one short question"
		if got := f.approved(); got.BasedOn != first.ID || !reflect.DeepEqual(got.Sections, []strategy.Section{want}) {
			t.Errorf("approved = %+v, want %d's section with only step 2's brief changed", got, first.ID)
		}
		f.run()
		if _, steps, _ := f.get(c); steps[1].Brief != "ask one short question" || steps[0].Brief != want.Steps[0].Brief {
			t.Errorf("steps = %+v, want only step 2's brief changed", steps)
		}
	})
}

func TestAppliedChangeReturnsCampaignToReviewAll(t *testing.T) {
	for _, through := range []string{"campaign", "strategy"} {
		t.Run(through, func(t *testing.T) {
			f := newApplyFixture(t)
			c, _ := f.newCampaign("A")
			if through == "strategy" {
				c, _ = f.strategyCampaign(sectionOf("Open with the hours lost"))
			}
			f.exec(`UPDATE campaigns SET trust = 'trusted' WHERE id = ?`, c)

			f.mustApply(f.mustSave(rewrite(c)))
			f.run()

			if got := f.dump(`SELECT trust FROM campaigns WHERE id = ?`, c); got != "review_all\n" {
				t.Errorf("trust = %q, want review_all", got)
			}
			if got := f.actions(actionlog.SuggestionApplied); len(got) != 1 || got[0].Detail["through"] != through {
				t.Errorf("suggestion.applied = %+v, want one through %s", got, through)
			}
		})
	}
}

func TestApprovedSequencesFinishAsApproved(t *testing.T) {
	f := newApplyFixture(t)
	c, v := f.newCampaign("A", "B")
	lead := f.exec(`INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', 'Clinic', 'https://clinic.example.com',
		'clinic.example.com', 'US', 'Austin', 'B', 'contacted', 70, '', 'manual', 'clinic', 0, 0)`)
	enrollment := f.exec(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason, created_at,
		updated_at) VALUES (?, ?, ?, 'active', '', 0, 0)`, lead, c, v[1])
	item := f.exec(`INSERT INTO approval_items (kind, enrollment_id, lead_id, urgent, status, reject_reason,
		created_at, decided_at) VALUES ('sequence', ?, ?, 0, 'approved', '', 0, 0)`, enrollment, lead)
	for step, status := range map[int]string{1: "sent", 2: "scheduled", 3: "scheduled"} {
		msg := f.exec(`INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr,
			subject, body, status, scheduled_at, external_id, in_reply_to, prompt_id, prompt_version, model,
			classification, created_at) VALUES (?, ?, 'email', 'out', ?, 'office@clinic.example.com',
			'owner@example.com', 'Your booking page', 'Written from the B angle', ?, ?, '', '', 'sequence', 1, 'm', '', 0)`,
			lead, enrollment, step, status, step*1000)
		f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, item, msg)
	}
	before := f.dump(`SELECT * FROM enrollments`) + f.dump(`SELECT * FROM approval_items`) +
		f.dump(`SELECT * FROM messages ORDER BY id`)

	f.mustApply(f.mustSave(retire(c, v[0], v[1])))

	after := f.dump(`SELECT * FROM enrollments`) + f.dump(`SELECT * FROM approval_items`) +
		f.dump(`SELECT * FROM messages ORDER BY id`)
	if after != before {
		t.Errorf("after Apply:\n%s\nwant the approved sequence as it was:\n%s", after, before)
	}
	if _, _, variants := f.get(c); !slices.Equal(activeNames(variants), []string{"A"}) {
		t.Errorf("active angles = %q, want only A for new leads", activeNames(variants))
	}
}

func TestApplyRefusesStaleAndMarksIt(t *testing.T) {
	addVariant := func(name string, active bool) func(*campaign.Campaign, []campaign.Step, []campaign.Variant) []campaign.Variant {
		return func(_ *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
			return append(vs, campaign.Variant{Name: name, Brief: "added by hand", Active: active})
		}
	}
	cases := []struct {
		name  string
		angle []string
		sg    func(c int64, v []int64) improve.Suggestion
		edit  func(*campaign.Campaign, []campaign.Step, []campaign.Variant) []campaign.Variant
	}{
		{"an angle's brief changed", []string{"A", "B"}, func(c int64, v []int64) improve.Suggestion { return retire(c, v[0], v[1]) },
			func(_ *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				vs[0].Brief = "a sharper A"
				return vs
			}},
		{"an angle was added", []string{"A"}, func(c int64, v []int64) improve.Suggestion { return try(c, v[0], "Delivery") },
			addVariant("C", true)},
		{"the new name was taken since", []string{"A"},
			func(c int64, v []int64) improve.Suggestion { return try(c, v[0], "Delivery") }, addVariant("delivery", false)},
		{"the new brief was taken as a name since", []string{"A"},
			func(c int64, v []int64) improve.Suggestion { return try(c, v[0], "Delivery") },
			addVariant("lead with the delivery times", false)},
		{"the step's brief changed", []string{"A"}, func(c int64, _ []int64) improve.Suggestion { return rewrite(c) },
			func(_ *campaign.Campaign, steps []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				steps[1].Brief = "Share two examples."
				return vs
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newApplyFixture(t)
			c, v := f.newCampaign(tc.angle...)
			sg := tc.sg(c, v)
			id := f.mustSave(sg)
			f.handEdit(c, tc.edit)
			campaignBefore := f.dump(`SELECT * FROM campaigns`) + f.dump(`SELECT * FROM campaign_steps`) +
				f.dump(`SELECT * FROM variants`)

			if err := f.apply(id); !errors.Is(err, improve.ErrStale) {
				t.Fatalf("Apply = %v, want ErrStale", err)
			}

			campaignAfter := f.dump(`SELECT * FROM campaigns`) + f.dump(`SELECT * FROM campaign_steps`) +
				f.dump(`SELECT * FROM variants`)
			if campaignAfter != campaignBefore {
				t.Errorf("campaign after a stale Apply:\n%s\nwant it unchanged:\n%s", campaignAfter, campaignBefore)
			}
			if got := f.status(id); got != "stale" {
				t.Errorf("status = %s, want stale", got)
			}
			stale := f.actions(actionlog.SuggestionStale)
			if len(stale) != 1 || stale[0].CampaignID != c || stale[0].Detail["suggestion_id"] != float64(id) ||
				stale[0].Detail["kind"] != sg.Kind {
				t.Errorf("suggestion.stale = %+v, want one naming the suggestion", stale)
			}
			if err := f.apply(id); !errors.Is(err, improve.ErrNotOpen) {
				t.Errorf("Apply of a stale suggestion = %v, want ErrNotOpen", err)
			}
		})
	}
}

func TestDismissedCannotBeApplied(t *testing.T) {
	f := newApplyFixture(t)
	c, v := f.newCampaign("A", "B")
	id := f.mustSave(retire(c, v[0], v[1]))
	if err := f.svc.Dismiss(t.Context(), id); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}

	if err := f.apply(id); !errors.Is(err, improve.ErrNotOpen) {
		t.Fatalf("Apply = %v, want ErrNotOpen", err)
	}
	if _, _, variants := f.get(c); !slices.Equal(activeNames(variants), []string{"A", "B"}) {
		t.Errorf("active angles = %q, want A and B kept", activeNames(variants))
	}
	if got := f.status(id); got != "dismissed" {
		t.Errorf("status = %s, want dismissed", got)
	}
	if got := f.actions(actionlog.SuggestionApplied); len(got) != 0 {
		t.Errorf("suggestion.applied = %+v, want none", got)
	}
}

func TestApplyChangesNoGuardrail(t *testing.T) {
	f := newApplyFixture(t)
	ctx := t.Context()
	for key, value := range map[string]any{
		"caps":                    []settings.Cap{{Channel: "email", Action: "first_contact", PerDay: 12}},
		"email_ramp":              map[string]int{"StartPerDay": 3, "EndPerDay": 15, "Days": 14},
		"llm_daily_budget_micros": int64(250_000),
		"working_hours": settings.WorkingHours{Timezone: "UTC", StartHour: 8, EndHour: 16,
			Weekdays: []time.Weekday{time.Monday, time.Wednesday}},
		"auto_mode": map[string]bool{"email": true},
	} {
		if err := f.settings.Set(ctx, key, value); err != nil {
			t.Fatalf("setting %s: %v", key, err)
		}
	}
	if err := f.settings.SetCountryEmailMode(ctx, "CA", "off", "turned off by the owner"); err != nil {
		t.Fatalf("setting a country rule: %v", err)
	}
	f.exec(`INSERT INTO mailboxes (way, address, login, imap_addr, smtp_addr, domain, cap_per_day, status,
		pause_reason, ramp_started_at, created_at) VALUES ('other', 'owner@example.com', 'owner@example.com',
		'imap.example.com:993', 'smtp.example.com:465', 'example.com', 25, 'ok', '', 0, 0)`)
	f.exec(`INSERT INTO suppressions (kind, value, reason, created_at) VALUES ('domain', 'clinic.example.com', 'stop', 0)`)
	manual, mv := f.newCampaign("A", "B")
	fromStrategy, sv := f.strategyCampaign(sectionOf("Open with the hours lost"))
	guardrails := func() string {
		return f.dump(`SELECT * FROM settings ORDER BY key`) + f.dump(`SELECT * FROM countries ORDER BY code`) +
			f.dump(`SELECT * FROM mailboxes`) + f.dump(`SELECT * FROM mail_domains`) + f.dump(`SELECT * FROM suppressions`) +
			f.dump(`SELECT name, segment, source, source_config_json, channel, countries_json, daily_cap, min_score,
				status FROM campaigns ORDER BY id`)
	}
	before := guardrails()

	f.mustApply(f.mustSave(retire(manual, mv[0], mv[1])))
	f.mustApply(f.mustSave(rewrite(manual)))
	f.mustApply(f.mustSave(try(fromStrategy, sv[0], "Delivery")))
	f.run()

	if after := guardrails(); after != before {
		t.Errorf("guardrails after Apply:\n%s\nwant them as they were:\n%s", after, before)
	}
	if got := f.actions(actionlog.SuggestionApplied); len(got) != 3 {
		t.Errorf("%d suggestions applied, want 3", len(got))
	}
}

func sameStep(a, b campaign.Step) bool {
	return a.StepNo == b.StepNo && a.OffsetDays == b.OffsetDays && a.Brief == b.Brief
}
