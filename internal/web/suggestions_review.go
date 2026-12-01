package web

import (
	"cmp"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

type suggestionsView struct {
	SubBold        string
	SubRest        string
	SettleDays     int
	QuietDays      int
	NextReviewDate string
	OpenCount      int
	Notice         *suggestionNotice
	Review         *reviewView
	Open           []suggestionCard
	Past           []pastSuggestionRow
}

type reviewView struct {
	WeekLabel      string
	ShortWeekCol   string
	WrittenAt      string
	Campaigns      []reviewCampaignRow
	Experiments    []reviewExperimentRow
	QualityDecided string
	QualitySummary string
	QualityRows    []reviewQualityRow
	Notes          []string
}

type reviewCampaignRow struct {
	Name          string
	MobileSummary string
	Activity      string
	ActivityMuted bool
	TrendBadge    string
	TrendClass    string
	TrendWords    string
}

type reviewExperimentRow struct {
	CampaignName string
	PillLabel    string
	PillClass    string
	Words        string
}

type reviewQualityRow struct {
	KindLabel   string
	PromptLabel string
	Decided     string
	Approved    rateCell
	Trusted     string
	HasTrusted  bool
}

func fillSuggestionsSubtitle(v *suggestionsView) {
	v.SubRest = "Every suggestion shows the counts and ranges behind it, and nothing changes until you press Apply."
	switch {
	case v.Review != nil && v.OpenCount > 0:
		v.SubBold = fmt.Sprintf("%s from the weekly review of %s.",
			countOf(v.OpenCount, "open suggestion", "open suggestions"), v.Review.WeekLabel)
	case v.Review != nil:
		v.SubBold = fmt.Sprintf("No open suggestions from the weekly review of %s.", v.Review.WeekLabel)
	case v.OpenCount > 0:
		v.SubBold = fmt.Sprintf("%s waiting for your decision.",
			countOf(v.OpenCount, "open suggestion", "open suggestions"))
	default:
		v.SubBold = "No weekly review yet."
	}
}

func buildReviewView(rev improve.Review, campaigns map[int64]campaign.Campaign, loc *time.Location) reviewView {
	weekStart := rev.WeekAt.In(loc)
	weekSun := weekStart.AddDate(0, 0, 6)
	shortCol := fmt.Sprintf("That week (%s–%s)", weekStart.Format("2 Jan"), weekSun.Format("2 Jan"))
	if weekStart.Month() == weekSun.Month() {
		shortCol = fmt.Sprintf("That week (%d–%d %s)", weekStart.Day(), weekSun.Day(), weekSun.Format("Jan"))
	}
	rv := reviewView{
		WeekLabel:    weekStart.Format("Mon 2 Jan") + " to " + weekSun.Format("Mon 2 Jan"),
		ShortWeekCol: shortCol,
		WrittenAt:    rev.CreatedAt.In(loc).Format("Mon 2 Jan, 15:04"),
		Notes:        rev.Notes,
	}
	for _, cw := range rev.Campaigns {
		c := campaigns[cw.CampaignID]
		name := cmp.Or(c.Name, cw.Name)
		actText, actMuted := formatWeeklyActivity(cw.Activity, c.Status)
		badge, cls, words := formatTrend(cw)
		rv.Campaigns = append(rv.Campaigns, reviewCampaignRow{
			Name:          name,
			MobileSummary: fmt.Sprintf("%d sent · %s", cw.Activity.FirstContacts, words),
			Activity:      actText,
			ActivityMuted: actMuted,
			TrendBadge:    badge,
			TrendClass:    cls,
			TrendWords:    words,
		})
		if cw.Experiment != nil {
			lbl, pcls := verdictBadge(cw.Experiment.Verdict.State)
			rv.Experiments = append(rv.Experiments, reviewExperimentRow{
				CampaignName: name,
				PillLabel:    lbl,
				PillClass:    pcls,
				Words:        cw.Experiment.Verdict.Words,
			})
		}
	}
	fillReviewQuality(&rv, rev.Quality)
	return rv
}

func formatWeeklyActivity(a results.Activity, status string) (string, bool) {
	if a.FirstContacts == 0 && a.Replies == 0 {
		if status == "paused" {
			return "Paused · 0 sent, 0 replies", true
		}
		return "0 first contacts · 0 replies", true
	}
	first := countOf(a.FirstContacts, "first contact", "first contacts")
	if a.Replies == 0 && a.Positive == 0 && a.Stops == 0 {
		return first + " · 0 replies", false
	}
	detail := fmt.Sprintf("%d positive", a.Positive)
	if a.Stops > 0 {
		detail += fmt.Sprintf(", %d stop", a.Stops)
	}
	return fmt.Sprintf("%s · %s (%s)", first, countOf(a.Replies, "reply", "replies"), detail), false
}

func formatTrend(cw improve.CampaignWeek) (badge, pillCls, words string) {
	words = cw.Trend.Words
	switch {
	case cw.Trend.State == "clear" && cw.Trend.Better == 0:
		if words == "" {
			words = fmt.Sprintf("Improved: %s positive replies in the recent 28 days (%d counted), up from %s in the earlier 28 days (%d counted).",
				cw.Recent.PositiveRate().Words(), cw.Recent.Counted, cw.Earlier.PositiveRate().Words(), cw.Earlier.Counted)
		}
		return "Improved", "pos", words
	case cw.Trend.State == "clear" && cw.Trend.Better == 1:
		if words == "" {
			words = fmt.Sprintf("Declined: %s positive replies in the recent 28 days (%d counted), down from %s in the earlier 28 days (%d counted).",
				cw.Recent.PositiveRate().Words(), cw.Recent.Counted, cw.Earlier.PositiveRate().Words(), cw.Earlier.Counted)
		}
		return "Declined", "neg", words
	case cw.Trend.State == "mixed":
		if words == "" {
			words = "More positive replies in one window, but more stop requests as well."
		}
		return "Mixed", "warn", words
	case cw.Trend.State == "no_clear_difference":
		if words == "" {
			words = fmt.Sprintf("No clear difference: %s recent (%d counted) against %s earlier (%d counted).",
				cw.Recent.PositiveRate().Words(), cw.Recent.Counted, cw.Earlier.PositiveRate().Words(), cw.Earlier.Counted)
		}
		return "No clear difference", "", words
	default:
		if words == "" {
			words = fmt.Sprintf("Recent window has %d of %d counted contacts needed (%d earlier), so it is too early to call a trend.",
				cw.Recent.Counted, results.MinCounted, cw.Earlier.Counted)
		}
		return "Too early", "", words
	}
}

func fillReviewQuality(rv *reviewView, rows []results.QualityRow) {
	var decided, unchanged, edited, rejected, trusted int
	for _, q := range rows {
		d := q.Unchanged + q.Edited + q.Rejected
		decided += d
		unchanged += q.Unchanged
		edited += q.Edited
		rejected += q.Rejected
		trusted += q.Trusted
		rv.QualityRows = append(rv.QualityRows, reviewQualityRow{
			KindLabel:   qualityKindLabel(q.Kind),
			PromptLabel: qualityPromptLabel(q.PromptID, q.PromptVersion),
			Decided:     comma(d),
			Approved:    rateCellOf(results.RangeOf(q.Unchanged, d), false),
			Trusted:     fmt.Sprintf("%s trusted", comma(q.Trusted)),
			HasTrusted:  q.Trusted > 0,
		})
	}
	rv.QualityDecided = comma(decided)
	if len(rows) == 0 {
		return
	}
	seqWord := "sequences"
	if trusted == 1 {
		seqWord = "sequence"
	}
	if decided == 0 {
		rv.QualitySummary = fmt.Sprintf("0 drafts decided by you; %s trusted %s sent apart.", comma(trusted), seqWord)
		return
	}
	rv.QualitySummary = fmt.Sprintf("Overall: approved as written %s (%s of %s), edited %s (%s of %s), rejected %s (%s of %s); %s trusted %s sent apart.",
		results.RangeOf(unchanged, decided).Words(), comma(unchanged), comma(decided),
		results.RangeOf(edited, decided).Words(), comma(edited), comma(decided),
		results.RangeOf(rejected, decided).Words(), comma(rejected), comma(decided),
		comma(trusted), seqWord)
}
