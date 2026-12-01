package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

const maxRejectionReasons = 10

type qualityView struct {
	Days            int
	Updated         string
	SubtitleLead    string
	SubtitleRest    string
	RejectedSummary string

	UnchangedEnough bool
	UnchangedKPIVal string
	UnchangedKPICap string
	TotalDecidedFmt string
	TotalTrustedFmt string

	FactEnough      bool
	FactKPIVal      string
	FactKPICap      string
	FactCheckedFmt  string
	FactChecksLine  string
	FactCheckBar    string
	FactChecksNote  string
	MissingFacts    int
	MissingFactsFmt string

	Rows     []qualityRowView
	Reasons  []qualityReasonView
	StepRows []qualityStepRowView
}

type qualityRowView struct {
	Kind       string
	Prompt     string
	MobileLine string
	Decided    string
	Unchanged  qualityRate
	Edited     qualityRate
	Rejected   qualityRate
	Trusted    int
	TrustedLbl string
	TrustNote  string
}

type qualityRate struct {
	Enough   bool
	Per100   string
	Likely   string
	Fraction string
	BarWidth string
}

type qualityReasonView struct {
	Text  string
	Count string
}

type qualityStepRowView struct {
	FirstInCampaign bool
	Campaign        string
	DecidedNote     string
	StepNo          int
	HasOffset       bool
	OffsetDays      int
	Flagged         bool
	EditedFmt       string
	DecidedFmt      string
	Share           qualityRate
}

func (s *Server) qualityPage(w http.ResponseWriter, r *http.Request) {
	days := 30
	switch r.URL.Query().Get("days") {
	case "90":
		days = 90
	case "0":
		days = 0
	}
	v, err := s.buildQualityView(r.Context(), days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "quality/quality", v)
}

func (s *Server) resultsService() *results.Service {
	if s.d.Results != nil {
		return s.d.Results
	}
	return results.New(s.d.DB, s.d.Settings, s.d.Clock)
}

func (s *Server) buildQualityView(ctx context.Context, days int) (qualityView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return qualityView{}, err
	}
	var from time.Time
	if days > 0 {
		from = now.AddDate(0, 0, -days)
	}
	res := s.resultsService()
	rows, err := res.Quality(ctx, from, time.Time{})
	if err != nil {
		return qualityView{}, err
	}
	reasons, err := res.Reasons(ctx, 0, from, time.Time{}, maxRejectionReasons)
	if err != nil {
		return qualityView{}, err
	}
	checks, err := res.Checks(ctx, from, time.Time{})
	if err != nil {
		return qualityView{}, err
	}
	stepRows, trustedNames, err := s.loadQualityCampaigns(ctx, res, from)
	if err != nil {
		return qualityView{}, err
	}
	v := qualityView{Days: days, Updated: now.Format("15:04"), StepRows: stepRows}
	fillQualityRows(&v, rows, trustedNames, days)
	fillQualityReasons(&v, reasons)
	fillQualityChecks(&v, checks)
	return v, nil
}

func (s *Server) loadQualityCampaigns(ctx context.Context, res *results.Service, from time.Time) ([]qualityStepRowView, []string, error) {
	if s.d.Campaigns == nil {
		return nil, nil, nil
	}
	campaigns, err := s.d.Campaigns.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	var stepRows []qualityStepRowView
	var trustedNames []string
	for _, c := range campaigns {
		if s.d.Approvals != nil {
			level, _, err := s.d.Approvals.Trust(ctx, c.ID)
			if err != nil {
				return nil, nil, err
			}
			if level == "trusted" {
				trustedNames = append(trustedNames, c.Name)
			}
		}
		rows, err := s.campaignStepRows(ctx, res, c.ID, c.Name, from)
		if err != nil {
			return nil, nil, err
		}
		stepRows = append(stepRows, rows...)
	}
	return stepRows, trustedNames, nil
}

