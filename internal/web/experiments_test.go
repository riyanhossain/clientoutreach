package web_test

import (
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/improve"
)

func TestExperimentsShowEachVerdictInWords(t *testing.T) {
	start := time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)

	type expCase struct {
		campaign  string
		channel   string
		arms      [2]armSeed
		suggest   bool
		wantState string
		wantBadge string
		extra     []string
	}
	cases := []expCase{
		{
			campaign: "Austin clinics",
			channel:  "email",
			arms: [2]armSeed{
				{name: "Lead with the phone layout", brief: "Open with what the booking page looks like on a phone.", enrolled: 162, contacted: 151, counted: 138, replied: 24, positive: 16, stops: 2},
				{name: "Lead with footer year", brief: "Open with the outdated copyright year in the site footer.", enrolled: 150, contacted: 137, counted: 116, replied: 8, positive: 2, stops: 2},
			},
			suggest:   true,
			wantState: "clear",
			wantBadge: "Clear difference",
			extra:     []string{"Ahead", "Behind", "See suggestion", "162", "138", "13 waiting", "12 per 100", "likely 7 to 18", "16 of 138", "17 per 100", "1 per 100"},
		},
		{
			campaign: "Austin home services",
			channel:  "email",
			arms: [2]armSeed{
				{name: "Lead with the broken quote form", brief: "Open with a quote form or button on the site that fails.", enrolled: 136, contacted: 126, counted: 112, replied: 12, positive: 6, stops: 2},
				{name: "Lead with page speed", brief: "Open with how long the home page takes to load on mobile data.", enrolled: 132, contacted: 123, counted: 108, replied: 10, positive: 4, stops: 3},
			},
			wantState: "no_clear_difference",
			wantBadge: "No clear difference",
		},
		{
			campaign: "Dallas dental & ortho",
			channel:  "email",
			arms: [2]armSeed{
				{name: "Direct rebuild price in opener", brief: "Quote the rebuild range in the first email.", enrolled: 144, contacted: 138, counted: 130, replied: 25, positive: 15, stops: 14},
				{name: "Ask before sending walkthrough", brief: "Describe the phone problem and ask before sending a recording.", enrolled: 140, contacted: 133, counted: 125, replied: 9, positive: 2, stops: 1},
			},
			wantState: "mixed",
			wantBadge: "Mixed",
		},
		{
			campaign: "Austin clinic owners on LinkedIn",
			channel:  "linkedin",
			arms: [2]armSeed{
				{name: "Answer with the Bluebird case note", brief: "Describe how keeping the existing scheduler fixed mobile booking.", enrolled: 28, contacted: 25, counted: 21, replied: 5, positive: 3, stops: 0},
				{name: "Offer a two-minute phone walkthrough", brief: "Offer to record what happens on a narrow screen.", enrolled: 24, contacted: 21, counted: 17, replied: 4, positive: 2, stops: 0},
			},
			wantState: "too_early",
			wantBadge: "Too early",
			extra:     []string{"2 of 17: too few to say"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.wantState, func(t *testing.T) {
			f := newExperimentsFixture(t, start)
			cid := f.addCampaign(t, tc.campaign, tc.channel, "active")
			v0 := f.addVariant(t, cid, tc.arms[0].name, tc.arms[0].brief, true)
			v1 := f.addVariant(t, cid, tc.arms[1].name, tc.arms[1].brief, true)
			f.watch(t)

			enrolledAt := start.Add(time.Hour)
			f.clk.Advance(63 * 24 * time.Hour)
			for j, vid := range [2]int64{v0, v1} {
				spec := tc.arms[j]
				spec.enrolledAt = enrolledAt
				f.seedArm(t, cid, vid, tc.channel, spec)
			}

			exp, ok, err := f.experiments.FindRunning(t.Context(), cid)
			if err != nil || !ok {
				t.Fatalf("%s: FindRunning = (%+v, %v, %v)", tc.campaign, exp, ok, err)
			}
			out, err := f.experiments.Outcome(t.Context(), exp)
			if err != nil {
				t.Fatalf("%s: Outcome: %v", tc.campaign, err)
			}
			if out.Verdict.State != tc.wantState {
				t.Fatalf("%s: verdict state = %q, want %q (words: %s)", tc.campaign, out.Verdict.State, tc.wantState, out.Verdict.Words)
			}

			if tc.suggest {
				if _, err := f.improve.Save(t.Context(), improve.Suggestion{
					Kind:       improve.KindRetireVariant,
					CampaignID: cid,
					VariantID:  v1,
					Evidence:   improve.Evidence{From: exp.StartedAt, To: f.clk.Now(), Arms: out.Arms, Verdict: out.Verdict},
				}); err != nil {
					t.Fatalf("saving retire_variant suggestion: %v", err)
				}
			}

			raw := f.get(t, "/experiments")
			plain := text(raw)
			if !strings.Contains(raw, `href="/experiments" aria-current="page"`) {
				t.Errorf("sidebar navigation did not mark /experiments current:\n%s", raw)
			}
			if strings.Contains(strings.ToLower(plain), "variant") {
				t.Errorf("screen uses 'variant' instead of 'angle':\n%s", plain)
			}

			card := element(t, raw, "section", html.EscapeString(tc.campaign))
			wants := append([]string{tc.wantBadge, out.Verdict.Words, tc.arms[0].name, tc.arms[0].brief, tc.arms[1].name, tc.arms[1].brief}, tc.extra...)
			for _, want := range wants {
				if !strings.Contains(card, want) {
					t.Errorf("%s card missing %q in:\n%s", tc.campaign, want, card)
				}
			}
		})
	}
}

