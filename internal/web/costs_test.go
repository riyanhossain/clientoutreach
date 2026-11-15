package web_test

import (
	"strings"
	"testing"
	"time"
)

const day = 24 * time.Hour

func TestCostsPageShowsSpendAgainstBudget(t *testing.T) {
	f := newFixture(t)
	f.addCall(t, t0.Add(-time.Hour), "draft", "example/writer", 100_000)
	f.addCall(t, t0.Add(-2*time.Hour), "score", "example/sorter", 40_000)
	f.addCall(t, t0.Add(-day), "draft", "example/writer", 500_000)

	body := f.get(t, "/costs")

	for _, want := range []string{
		`<div class="k">Today</div><div class="v money">$0.14<small>of $1.00</small></div><div class="c">14% of the daily budget</div>`,
		`<div class="k">Last 30 days</div><div class="v money">$0.64</div>`,
		`<div class="k">Per qualified lead</div><div class="v money">—</div>`,
		`<div class="k">Per positive reply</div><div class="v money">—</div>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("costs page lacks %s", want)
		}
	}
}

func TestCostsPageDividesSpendByQualifiedLeadsAndPositiveReplies(t *testing.T) {
	f := newFixture(t)
	f.addCall(t, t0.Add(-time.Hour), "draft", "example/writer", 640_000)
	f.addStageChange(t, t0.Add(-2*day), "qualified")
	f.addStageChange(t, t0.Add(-3*day), "qualified")
	f.addStageChange(t, t0.Add(-day), "positive")
	f.addStageChange(t, t0.Add(-day), "contacted")
	f.addStageChange(t, t0.Add(-40*day), "qualified") // outside the 30 days

	body := f.get(t, "/costs")

	for _, want := range []string{
		`<div class="k">Per qualified lead</div><div class="v money">$0.32</div><div class="c">$0.64 spent, 2 qualified</div>`,
		`<div class="k">Per positive reply</div><div class="v money">$0.64</div><div class="c">$0.64 spent, 1 positive</div>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("costs page lacks %s", want)
		}
	}
}

func TestCostsPageShowsSpendPerDayByTaskAndByModel(t *testing.T) {
	f := newFixture(t)
	f.addCall(t, t0.Add(-time.Hour), "draft", "example/writer", 100_000)
	f.addCall(t, t0.Add(-2*time.Hour), "draft", "example/writer", 20_000)
	f.addCall(t, t0.Add(-day), "score", "example/<sorter>", 500_000)
	f.addCall(t, t0.Add(-31*day), "score", "example/old", 900_000) // outside the 30 days

	body := f.get(t, "/costs")

	for _, want := range []string{
		"<title>Mon 16 Nov: $0.12</title>",
		"<title>Sun 15 Nov: $0.50</title>",
		`<td class="id">Drafting sequences</td><td class="num">2</td><td class="num">$0.12</td>`,
		`<td class="id">Scoring leads</td><td class="num">1</td><td class="num">$0.50</td>`,
		`<span class="mono">example/&lt;sorter&gt;</span><span class="two">Scoring leads</span>`,
		"Highest day $0.50, on Sun 15 Nov",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("costs page lacks %s", want)
		}
	}
	if strings.Contains(body, "example/old") {
		t.Error("a call older than 30 days is listed")
	}
	if n := strings.Count(body, "<title>"); n != 3 { // the page title and two days with spend
		t.Errorf("found %d <title> elements, want 3", n)
	}
}