func (s *Server) campaignStepRows(ctx context.Context, res *results.Service, campaignID int64, name string, from time.Time) ([]qualityStepRowView, error) {
	edits, err := res.StepEdits(ctx, campaignID, from, time.Time{})
	if err != nil || len(edits) == 0 {
		return nil, err
	}
	_, steps, _, err := s.d.Campaigns.Get(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	offsets := make(map[int]int, len(steps))
	for _, st := range steps {
		offsets[st.StepNo] = st.OffsetDays
	}
	out := make([]qualityStepRowView, len(edits))
	for i, se := range edits {
		off, hasOff := offsets[se.StepNo]
		out[i] = qualityStepRowView{
			FirstInCampaign: i == 0,
			Campaign:        name,
			DecidedNote:     countOfFmt(se.Decided, "sequence", "sequences") + " decided by you",
			StepNo:          se.StepNo,
			HasOffset:       hasOff,
			OffsetDays:      off,
			Flagged:         se.Decided >= improve.MinDecided && se.Edited*3 >= se.Decided,
			EditedFmt:       formatInt(se.Edited),
			DecidedFmt:      formatInt(se.Decided),
			Share:           newQualityRate(se.Edited, se.Decided, 60),
		}
	}
	return out, nil
}

func fillQualityRows(v *qualityView, rows []results.QualityRow, trustedNames []string, days int) {
	var totalDecided, totalUnchanged, totalEdited, totalRejected, totalTrusted int
	seqTrustNote := trustedSequenceNote(trustedNames)
	for _, q := range rows {
		decided := q.Unchanged + q.Edited + q.Rejected
		totalDecided += decided
		totalUnchanged += q.Unchanged
		totalEdited += q.Edited
		totalRejected += q.Rejected
		totalTrusted += q.Trusted

		mobile := fmt.Sprintf("%s of %s unchanged: too few to say", formatInt(q.Unchanged), formatInt(decided))
		if decided >= results.ShowRateFrom {
			mobile = fmt.Sprintf("%s decided · %s unchanged", formatInt(decided), results.RangeOf(q.Unchanged, decided).Words())
		}
		v.Rows = append(v.Rows, qualityRowView{
			Kind:       qualityKindLabel(q.Kind),
			Prompt:     qualityPromptLabel(q.PromptID, q.PromptVersion),
			MobileLine: mobile,
			Decided:    formatInt(decided),
			Unchanged:  newQualityRate(q.Unchanged, decided, 100),
			Edited:     newQualityRate(q.Edited, decided, 0),
			Rejected:   newQualityRate(q.Rejected, decided, 0),
			Trusted:    q.Trusted,
			TrustedLbl: countOfFmt(q.Trusted, "sequence", "sequences"),
			TrustNote:  rowTrustNote(q.Kind, q.Trusted, seqTrustNote),
		})
	}
	fillQualityTotals(v, totalDecided, totalUnchanged, totalEdited, totalRejected, totalTrusted, days)
}

func fillQualityTotals(v *qualityView, decided, unchanged, edited, rejected, trusted, days int) {
	v.TotalDecidedFmt = formatInt(decided)
	v.TotalTrustedFmt = formatInt(trusted)
	r := results.RangeOf(unchanged, decided)
	if decided >= results.ShowRateFrom {
		v.UnchangedEnough = true
		v.UnchangedKPIVal = fmt.Sprintf("%.0f", 100*float64(unchanged)/float64(decided))
		v.UnchangedKPICap = fmt.Sprintf("likely %.0f to %.0f · %s of %s decided by you",
			100*r.Low, 100*r.High, formatInt(unchanged), formatInt(decided))
	} else {
		v.UnchangedKPIVal = formatInt(unchanged)
		v.UnchangedKPICap = "too few to say · decided by you"
	}
	if days > 0 {
		v.RejectedSummary = fmt.Sprintf("%s rejected in %d days", formatInt(rejected), days)
	} else {
		v.RejectedSummary = fmt.Sprintf("%s rejected", formatInt(rejected))
	}
	fillQualitySubtitle(v, decided, unchanged, edited, rejected, trusted, days)
}

func fillQualitySubtitle(v *qualityView, decided, unchanged, edited, rejected, trusted, days int) {
	trustedSentence := ""
	switch {
	case trusted == 1:
		trustedSentence = "1 trusted sequence went out on its own and is counted apart."
	case trusted > 1:
		trustedSentence = fmt.Sprintf("%s trusted sequences went out on their own and are counted apart.", formatInt(trusted))
	}
	if decided == 0 {
		if days > 0 {
			v.SubtitleLead = fmt.Sprintf("No drafts decided by you in the last %d days.", days)
		} else {
			v.SubtitleLead = "No drafts decided by you yet."
		}
		if trustedSentence != "" {
			v.SubtitleRest = trustedSentence
		} else {
			v.SubtitleRest = "Approve, edit or reject drafts on Approvals to measure each prompt here."
		}
		return
	}
	if days > 0 {
		v.SubtitleLead = fmt.Sprintf("%s decided by you in the last %d days:", countOfFmt(decided, "draft", "drafts"), days)
	} else {
		v.SubtitleLead = fmt.Sprintf("%s decided by you:", countOfFmt(decided, "draft", "drafts"))
	}
	v.SubtitleRest = fmt.Sprintf("%s approved as written, %s edited first, and %s rejected.",
		formatInt(unchanged), formatInt(edited), formatInt(rejected))
	if trustedSentence != "" {
		v.SubtitleRest += " " + trustedSentence
	}
}

func fillQualityReasons(v *qualityView, reasons []results.Reason) {
	for _, r := range reasons {
		v.Reasons = append(v.Reasons, qualityReasonView{
			Text:  r.Text,
			Count: formatInt(r.Count),
		})
	}
}

func fillQualityChecks(v *qualityView, c results.Checks) {
	v.FactCheckedFmt = formatInt(c.FactChecked)
	v.MissingFacts = c.MissingFacts
	v.MissingFactsFmt = formatInt(c.MissingFacts)
	held := c.FactChecked - c.FactPassed
	r := results.RangeOf(c.FactPassed, c.FactChecked)

	if c.FactChecked >= results.ShowRateFrom {
		pct := 100 * float64(c.FactPassed) / float64(c.FactChecked)
		v.FactEnough = true
		v.FactKPIVal = fmt.Sprintf("%.0f", pct)
		v.FactKPICap = fmt.Sprintf("likely %.0f to %.0f · %s of %s (%s held for you)",
			100*r.Low, 100*r.High, formatInt(c.FactPassed), formatInt(c.FactChecked), formatInt(held))
		v.FactChecksLine = fmt.Sprintf("%s of %s · %s", formatInt(c.FactPassed), formatInt(c.FactChecked), r.Words())
		v.FactCheckBar = fmt.Sprintf("%.0f%%", pct)
	} else {
		v.FactKPIVal = formatInt(c.FactPassed)
		if c.FactChecked == 0 {
			v.FactKPICap = "too few to say · none checked yet"
		} else {
			v.FactKPICap = fmt.Sprintf("too few to say (%s held for you)", formatInt(held))
		}
		v.FactChecksLine = r.Words()
	}

	const base = "On a trusted campaign, a separate check matches every factual claim in a draft to stored site evidence or your profile. "
	switch {
	case c.FactChecked == 0:
		v.FactChecksNote = base + "No fact checks ran in this window."
	case held == 0:
		v.FactChecksNote = base + "Every checked draft matched and went through."
	case held == 1:
		v.FactChecksNote = base + "The 1 draft with an unmatched statement waited on Approvals instead of sending."
	default:
		v.FactChecksNote = fmt.Sprintf("%sThe %s drafts with an unmatched statement waited on Approvals instead of sending.", base, formatInt(held))
	}
}