func TestTooEarlySaysWhatIsMissingAndHowLong(t *testing.T) {
	start := time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)
	f := newExperimentsFixture(t, start)

	// Campaign 1: active pace -> 21 days to go ("about 3 more weeks at this pace").
	// Angle A: 58 settled + 28 enrolled in last 14d (86 contacted, needs 14 at 2/day = 7d + 14d settle = 21d).
	// Angle B: 60 settled + 28 enrolled in last 14d (88 contacted, needs 12 at 2/day = 6d + 14d settle = 20d).
	activeID := f.addCampaign(t, "Austin clinic owners", "linkedin", "active")
	a1 := f.addVariant(t, activeID, "Answer with the Bluebird case note", "Keep existing scheduler.", true)
	a2 := f.addVariant(t, activeID, "Offer a two-minute phone walkthrough", "Record narrow screen.", true)

	// Campaign 2: paused with 0 leads in the last two weeks -> DaysToGo == -1.
	pausedID := f.addCampaign(t, "Toronto clinics", "email", "paused")
	p1 := f.addVariant(t, pausedID, "Lead with the phone layout", "Phone layout.", true)
	p2 := f.addVariant(t, pausedID, "Lead with page speed", "Page speed.", true)

	f.watch(t)
	settledAt := start.Add(time.Hour)
	f.clk.Advance(28 * 24 * time.Hour)

	f.seedArm(t, activeID, a1, "linkedin", armSeed{
		enrolled: 86, contacted: 86, counted: 58, replied: 5, positive: 3,
		enrolledAt: settledAt, recentCount: 28, recentOffset: 5 * 24 * time.Hour,
	})
	f.seedArm(t, activeID, a2, "linkedin", armSeed{
		enrolled: 88, contacted: 88, counted: 60, replied: 4, positive: 2,
		enrolledAt: settledAt, recentCount: 28, recentOffset: 5 * 24 * time.Hour,
	})

	f.seedArm(t, pausedID, p1, "email", armSeed{
		enrolled: 10, contacted: 8, counted: 8, replied: 1, positive: 0,
		enrolledAt: settledAt,
	})
	f.seedArm(t, pausedID, p2, "email", armSeed{
		enrolled: 9, contacted: 6, counted: 6, replied: 1, positive: 0,
		enrolledAt: settledAt,
	})

	expActive, _, _ := f.experiments.FindRunning(t.Context(), activeID)
	outActive, err := f.experiments.Outcome(t.Context(), expActive)
	if err != nil {
		t.Fatalf("Outcome active: %v", err)
	}
	if outActive.DaysToGo != 21 {
		t.Fatalf("active DaysToGo = %d, want 21", outActive.DaysToGo)
	}

	expPaused, _, _ := f.experiments.FindRunning(t.Context(), pausedID)
	outPaused, err := f.experiments.Outcome(t.Context(), expPaused)
	if err != nil {
		t.Fatalf("Outcome paused: %v", err)
	}
	if outPaused.DaysToGo != -1 {
		t.Fatalf("paused DaysToGo = %d, want -1", outPaused.DaysToGo)
	}

	raw := f.get(t, "/experiments")

	activeCard := element(t, raw, "section", "Austin clinic owners")
	for _, want := range []string{
		"Answer with the Bluebird case note has 58 of the 100 contacts needed",
		"Offer a two-minute phone walkthrough has 60 of the 100 contacts needed",
		"the angles have 5 of the 10 positive replies needed",
		"about 3 more weeks at this pace",
		"21 days",
	} {
		if !strings.Contains(activeCard, want) {
			t.Errorf("active too-early card missing %q in:\n%s", want, activeCard)
		}
	}

	pausedCard := element(t, raw, "section", "Toronto clinics")
	for _, want := range []string{
		"Campaign paused",
		"Lead with the phone layout has 8 of the 100 contacts needed",
		"Lead with page speed has 6 of the 100 contacts needed",
		"the angles have 0 of the 10 positive replies needed",
		"no new leads in the last two weeks",
	} {
		if !strings.Contains(pausedCard, want) {
			t.Errorf("paused too-early card missing %q in:\n%s", want, pausedCard)
		}
	}
}

