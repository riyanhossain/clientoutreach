package results_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// item seeds an approval item of kind for a new lead, with one message per
// step; the steps listed in edited carry an original body.
func (f *fixture) item(kind string, steps int, edited ...int) int64 {
	lead := f.lead("contacted")
	id := f.exec(`INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
		VALUES (?, ?, 0, 'pending', '', 0)`, kind, lead)
	for step := 1; step <= steps; step++ {
		var original any
		for _, e := range edited {
			if e == step {
				original = "as drafted"
			}
		}
		m := f.message(lead, 0, "out", "approved", step, original, time.Time{}, "")
		f.exec(`INSERT INTO approval_messages (item_id, message_id) VALUES (?, ?)`, id, m)
	}
	return id
}

func (f *fixture) approved(at time.Time, campaignID, itemID int64, kind string, edited bool, cause string) {
	f.action(at, "approval.approved", campaignID, 0, "success", "",
		fmt.Sprintf(`{"item_id":%d,"kind":%q,"edited":%t,"cause":%q}`, itemID, kind, edited, cause))
}

func (f *fixture) rejected(at time.Time, campaignID, itemID int64, kind, reason string) {
	f.action(at, "approval.rejected", campaignID, 0, "success", reason,
		fmt.Sprintf(`{"item_id":%d,"kind":%q}`, itemID, kind))
}

func (f *fixture) quality() []results.QualityRow {
	f.t.Helper()
	rows, err := f.svc.Quality(f.t.Context(), daysAgo(30), time.Time{})
	if err != nil {
		f.t.Fatalf("Quality: %v", err)
	}
	return rows
}

func TestQualitySplitsUnchangedEditedRejected(t *testing.T) {
	f := newFixture(t)
	f.approved(daysAgo(1), 0, f.item("sequence", 3), "sequence", false, "owner")
	f.approved(daysAgo(1), 0, f.item("sequence", 3, 2), "sequence", true, "owner")
	f.approved(daysAgo(2), 0, f.item("sequence", 3), "sequence", false, "trusted")
	f.approved(daysAgo(2), 0, f.item("sequence", 3), "sequence", false, "trusted")
	f.rejected(daysAgo(3), 0, f.item("sequence", 3), "sequence", "too long")
	f.approved(daysAgo(31), 0, f.item("sequence", 3), "sequence", false, "owner") // before the window

	want := []results.QualityRow{{Kind: "sequence", PromptID: "draft.sequence", PromptVersion: 1,
		Unchanged: 1, Edited: 1, Rejected: 1, Trusted: 2}}
	if got := f.quality(); !reflect.DeepEqual(got, want) {
		t.Fatalf("quality = %+v, want %+v", got, want)
	}
}

func TestQualityGroupsByKindAndPromptVersion(t *testing.T) {
	f := newFixture(t)
	f.approved(daysAgo(1), 0, f.item("sequence", 1), "sequence", false, "owner")
	v2 := f.item("sequence", 1)
	f.exec(`UPDATE messages SET prompt_version = 2 WHERE id IN
		(SELECT message_id FROM approval_messages WHERE item_id = ?)`, v2)
	f.approved(daysAgo(1), 0, v2, "sequence", false, "owner")
	social := f.item("social", 1)
	f.exec(`UPDATE messages SET prompt_id = 'draft.social' WHERE id IN
		(SELECT message_id FROM approval_messages WHERE item_id = ?)`, social)
	f.rejected(daysAgo(1), 0, social, "social", "off topic")

	want := []results.QualityRow{
		{Kind: "sequence", PromptID: "draft.sequence", PromptVersion: 1, Unchanged: 1},
		{Kind: "sequence", PromptID: "draft.sequence", PromptVersion: 2, Unchanged: 1},
		{Kind: "social", PromptID: "draft.social", PromptVersion: 1, Rejected: 1},
	}
	if got := f.quality(); !reflect.DeepEqual(got, want) {
		t.Fatalf("quality = %+v, want %+v", got, want)
	}
}

