package web_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

func TestCampaignsComparedSideBySide(t *testing.T) {
	f := newCompareFixture(t)

	// Empty state keeps the create buttons cleanly before any campaign exists.
	emptyPage := f.get(t, "/campaigns")
	if !strings.Contains(text(emptyPage), "No campaigns yet. Start one to tell the bot where to hunt and what to say.") {
		t.Errorf("empty campaigns page lacks empty message:\n%s", text(emptyPage))
	}
	for _, href := range []string{`href="/campaigns/new"`, `href="/campaigns/new?channel=linkedin"`} {
		if !strings.Contains(emptyPage, href) {
			t.Errorf("empty campaigns page lacks create link %s", href)
		}
	}

	// Campaign 1: Austin clinics (Email, Active) — 30 enrolled, 28 contacted, 25 counted, 6 replied, 3 positive, 1 stop, $1.50 cost ($0.50 / positive).
	c1, v1 := f.saveEmail(t, "Austin clinics", "active", "Austin, Texas")
	for i := range 25 {
		reply := ""
		switch {
		case i < 3:
			reply = "interested"
		case i < 5:
			reply = "question"
		case i == 5:
			reply = "stop"
		}
		var cost int64
		if i == 0 {
			cost = 1_500_000
		}
		f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 25, sentDaysAgo: 20, replyClass: reply, costMicros: cost})
	}
	for range 3 {
		f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 6, sentDaysAgo: 5})
	}
	for range 2 {
		f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 3, sentDaysAgo: -1})
	}

	// Campaign 2: Austin founders on LinkedIn (LinkedIn, Paused) — 22 enrolled, 20 contacted, 20 counted, 4 replied, 0 positive, 0 stops, $0.80 cost (no cost / positive).
	c2, v2 := f.saveLinkedIn(t, "Austin founders on LinkedIn", "paused", "looking for a web developer")
	for i := range 20 {
		reply := ""
		if i < 4 {
			reply = "not_now"
		}
		var cost int64
		if i == 0 {
			cost = 800_000
		}
		f.seed(t, c2.ID, v2, "linkedin", seedLead{enrolledDaysAgo: 30, sentDaysAgo: 22, replyClass: reply, costMicros: cost})
	}
	for range 2 {
		f.seed(t, c2.ID, v2, "linkedin", seedLead{enrolledDaysAgo: 4, sentDaysAgo: -1})
	}

	raw := f.get(t, "/campaigns")
	plain := text(raw)

	for _, col := range []string{
		"Campaign", "Channel", "Status", "Enrolled", "Contacted", "Counted",
		"Replies / 100", "Positive / 100", "Stop requests / 100", "Model cost", "Cost / positive",
	} {
		if !strings.Contains(plain, col) {
			t.Errorf("page lacks table column %q:\n%s", col, plain)
		}
	}

	for _, href := range []string{
		`href="/campaigns/new"`,
		`href="/campaigns/new?channel=linkedin"`,
		fmt.Sprintf(`href="/campaigns/%d"`, c1.ID),
		fmt.Sprintf(`href="/campaigns/%d"`, c2.ID),
	} {
		if !strings.Contains(raw, href) {
			t.Errorf("page lacks link %s", href)
		}
	}

	arms, err := f.results.Campaigns(t.Context(), f.clk.Now().AddDate(0, 0, -90), time.Time{})
	if err != nil || len(arms) != 2 {
		t.Fatalf("Results.Campaigns = %+v, %v; want 2 arms", arms, err)
	}

	row1 := element(t, raw, "tr", "Austin clinics")
	for _, want := range []string{
		"Austin clinics", "Email", "Active", "30", "28", "3 waiting", "25",
		arms[0].ReplyRate().Words(),
		arms[0].PositiveRate().Words(),
		arms[0].StopRate().Words(),
		"$1.50", "$0.50", "3 positive",
	} {
		if !strings.Contains(row1, want) {
			t.Errorf("Austin clinics row %q lacks %q", row1, want)
		}
	}

	row2 := element(t, raw, "tr", "Austin founders on LinkedIn")
	for _, want := range []string{
		"Austin founders on LinkedIn", "LinkedIn", "Paused", "22", "20", "0 waiting",
		arms[1].ReplyRate().Words(),
		arms[1].PositiveRate().Words(),
		arms[1].StopRate().Words(),
		"$0.80", "–", "0 positive yet",
	} {
		if !strings.Contains(row2, want) {
			t.Errorf("LinkedIn row %q lacks %q", row2, want)
		}
	}
	// Cost per positive appears only when there is at least one positive reply:
	// row2 must carry only its $0.80 model cost and no second dollar figure.
	if n := strings.Count(row2, "$"); n != 2 { // once in m-sub and once in Model cost cell
		if strings.Count(strings.ReplaceAll(row2, "$0.80", ""), "$") != 0 {
			t.Errorf("row with 0 positive replies shows a cost-per-positive dollar figure: %q", row2)
		}
	}

	for _, kpi := range []string{
		"Counted leads, 90 days", "45",
		"Enrolled in window", "52", "48 contacted across 2 campaigns",
		"Positive replies (counted)", "3", "across Email and LinkedIn campaigns",
		"Model cost, 90 days", "$2.30",
	} {
		if !strings.Contains(plain, kpi) {
			t.Errorf("page lacks KPI text %q:\n%s", kpi, plain)
		}
	}

	for _, forbidden := range []string{"variant", "variants", "llm_calls", "enrollments", "source_config_json"} {
		if strings.Contains(strings.ToLower(plain), forbidden) {
			t.Errorf("page leaks internal word %q:\n%s", forbidden, plain)
		}
	}
}

