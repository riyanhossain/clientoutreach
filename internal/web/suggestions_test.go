package web_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/experiment"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

func storeReviewJSON(rev improve.Review) (string, error) {
	b, err := json.Marshal(rev)
	return string(b), err
}

func TestSuggestionShowsItsEvidence(t *testing.T) {
	f := newSuggestionsFixture(t)

	c1, c1Steps, c1Vars := f.saveCampaign(t, "Austin clinics",
		[]campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: "One specific problem found on their site, why it costs them customers, and a one-line offer."},
			{StepNo: 2, OffsetDays: 4, Brief: "Short follow-up asking if they saw the first note."},
		},
		[]campaign.Variant{
			{Name: "Lead with the phone layout", Brief: "Open with what the booking page looks like on a phone.", Active: true},
			{Name: "Lead with footer year", Brief: "Open with the outdated copyright year in the site footer.", Active: true},
		},
	)
	c2, _, c2Vars := f.saveCampaign(t, "Round Rock clinics", nil, []campaign.Variant{
		{Name: "Lead with intake form", Brief: "Open with what the patient intake form looks like on a phone.", Active: true},
	})
	c3, _, _ := f.saveCampaign(t, "Dallas dental", nil, []campaign.Variant{
		{Name: "Direct opener", Brief: "State the concrete issue in one sentence.", Active: true},
	})
	pastDismissID, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: c3.ID,
		StepNo:     2,
		NewBrief:   "Ask one short yes-or-no question on day 4.",
		Evidence: improve.Evidence{
			From:  suggestionsStart.AddDate(0, 0, -42),
			To:    suggestionsStart.AddDate(0, 0, -14),
			Steps: []results.StepEdit{{StepNo: 2, Decided: 24, Edited: 10}},
		},
	})
	if err != nil {
		t.Fatalf("saving past suggestion: %v", err)
	}
	if err := f.improve.Dismiss(t.Context(), pastDismissID); err != nil {
		t.Fatalf("dismissing past suggestion: %v", err)
	}

	keepArm := results.Arm{
		CampaignID: c1.ID, VariantID: c1Vars[0].ID, Name: c1Vars[0].Name,
		Enrolled: 145, Contacted: 140, Counted: 138, Replied: 24, Positive: 16, Stops: 2,
	}
	dropArm := results.Arm{
		CampaignID: c1.ID, VariantID: c1Vars[1].ID, Name: c1Vars[1].Name,
		Enrolled: 120, Contacted: 118, Counted: 116, Replied: 8, Positive: 2, Stops: 2,
	}
	retireID, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRetireVariant,
		CampaignID: c1.ID,
		VariantID:  c1Vars[1].ID,
		Evidence: improve.Evidence{
			From: time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
			To:   suggestionsStart,
			Arms: []results.Arm{keepArm, dropArm},
		},
	})
	if err != nil {
		t.Fatalf("saving retire suggestion: %v", err)
	}
	savedRetire, err := f.improve.Get(t.Context(), retireID)
	if err != nil {
		t.Fatalf("getting retire suggestion: %v", err)
	}

	editStep := results.StepEdit{StepNo: 1, Decided: 36, Edited: 15}
	rewriteID, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: c1.ID,
		StepNo:     1,
		NewBrief:   "Name the phone-booking problem in the first sentence and offer a two-minute walkthrough.",
		Evidence: improve.Evidence{
			From:  time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
			To:    suggestionsStart,
			Steps: []results.StepEdit{editStep},
			Reasons: []results.Reason{
				{Text: "sounded too much like a template", Count: 4},
				{Text: "opening was too long", Count: 3},
			},
		},
	})
	if err != nil {
		t.Fatalf("saving rewrite suggestion: %v", err)
	}

	tryArm := results.Arm{
		CampaignID: c2.ID, VariantID: c2Vars[0].ID, Name: c2Vars[0].Name,
		Enrolled: 124, Contacted: 120, Counted: 118, Replied: 14, Positive: 6, Stops: 2,
	}
	tryID, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindTryVariant,
		CampaignID: c2.ID,
		NewName:    "Offer a two-minute booking walkthrough",
		NewBrief:   "Point to where a phone visitor gets stuck booking and offer a short walkthrough.",
		Evidence: improve.Evidence{
			From:    time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC),
			To:      suggestionsStart,
			Arms:    []results.Arm{tryArm},
			Reasons: []results.Reason{{Text: "asked for a call too soon", Count: 2}},
		},
	})
	if err != nil {
		t.Fatalf("saving try suggestion: %v", err)
	}

	recent := results.Arm{CampaignID: c1.ID, Name: "Recent 28 days", Counted: 114, Positive: 15, Stops: 1}
	earlier := results.Arm{CampaignID: c1.ID, Name: "Earlier 28 days", Counted: 108, Positive: 3, Stops: 2}
	trend := results.Compare([]results.Arm{recent, earlier})
	trend.Words = fmt.Sprintf("Improved: %s positive replies in the recent 28 days (%d counted), up from %s in the earlier 28 days (%d counted).",
		recent.PositiveRate().Words(), recent.Counted, earlier.PositiveRate().Words(), earlier.Counted)
	expOut := experiment.Outcome{Arms: []results.Arm{keepArm, dropArm}, Verdict: savedRetire.Evidence.Verdict}
	f.writeRawReview(t, improve.Review{
		WeekAt:    time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2026, 11, 30, 8, 5, 0, 0, time.UTC),
		Campaigns: []improve.CampaignWeek{{
			CampaignID: c1.ID,
			Name:       c1.Name,
			Activity:   results.Activity{CampaignID: c1.ID, FirstContacts: 26, Replies: 5, Positive: 3},
			Recent:     recent,
			Earlier:    earlier,
			Trend:      trend,
			Experiment: &expOut,
		}},
		Quality: []results.QualityRow{
			{Kind: "sequence", PromptID: "draft.sequence", PromptVersion: 2, Unchanged: 16, Edited: 7, Rejected: 2, Trusted: 18},
		},
		Notes: []string{"Skipped proposing a second angle after reaching the daily model budget; nothing else waited on it."},
	})

	raw := f.get(t, "/suggestions")
	plain := text(raw)

	if !strings.Contains(raw, `<a href="/suggestions" aria-current="page">`) {
		t.Error("Suggestions is not marked as the current screen in navigation")
	}
	if strings.Contains(raw, "ZgotmplZ") {
		t.Error("page contains html/template sanitization marker ZgotmplZ")
	}

	stringsJoinCheck(t, plain,
		"Mon 23 Nov to Sun 29 Nov",
		"Mon 30 Nov, 08:05",
		"26 first contacts",
		"5 replies (3 positive)",
		"Improved",
		trend.Words,
		"Experiments checked in this review",
		"Clear difference",
		"Draft quality that week (25 decided)",
		"Email sequences",
		"Sequence writer, version 2",
		"18 trusted",
		"Skipped proposing a second angle after reaching the daily model budget; nothing else waited on it.",
		"Stop using an angle",
		"Austin clinics",
		"Lead with footer year",
		"Open with the outdated copyright year in the site footer.",
		"Lead with the phone layout",
		"Open with what the booking page looks like on a phone.",
		"Mon 14 Sep",
		"Mon 30 Nov",
		keepArm.PositiveRate().Words(),
		keepArm.ReplyRate().Words(),
		keepArm.StopRate().Words(),
		"16 of 138",
		dropArm.PositiveRate().Words(),
		dropArm.ReplyRate().Words(),
		dropArm.StopRate().Words(),
		"2 of 116",
		savedRetire.Evidence.Verdict.Words,
		"Rewrite a step's brief",
		"Step 1 (Day 0)",
		c1Steps[0].Brief,
		"Name the phone-booking problem in the first sentence and offer a two-minute walkthrough.",
		"Mon 2 Nov",
		"15 of 36",
		results.RangeOf(editStep.Edited, editStep.Decided).Words(),
		"sounded too much like a template",
		"opening was too long",
		"Try a second angle",
		"Round Rock clinics",
		"Lead with intake form",
		"Open with what the patient intake form looks like on a phone.",
		"Offer a two-minute booking walkthrough",
		"Point to where a phone visitor gets stuck booking and offer a short walkthrough.",
		"Wed 2 Sep",
		tryArm.PositiveRate().Words(),
		tryArm.ReplyRate().Words(),
		tryArm.StopRate().Words(),
		"6 of 118",
		"asked for a call too soon",
		"Past decisions",
		"Dallas dental",
		"Dismissed",
		"Rewrite Step 2 (Day 4) brief",
		"28 days",
	)

	for _, id := range []int64{retireID, rewriteID, tryID} {
		stringsJoinCheck(t, raw,
			fmt.Sprintf(`action="/suggestions/%d/apply"`, id),
			fmt.Sprintf(`action="/suggestions/%d/dismiss"`, id),
		)
	}
	stringsJoinCheck(t, raw,
		fmt.Sprintf(`href="/campaigns/%d"`, c1.ID),
		fmt.Sprintf(`href="/campaigns/%d"`, c2.ID),
	)

	for _, leaked := range []string{
		"retire_variant", "try_variant", "rewrite_step",
		"too_early", "no_clear_difference", "draft.sequence",
		"variant", "Variant",
	} {
		if strings.Contains(plain, leaked) {
			t.Errorf("page leaked %q in plain text:\n%s", leaked, plain)
		}
	}
}