func TestReasonsAreGroupedAndCounted(t *testing.T) {
	f := newFixture(t)
	c1, c2 := f.campaign("Cafés"), f.campaign("Dentists")
	for _, r := range []string{"Too pushy", "  too pushy ", "TOO PUSHY", "Wrong name", "wrong name", "Off topic"} {
		f.rejected(daysAgo(1), c1, f.item("sequence", 1), "sequence", r)
	}
	f.rejected(daysAgo(1), c2, f.item("sequence", 1), "sequence", "Off topic")
	f.rejected(daysAgo(40), c1, f.item("sequence", 1), "sequence", "Off topic")

	got, err := f.svc.Reasons(t.Context(), c1, daysAgo(30), time.Time{}, 2)
	if err != nil {
		t.Fatalf("Reasons: %v", err)
	}
	want := []results.Reason{{Text: "too pushy", Count: 3}, {Text: "wrong name", Count: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reasons = %+v, want %+v", got, want)
	}
	all, err := f.svc.Reasons(t.Context(), 0, daysAgo(30), time.Time{}, 5)
	if err != nil {
		t.Fatalf("Reasons: %v", err)
	}
	if len(all) != 3 || all[1] != (results.Reason{Text: "off topic", Count: 2}) {
		t.Fatalf("every campaign's reasons = %+v, want off topic twice in second place", all)
	}
}

func TestStepEditsCountsEachStep(t *testing.T) {
	f := newFixture(t)
	c, other := f.campaign("Cafés"), f.campaign("Dentists")
	f.approved(daysAgo(1), c, f.item("sequence", 3, 2), "sequence", true, "owner")
	f.approved(daysAgo(1), c, f.item("sequence", 3, 2, 3), "sequence", true, "owner")
	f.rejected(daysAgo(1), c, f.item("sequence", 3, 1), "sequence", "too long")
	f.approved(daysAgo(1), c, f.item("sequence", 3), "sequence", false, "trusted")
	f.approved(daysAgo(1), other, f.item("sequence", 3, 1), "sequence", true, "owner")

	got, err := f.svc.StepEdits(t.Context(), c, daysAgo(28), time.Time{})
	if err != nil {
		t.Fatalf("StepEdits: %v", err)
	}
	// Rejected sequences are decided but were never sent, so their edits
	// are not counted.
	want := []results.StepEdit{{StepNo: 1, Decided: 3}, {StepNo: 2, Decided: 3, Edited: 2}, {StepNo: 3, Decided: 3, Edited: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("step edits = %+v, want %+v", got, want)
	}
}

func TestChecksCountsFactChecksAndMissingFacts(t *testing.T) {
	f := newFixture(t)
	f.action(daysAgo(1), "draft.checked", 0, 0, "success", "", "{}")
	f.action(daysAgo(1), "draft.checked", 0, 0, "failed", "unmatched", "{}")
	f.action(daysAgo(1), "draft.checked", 0, 0, "skipped", "no_review_model", "{}")
	f.action(daysAgo(40), "draft.checked", 0, 0, "success", "", "{}")
	f.action(daysAgo(1), "draft.escalated", 0, 0, "failed", "missing_facts", "{}")
	f.action(daysAgo(1), "draft.escalated", 0, 0, "failed", "invalid", "{}")

	got, err := f.svc.Checks(t.Context(), daysAgo(30), time.Time{})
	if err != nil {
		t.Fatalf("Checks: %v", err)
	}
	if want := (results.Checks{FactChecked: 2, FactPassed: 1, MissingFacts: 1}); got != want {
		t.Fatalf("checks = %+v, want %+v", got, want)
	}
}

func TestWeekStartUsesTheBotsTimeZone(t *testing.T) {
	// Sunday 20:00 in UTC is already Monday morning in Auckland.
	at := time.Date(2026, 6, 7, 20, 0, 0, 0, time.UTC)
	cases := []struct{ zone, want string }{
		{"UTC", "2026-06-01T00:00:00Z"},
		{"Pacific/Auckland", "2026-06-08T00:00:00+12:00"},
		{"America/Los_Angeles", "2026-06-01T00:00:00-07:00"},
	}
	for _, c := range cases {
		f := newFixture(t)
		err := f.st.Set(t.Context(), "working_hours", settings.WorkingHours{Timezone: c.zone, StartHour: 9,
			EndHour: 17, Weekdays: []time.Weekday{time.Monday}})
		if err != nil {
			t.Fatalf("setting working hours: %v", err)
		}
		got, err := f.svc.WeekStart(t.Context(), at)
		if err != nil {
			t.Fatalf("WeekStart: %v", err)
		}
		if got.Format(time.RFC3339) != c.want {
			t.Errorf("in %s, WeekStart = %s, want %s", c.zone, got.Format(time.RFC3339), c.want)
		}
	}
}
