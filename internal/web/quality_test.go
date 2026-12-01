package web_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func seedSharesFixture(t *testing.T, f *qualityFixture, campaignID int64, at time.Time) {
	t.Helper()
	// Interleave edits so the unedited streak stays below 20 (which promotes to trusted).
	for i := range 10 {
		f.decideSequence(t, at, campaignID, 2, "unchanged", "")
		steps := []int{1}
		if i < 3 {
			steps = []int{1, 2}
		}
		f.decideSequence(t, at, campaignID, 2, "edited", "", steps...)
	}
	for range 5 {
		f.decideSequence(t, at, campaignID, 2, "unchanged", "")
		f.decideSequence(t, at, campaignID, 2, "rejected", "Too generic")
	}
	for range 5 {
		f.decideSequence(t, at, campaignID, 1, "unchanged", "")
	}
	for range 4 {
		f.decideSequence(t, at, campaignID, 1, "edited", "", 1)
	}
	f.decideSequence(t, at, campaignID, 1, "rejected", "Too long")

	for range 16 {
		f.decideSingle(t, at, "reply", "inbox.reply", 1, "unchanged", "")
	}
	for range 3 {
		f.decideSingle(t, at, "reply", "inbox.reply", 1, "edited", "")
	}
	f.decideSingle(t, at, "reply", "inbox.reply", 1, "rejected", "Missed question")

	for range 4 {
		f.decideSingle(t, at, "social", "social.v1", 1, "unchanged", "")
	}
	f.decideSingle(t, at, "social", "social.v1", 1, "edited", "")

	for range 22 {
		f.recordCheck(t, at, "success", "")
	}
	for range 3 {
		f.recordCheck(t, at, "failed", "unmatched")
	}
	f.recordCheck(t, at, "skipped", "no_review_model")
	for range 4 {
		f.recordMissingFacts(t, at)
	}
}

func TestQualityShowsSharesPerKindAndPrompt(t *testing.T) {
	f := newQualityFixture(t)
	clinics := f.addCampaign(t, "Austin clinics")
	seedSharesFixture(t, f, clinics.ID, t0.Add(-5*24*time.Hour))

	raw := f.get(t, "/quality")
	if !strings.Contains(raw, `<a href="/quality" aria-current="page">`) {
		t.Error("Quality is not marked as the current screen in navigation")
	}
	page := text(raw)
	for _, heading := range []string{"Approved as written", "Edited, then approved", "Rejected", "Sent while trusted"} {
		if !strings.Contains(page, heading) {
			t.Errorf("page lacks column heading %q", heading)
		}
	}

	rowChecks := []struct {
		needle string
		wants  []string
	}{
		{"Sequence writer, version 2", []string{"Email sequences", "30", "50 per 100", "likely 33 to 67", "15 of 30", "33 per 100", "likely 19 to 51", "10 of 30", "17 per 100", "likely 7 to 34", "5 of 30"}},
		{"Sequence writer, version 1", []string{"10", "5 of 10:", "4 of 10:", "1 of 10:", "too few to say"}},
		{"Reply writer, version 1", []string{"Email replies", "20", "80 per 100", "16 of 20", "always waits for you"}},
		{"Social writer, version 1", []string{"LinkedIn actions", "5", "4 of 5:", "too few to say", "always waits for you"}},
		{"Step 1", []string{"Austin clinics", "40 sequences decided by you", "Step 1 (Day 0)", "Often edited", "14 of 40", "35 per 100"}},
		{"Step 2", []string{"Step 2 (Day 4)", "3 of 40", "8 per 100"}},
	}
	for _, rc := range rowChecks {
		row := element(t, raw, "tr", rc.needle)
		for _, want := range rc.wants {
			if !strings.Contains(row, want) {
				t.Errorf("row %q = %q, lacks %q", rc.needle, row, want)
			}
		}
	}

	for _, want := range []string{
		"22 of 25 · 88 per 100 (likely 70 to 96)",
		"The 3 drafts with an unmatched statement waited on Approvals instead of sending.",
		"4 drafts",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("fact checks / missing facts lacks %q in:\n%s", want, page)
		}
	}
}

func TestQualityKeepsTrustedApart(t *testing.T) {
	f := newQualityFixture(t)
	home := f.addCampaign(t, "Austin home services")
	at := t0.Add(-3 * 24 * time.Hour)

	// 5 edited approvals first, then 20 approved as written in a row, which
	// promotes the campaign to trusted: 25 owner decisions in all (80 per 100 unchanged).
	for range 5 {
		f.decideSequence(t, at, home.ID, 2, "edited", "", 1)
	}
	for range 20 {
		f.decideSequence(t, at, home.ID, 2, "unchanged", "")
	}
	for range 35 {
		f.submitSequence(t, at, home.ID, 2, true)
	}

	raw := f.get(t, "/quality")
	page := text(raw)
	for _, want := range []string{
		"25 drafts decided by you in the last 30 days: 20 approved as written, 5 edited first, and 0 rejected.",
		"35 trusted sequences went out on their own and are counted apart.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("subtitle lacks %q in:\n%s", want, page)
		}
	}

	row := element(t, raw, "tr", "Sequence writer, version 2")
	for _, want := range []string{"25", "80 per 100", "20 of 25", "20 per 100", "5 of 25", "35 sequences", "on Austin home services"} {
		if !strings.Contains(row, want) {
			t.Errorf("row = %q, lacks %q", row, want)
		}
	}
	if strings.Contains(row, "55 of 60") || strings.Contains(row, "92 per 100") {
		t.Errorf("trusted approvals inflated owner approval rate in row: %q", row)
	}
	if stepRow := element(t, raw, "tr", "Step 1"); !strings.Contains(stepRow, "25 sequences decided by you") {
		t.Errorf("step edits should count only the 25 owner-decided sequences, got: %q", stepRow)
	}
}