func TestCampaignRatesBelowTwentyShowCounts(t *testing.T) {
	f := newCompareFixture(t)

	// 19 counted leads (< results.ShowRateFrom): counts and "too few to say" only.
	small, vSmall := f.saveEmail(t, "Small sample clinics", "active", "Round Rock, Texas")
	for i := range results.ShowRateFrom - 1 {
		reply := ""
		switch {
		case i < 2:
			reply = "interested"
		case i < 4:
			reply = "question"
		case i == 4:
			reply = "stop"
		}
		f.seed(t, small.ID, vSmall, "email", seedLead{enrolledDaysAgo: 25, sentDaysAgo: 20, replyClass: reply})
	}

	// 20 counted leads (== results.ShowRateFrom): per-100 rate with Wilson range.
	enough, vEnough := f.saveEmail(t, "Twenty counted clinics", "active", "Dallas, Texas")
	for i := range results.ShowRateFrom {
		reply := ""
		switch {
		case i < 2:
			reply = "interested"
		case i < 4:
			reply = "question"
		case i == 4:
			reply = "stop"
		}
		f.seed(t, enough.ID, vEnough, "email", seedLead{enrolledDaysAgo: 25, sentDaysAgo: 20, replyClass: reply})
	}

	raw := f.get(t, "/campaigns")

	smallRow := element(t, raw, "tr", "Small sample clinics")
	for _, want := range []string{
		results.RangeOf(5, 19).Words(),
		results.RangeOf(2, 19).Words(),
		results.RangeOf(1, 19).Words(),
	} {
		if !strings.Contains(smallRow, want) {
			t.Errorf("19-counted row %q lacks %q", smallRow, want)
		}
	}
	for _, unwanted := range []string{"per 100", "likely", "%"} {
		if strings.Contains(smallRow, unwanted) {
			t.Errorf("19-counted row %q shows a rate %q below %d counted", smallRow, unwanted, results.ShowRateFrom)
		}
	}

	enoughRow := element(t, raw, "tr", "Twenty counted clinics")
	for _, want := range []string{
		results.RangeOf(5, 20).Words(),
		results.RangeOf(2, 20).Words(),
		results.RangeOf(1, 20).Words(),
	} {
		if !strings.Contains(enoughRow, want) {
			t.Errorf("20-counted row %q lacks %q", enoughRow, want)
		}
	}
	if strings.Contains(enoughRow, "too few to say") {
		t.Errorf("20-counted row %q still says too few to say", enoughRow)
	}
}

func TestCampaignsShowWhoIsStillWaiting(t *testing.T) {
	f := newCompareFixture(t)

	c1, v1 := f.saveEmail(t, "Austin clinics", "active", "Austin, Texas")
	// Exactly SettleDays (14) days ago: counted.
	for range 4 {
		f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 20, sentDaysAgo: results.SettleDays})
	}
	// 13 days ago and 2 days ago: contacted recently, still waiting for replies.
	f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 13, sentDaysAgo: results.SettleDays - 1})
	f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 3, sentDaysAgo: 2})
	// Enrolled, not yet contacted: neither counted nor waiting for replies.
	f.seed(t, c1.ID, v1, "email", seedLead{enrolledDaysAgo: 1, sentDaysAgo: -1})

	c2, v2 := f.saveEmail(t, "Dallas clinics", "active", "Dallas, Texas")
	for range 3 {
		f.seed(t, c2.ID, v2, "email", seedLead{enrolledDaysAgo: 5, sentDaysAgo: 4})
	}

	raw := f.get(t, "/campaigns")
	plain := text(raw)

	row1 := element(t, raw, "tr", "Austin clinics")
	if !strings.Contains(row1, "2 waiting") {
		t.Errorf("Austin clinics row %q lacks '2 waiting'", row1)
	}
	row2 := element(t, raw, "tr", "Dallas clinics")
	if !strings.Contains(row2, "3 waiting") {
		t.Errorf("Dallas clinics row %q lacks '3 waiting'", row2)
	}

	// Total counted = 4, total waiting = 2 + 3 = 5.
	for _, want := range []string{
		"4 leads have had at least two weeks for replies to arrive; 5 contacted more recently are still waiting.",
		`What "counted" means: a contacted lead is counted once its first message was sent at least 14 days ago`,
		"5 contacted leads were first reached in the last two weeks and are still waiting for replies.",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("page lacks %q:\n%s", want, plain)
		}
	}
}