func TestEndedExperimentsAreListed(t *testing.T) {
	jul24 := time.Date(2026, 7, 24, 9, 0, 0, 0, time.UTC)
	f := newExperimentsFixture(t, jul24)

	// Ended experiment 1: Fri 24 Jul to Mon 14 Sep, Clear difference.
	clinicsID := f.addCampaign(t, "Austin clinics", "email", "active")
	c1 := f.addVariant(t, clinicsID, "Lead with the phone layout", "Phone layout.", true)
	c2 := f.addVariant(t, clinicsID, "Generic studio introduction", "Studio intro.", true)
	f.watch(t)

	f.seedArm(t, clinicsID, c1, "email", armSeed{
		enrolled: 128, contacted: 114, counted: 114, replied: 21, positive: 14, stops: 1,
		enrolledAt: jul24.Add(time.Hour),
	})
	f.seedArm(t, clinicsID, c2, "email", armSeed{
		enrolled: 122, contacted: 109, counted: 109, replied: 6, positive: 1, stops: 3,
		enrolledAt: jul24.Add(time.Hour),
	})

	// Start experiment 2 on Mon 10 Aug: ends Too early on Mon 28 Sep.
	aug10 := time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC)
	f.clk.Advance(aug10.Sub(f.clk.Now()))
	homeID := f.addCampaign(t, "Austin home services", "email", "active")
	h1 := f.addVariant(t, homeID, "Lead with missing HTTPS", "Missing HTTPS.", true)
	h2 := f.addVariant(t, homeID, "Lead with slow mobile load", "Slow mobile load.", true)
	f.watch(t)

	f.seedArm(t, homeID, h1, "email", armSeed{
		enrolled: 71, contacted: 64, counted: 64, replied: 6, positive: 3, stops: 1,
		enrolledAt: aug10.Add(time.Hour),
	})
	f.seedArm(t, homeID, h2, "email", armSeed{
		enrolled: 68, contacted: 59, counted: 59, replied: 5, positive: 2, stops: 1,
		enrolledAt: aug10.Add(time.Hour),
	})

	// End experiment 1 on Mon 14 Sep.
	sep14 := time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)
	f.clk.Advance(sep14.Sub(f.clk.Now()))
	f.setVariantActive(t, c2, false)
	f.watch(t)

	// End experiment 2 on Mon 28 Sep.
	sep28 := time.Date(2026, 9, 28, 9, 0, 0, 0, time.UTC)
	f.clk.Advance(sep28.Sub(f.clk.Now()))
	f.setVariantActive(t, h2, false)
	f.watch(t)

	// Advance to t0 so all contacts before end dates have settled.
	f.clk.Advance(t0.Sub(f.clk.Now()))

	exps, err := f.experiments.List(t.Context())
	if err != nil || len(exps) != 2 {
		t.Fatalf("List = (%d, %v), want 2 ended experiments", len(exps), err)
	}
	outHome, err := f.experiments.Outcome(t.Context(), exps[0])
	if err != nil {
		t.Fatalf("Outcome home: %v", err)
	}
	outClinics, err := f.experiments.Outcome(t.Context(), exps[1])
	if err != nil {
		t.Fatalf("Outcome clinics: %v", err)
	}

	raw := f.get(t, "/experiments")
	endedSection := element(t, raw, "section", "Ended experiments (2)")

	for _, want := range []string{
		"Austin home services",
		"Mon 10 Aug to Mon 28 Sep",
		"Angles changed",
		"Too early",
		outHome.Verdict.Words,
		"Austin clinics",
		"Fri 24 Jul to Mon 14 Sep",
		"Clear difference",
		outClinics.Verdict.Words,
		"Generic studio introduction",
		"114",
		"109",
	} {
		if !strings.Contains(endedSection, want) {
			t.Errorf("ended section missing %q in:\n%s", want, endedSection)
		}
	}
	if strings.Index(endedSection, "Austin home services") > strings.Index(endedSection, "Austin clinics") {
		t.Errorf("ended experiments not ordered newest-ended first:\n%s", endedSection)
	}
}

func TestNoExperimentsSaysHowToStartOne(t *testing.T) {
	f := newExperimentsFixture(t, t0)

	raw := f.get(t, "/experiments")
	plain := text(raw)

	for _, want := range []string{
		"No experiments yet",
		"Give a campaign a second angle",
		"Open Campaigns",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("empty experiments page missing %q in:\n%s", want, plain)
		}
	}
	if !strings.Contains(raw, `href="/campaigns"`) {
		t.Errorf("empty experiments page lacks link to /campaigns:\n%s", raw)
	}
	if strings.Contains(plain, "Ended experiments") {
		t.Errorf("empty experiments page showed Ended experiments section:\n%s", plain)
	}
	if strings.Contains(strings.ToLower(plain), "variant") {
		t.Errorf("empty experiments page used 'variant':\n%s", plain)
	}

	resp := f.post(t, "/experiments", f.sameOrigin("/experiments"), "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /experiments status = %d, want 405 Method Not Allowed", resp.StatusCode)
	}
}