func TestQualityReasonsAreEscaped(t *testing.T) {
	f := newQualityFixture(t)
	c := f.addCampaign(t, "Cafés & <Bars>")
	at := t0.Add(-2 * 24 * time.Hour)

	const xss = `<script>alert("xss")</script>`
	const imgXSS = `<img src=x onerror=alert(1)>`
	for _, r := range []string{xss, "  " + strings.ToUpper(xss) + " ", imgXSS} {
		f.decideSequence(t, at, c.ID, 1, "rejected", r)
	}
	for i := 1; i <= 10; i++ {
		f.decideSequence(t, at, c.ID, 1, "rejected", fmt.Sprintf("reason number %02d", i))
	}

	raw := f.get(t, "/quality")
	for _, unescaped := range []string{xss, imgXSS, "<Bars>"} {
		if strings.Contains(raw, unescaped) {
			t.Fatalf("GET /quality contains unescaped %q:\n%s", unescaped, raw)
		}
	}
	if !strings.Contains(raw, `&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;`) {
		t.Errorf("GET /quality lacks HTML-escaped script reason:\n%s", raw)
	}
	if reasonRow := element(t, raw, "tr", `&lt;script&gt;`); !strings.Contains(reasonRow, `"<script>alert("xss")</script>" 2`) {
		t.Errorf("grouped reason row = %q, want count 2", reasonRow)
	}
	// 12 distinct reasons were given (xss, imgXSS, and 10 numbered); at most 10 are shown.
	page := text(raw)
	if !strings.Contains(page, `"reason number 08"`) {
		t.Errorf("10th commonest reason missing from page:\n%s", page)
	}
	if strings.Contains(page, `"reason number 09"`) || strings.Contains(page, `"reason number 10"`) {
		t.Errorf("more than 10 rejection reasons were shown:\n%s", page)
	}
}

func TestQualityWindowChoice(t *testing.T) {
	f := newQualityFixture(t)
	if empty := text(f.get(t, "/quality")); !strings.Contains(empty, "No drafts decided by you in the last 30 days.") {
		t.Fatalf("empty GET /quality = %q, want empty window message", empty)
	}
	c := f.addCampaign(t, "Austin clinics")
	for _, entry := range []struct {
		daysAgo int
		reason  string
	}{{10, "recent reason"}, {60, "sixty day reason"}, {120, "ancient reason"}} {
		when := t0.Add(-time.Duration(entry.daysAgo) * 24 * time.Hour)
		f.decideSequence(t, when, c.ID, 1, "rejected", entry.reason)
		f.recordMissingFacts(t, when)
	}

	cases := []struct {
		path, activeLbl, decided, missing string
		present, absent                   []string
	}{
		{"/quality", `<a href="/quality?days=30"><span aria-pressed="true">30 days</span></a>`, "1 draft decided by you in the last 30 days", "1 draft", []string{`"recent reason"`}, []string{`"sixty day reason"`, `"ancient reason"`}},
		{"/quality?days=30", `<a href="/quality?days=30"><span aria-pressed="true">30 days</span></a>`, "1 draft decided by you in the last 30 days", "1 draft", []string{`"recent reason"`}, []string{`"sixty day reason"`, `"ancient reason"`}},
		{"/quality?days=90", `<a href="/quality?days=90"><span aria-pressed="true">90 days</span></a>`, "2 drafts decided by you in the last 90 days", "2 drafts", []string{`"recent reason"`, `"sixty day reason"`}, []string{`"ancient reason"`}},
		{"/quality?days=0", `<a href="/quality?days=0"><span aria-pressed="true">All</span></a>`, "3 drafts decided by you:", "3 drafts", []string{`"recent reason"`, `"sixty day reason"`, `"ancient reason"`}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			raw := f.get(t, tc.path)
			if !strings.Contains(raw, tc.activeLbl) {
				t.Errorf("GET %s lacks active window toggle %s", tc.path, tc.activeLbl)
			}
			page := text(raw)
			for _, want := range append([]string{tc.decided, tc.missing}, tc.present...) {
				if !strings.Contains(page, want) {
					t.Errorf("GET %s lacks %q in:\n%s", tc.path, want, page)
				}
			}
			for _, unwanted := range tc.absent {
				if strings.Contains(page, unwanted) {
					t.Errorf("GET %s unexpectedly shows %q", tc.path, unwanted)
				}
			}
		})
	}
}