func TestCampaignsNameNoWinner(t *testing.T) {
	f := newCompareFixture(t)

	// Campaign A has 1 of 120 positive; Campaign B has 40 of 120 positive.
	// In an angle experiment this would be a clear difference, yet Campaigns
	// must keep creation order and name no campaign better or worse.
	cA, vA := f.saveEmail(t, "Quiet segment", "active", "Austin, Texas")
	for i := range 120 {
		reply := ""
		if i == 0 {
			reply = "interested"
		}
		f.seed(t, cA.ID, vA, "email", seedLead{enrolledDaysAgo: 30, sentDaysAgo: 20, replyClass: reply})
	}
	cB, vB := f.saveLinkedIn(t, "Busy segment", "active", "looking for developer")
	for i := range 120 {
		reply := ""
		if i < 40 {
			reply = "interested"
		}
		f.seed(t, cB.ID, vB, "linkedin", seedLead{enrolledDaysAgo: 30, sentDaysAgo: 20, replyClass: reply})
	}

	raw := f.get(t, "/campaigns")
	plain := text(raw)

	if !strings.Contains(plain, "Campaigns reach different audiences and channels, so none is named the winner") {
		t.Errorf("page lacks explanation that no campaign is named the winner:\n%s", plain)
	}
	if strings.Index(raw, "Quiet segment") > strings.Index(raw, "Busy segment") {
		t.Errorf("campaigns were re-ranked by rate instead of staying in creation order")
	}

	for _, name := range []string{"Quiet segment", "Busy segment"} {
		row := strings.ToLower(element(t, raw, "tr", name))
		for _, verdictWord := range []string{"winner", "loser", "ahead", "behind", "better", "worse", "best", "worst", "clear difference", "outperformed"} {
			if strings.Contains(row, verdictWord) {
				t.Errorf("row for %s contains ranking word %q: %q", name, verdictWord, row)
			}
		}
	}
	for _, verdictWord := range []string{"Clear difference", "No clear difference", "Too early to compare", "does better than", "outperformed"} {
		if strings.Contains(plain, verdictWord) {
			t.Errorf("page contains verdict text %q:\n%s", verdictWord, plain)
		}
	}
}

func TestCampaignsWindowChoice(t *testing.T) {
	f := newCompareFixture(t)
	c, v := f.saveEmail(t, "Austin clinics", "active", "Austin, Texas")

	// 2 leads in last 30 days (enrolled 20d ago, sent 18d ago).
	for range 2 {
		f.seed(t, c.ID, v, "email", seedLead{enrolledDaysAgo: 20, sentDaysAgo: 18})
	}
	// 3 leads between 30 and 90 days ago (enrolled 45d ago, sent 40d ago).
	for range 3 {
		f.seed(t, c.ID, v, "email", seedLead{enrolledDaysAgo: 45, sentDaysAgo: 40})
	}
	// 4 leads older than 90 days (enrolled 120d ago, sent 115d ago).
	for range 4 {
		f.seed(t, c.ID, v, "email", seedLead{enrolledDaysAgo: 120, sentDaysAgo: 115})
	}

	cases := []struct {
		path        string
		pressed     string
		subtitle    string
		wantCounted string
	}{
		{"/campaigns", `<a href="/campaigns?days=90"><span aria-pressed="true">90 days</span></a>`, "last 90 days", "5"},
		{"/campaigns?days=30", `<a href="/campaigns?days=30"><span aria-pressed="true">30 days</span></a>`, "last 30 days", "2"},
		{"/campaigns?days=90", `<a href="/campaigns?days=90"><span aria-pressed="true">90 days</span></a>`, "last 90 days", "5"},
		{"/campaigns?days=0", `<a href="/campaigns?days=0"><span aria-pressed="true">All</span></a>`, "all time", "9"},
		{"/campaigns?days=bogus", `<a href="/campaigns?days=90"><span aria-pressed="true">90 days</span></a>`, "last 90 days", "5"},
	}
	for _, tc := range cases {
		raw := f.get(t, tc.path)
		if !strings.Contains(raw, tc.pressed) {
			t.Errorf("GET %s lacks active window toggle %s:\n%s", tc.path, tc.pressed, raw)
		}
		if !strings.Contains(text(raw), tc.subtitle) {
			t.Errorf("GET %s lacks window label %q:\n%s", tc.path, tc.subtitle, text(raw))
		}
		row := element(t, raw, "tr", "Austin clinics")
		// Enrolled, Contacted (0 waiting), Counted all equal wantCounted.
		wantSeq := fmt.Sprintf("%s %s 0 waiting %s", tc.wantCounted, tc.wantCounted, tc.wantCounted)
		if !strings.Contains(row, wantSeq) {
			t.Errorf("GET %s row = %q, want %q", tc.path, row, wantSeq)
		}
	}
}