func TestModelTextIsEscaped(t *testing.T) {
	f := newSuggestionsFixture(t)
	c, _, vars := f.saveCampaign(t, "Clinic <b>Campaign</b>",
		[]campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: `<svg onload="alert('step')">Current brief</svg>`},
		},
		[]campaign.Variant{
			{Name: `<img src=x onerror="alert('cur')">`, Brief: `<script>alert('curbrief')</script>`, Active: true},
		},
	)

	_, err := f.improve.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindTryVariant,
		CampaignID: c.ID,
		NewName:    `<script>alert('newname')</script>`,
		NewBrief:   `<img src=x onerror="alert('newbrief')">`,
		Evidence: improve.Evidence{
			From: suggestionsStart.AddDate(0, 0, -90),
			To:   suggestionsStart,
			Arms: []results.Arm{
				{CampaignID: c.ID, VariantID: vars[0].ID, Name: vars[0].Name, Counted: 120, Positive: 8, Replied: 14, Stops: 1},
			},
			Reasons: []results.Reason{{Text: `<script>alert('reason')</script>`, Count: 3}},
		},
	})
	if err != nil {
		t.Fatalf("saving suggestion with untrusted text: %v", err)
	}

	f.writeRawReview(t, improve.Review{
		WeekAt:    time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		CreatedAt: suggestionsStart,
		Notes:     []string{`<iframe src="https://evil.example"></iframe>`},
	})

	raw := f.get(t, "/suggestions")

	for _, unescaped := range []string{
		`<script>alert(`,
		`<img src=x`,
		`<svg onload=`,
		`<iframe src=`,
		`<b>Campaign</b>`,
	} {
		if strings.Contains(raw, unescaped) {
			t.Errorf("raw HTML contains unescaped untrusted markup %q", unescaped)
		}
	}

	stringsJoinCheck(t, raw,
		`&lt;script&gt;alert(&#39;newname&#39;)&lt;/script&gt;`,
		`&lt;img src=x onerror=&#34;alert(&#39;newbrief&#39;)&#34;&gt;`,
		`&lt;script&gt;alert(&#39;reason&#39;)&lt;/script&gt;`,
		`&lt;iframe src=&#34;https://evil.example&#34;&gt;&lt;/iframe&gt;`,
		`Clinic &lt;b&gt;Campaign&lt;/b&gt;`,
	)
}

func TestBeforeTheFirstReviewSaysWhen(t *testing.T) {
	f := newSuggestionsFixture(t)

	page := text(f.get(t, "/suggestions"))

	stringsJoinCheck(t, page,
		"Before the first weekly review",
		"No weekly review yet",
		"Monday-to-Sunday week",
		"Mon 7 Dec",
		"14 days for replies to arrive",
	)
}
