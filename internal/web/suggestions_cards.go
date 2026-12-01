package web

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

type suggestionNotice struct {
	Positive bool
	Lead     string
	Body     string
}

type angleBriefView struct {
	Name  string
	Brief string
}

type evidenceRow struct {
	Term        string
	Text        string
	Muted       bool
	StepEdited  string
	StepDecided string
	StepRange   string
	VerdictPill string
	VerdictCls  string
	Reasons     []reasonChip
}

type reasonChip struct {
	Label string
}

type suggestionCard struct {
	ID           int64
	CampaignID   int64
	HasCampaign  bool
	CampaignName string
	Kind         string
	KindLabel    string
	CreatedAt    string
	Primary      bool

	RetireAngle angleBriefView
	KeepAngles  []angleBriefView

	StepNo      int
	StepDay     int
	BeforeBrief string
	NewBrief    string

	CurrentAngle angleBriefView
	ProposedName string

	Evidence []evidenceRow
}

type pastSuggestionRow struct {
	CampaignID    int64
	HasCampaign   bool
	CampaignName  string
	KindLabel     string
	SuggestedDate string
	StatusLabel   string
	StatusClass   string
	What          string
	Outcome       string
	DecidedAt     string
	MobileSummary string
}

func buildOpenSuggestionCard(sg improve.Suggestion, c campaign.Campaign, hasCampaign, primary bool, loc *time.Location) suggestionCard {
	name := cmp.Or(c.Name, fmt.Sprintf("Campaign %d", sg.CampaignID))
	card := suggestionCard{
		ID:           sg.ID,
		CampaignID:   sg.CampaignID,
		HasCampaign:  hasCampaign,
		CampaignName: name,
		Kind:         sg.Kind,
		KindLabel:    suggestionKindLabel(sg.Kind),
		CreatedAt:    sg.CreatedAt.In(loc).Format("Mon 2 Jan, 15:04"),
		Primary:      primary,
		StepNo:       sg.StepNo,
		NewBrief:     sg.NewBrief,
		ProposedName: sg.NewName,
	}
	fromStr := sg.Evidence.From.In(loc).Format("Mon 2 Jan")
	toStr := sg.Evidence.To.In(loc).Format("Mon 2 Jan")
	switch sg.Kind {
	case improve.KindRetireVariant:
		fillRetireCard(&card, sg, fromStr, toStr)
	case improve.KindRewriteStep:
		fillRewriteCard(&card, sg, fromStr, toStr)
	case improve.KindTryVariant:
		fillTryCard(&card, sg, name, fromStr, toStr)
	}
	return card
}

func fillRetireCard(card *suggestionCard, sg improve.Suggestion, fromStr, toStr string) {
	card.RetireAngle, card.KeepAngles = splitRetireAngles(sg)
	card.Evidence = append(card.Evidence, evidenceRow{
		Term: "Window",
		Text: fmt.Sprintf("Leads enrolled %s to %s (counted contacts at least %d days old)", fromStr, toStr, results.SettleDays),
	})
	for _, a := range orderedArms(sg.Evidence.Arms, sg.Evidence.Verdict) {
		card.Evidence = append(card.Evidence, evidenceRow{Term: a.Name, Text: armEvidenceWords(a)})
	}
	vl, vc := verdictBadge(sg.Evidence.Verdict.State)
	card.Evidence = append(card.Evidence, evidenceRow{
		Term:        "Verdict",
		VerdictPill: vl,
		VerdictCls:  vc,
		Text:        sg.Evidence.Verdict.Words,
	})
}

func fillRewriteCard(card *suggestionCard, sg improve.Suggestion, fromStr, toStr string) {
	st := findBeforeStep(sg.Before.Steps, sg.StepNo)
	card.StepDay = st.OffsetDays
	card.BeforeBrief = st.Brief
	edit := findStepEdit(sg.Evidence.Steps, sg.StepNo)
	card.Evidence = append(card.Evidence,
		evidenceRow{
			Term: "Window",
			Text: fmt.Sprintf("%s sequences decided by you from %s to %s", comma(edit.Decided), fromStr, toStr),
		},
		evidenceRow{
			Term:        "How often you edited it",
			StepEdited:  comma(edit.Edited),
			StepDecided: comma(edit.Decided),
			StepRange:   results.RangeOf(edit.Edited, edit.Decided).Words(),
		},
	)
	if chips := formatReasonChips(sg.Evidence.Reasons); len(chips) > 0 {
		card.Evidence = append(card.Evidence, evidenceRow{Term: "Commonest rejections", Reasons: chips})
	}
	card.Evidence = append(card.Evidence, evidenceRow{
		Term:  "Written from",
		Text:  fmt.Sprintf("Your brief, your profile, the current sequence briefs, and your recent edits of Step %d", sg.StepNo),
		Muted: true,
	})
}

func fillTryCard(card *suggestionCard, sg improve.Suggestion, campaignName, fromStr, toStr string) {
	if len(sg.Before.Variants) > 0 {
		card.CurrentAngle = angleBriefView{Name: sg.Before.Variants[0].Name, Brief: sg.Before.Variants[0].Brief}
	}
	card.Evidence = append(card.Evidence, evidenceRow{
		Term: "Window",
		Text: fmt.Sprintf("Leads enrolled %s to %s (counted contacts at least %d days old)", fromStr, toStr, results.SettleDays),
	})
	for _, a := range sg.Evidence.Arms {
		term := "Current angle's results"
		if a.Name != "" {
			term = fmt.Sprintf("Current angle (%s)", a.Name)
		}
		card.Evidence = append(card.Evidence, evidenceRow{Term: term, Text: armEvidenceWords(a)})
	}
	if chips := formatReasonChips(sg.Evidence.Reasons); len(chips) > 0 {
		card.Evidence = append(card.Evidence, evidenceRow{Term: "Commonest rejections", Reasons: chips})
	}
	card.Evidence = append(card.Evidence, evidenceRow{
		Term:  "What happens next",
		Text:  fmt.Sprintf("Saves %s with two active angles; the next hourly check starts an experiment", campaignName),
		Muted: true,
	})
}

func buildPastSuggestionRow(sg improve.Suggestion, c campaign.Campaign, hasCampaign bool, through string, loc *time.Location) pastSuggestionRow {
	name := cmp.Or(c.Name, fmt.Sprintf("Campaign %d", sg.CampaignID))
	stLabel, stCls := suggestionStatusPill(sg.Status)
	decidedAt := sg.DecidedAt.In(loc).Format("Mon 2 Jan, 15:04")
	what := pastSuggestionWhat(sg)
	outcome := pastSuggestionOutcome(sg, name, through, loc)
	return pastSuggestionRow{
		CampaignID:    sg.CampaignID,
		HasCampaign:   hasCampaign,
		CampaignName:  name,
		KindLabel:     suggestionKindLabel(sg.Kind),
		SuggestedDate: sg.CreatedAt.In(loc).Format("Mon 2 Jan"),
		StatusLabel:   stLabel,
		StatusClass:   stCls,
		What:          what,
		Outcome:       outcome,
		DecidedAt:     decidedAt,
		MobileSummary: fmt.Sprintf("%s %s · %s", stLabel, decidedAt, outcome),
	}
}

func formatSuggestionNotice(kind string, sg improve.Suggestion, campaignName string, loc *time.Location) *suggestionNotice {
	switch {
	case kind == "applied" && sg.Status == "applied":
		return &suggestionNotice{
			Positive: true,
			Lead:     "Applied to " + campaignName + ":",
			Body: fmt.Sprintf("%s. %s is back to review all, so its next sequences wait for your approval.",
				appliedChangePhrase(sg), campaignName),
		}
	case kind == "stale" && sg.Status == "stale":
		return &suggestionNotice{
			Lead: "Not applied to " + campaignName + ":",
			Body: staleSuggestionMessage + " Outreach marked the suggestion Stale instead of overwriting edits you made since the weekly review.",
		}
	case kind == "dismissed" && sg.Status == "dismissed":
		until := sg.DecidedAt.In(loc).AddDate(0, 0, improve.QuietDays).Format("Mon 2 Jan")
		return &suggestionNotice{
			Lead: "Dismissed on " + campaignName + ":",
			Body: fmt.Sprintf("Outreach holds back the same suggestion for %d days (until %s).", improve.QuietDays, until),
		}
	case kind == "decided" && sg.Status != "open":
		stLabel, _ := suggestionStatusPill(sg.Status)
		return &suggestionNotice{
			Lead: "Already decided:",
			Body: fmt.Sprintf("This suggestion on %s was already decided (%s), so nothing changed.", campaignName, strings.ToLower(stLabel)),
		}
	default:
		return nil
	}
}

func appliedChangePhrase(sg improve.Suggestion) string {
	switch sg.Kind {
	case improve.KindRetireVariant:
		retire, keep := splitRetireAngles(sg)
		if len(keep) > 0 {
			return fmt.Sprintf("stopped using %q for new leads (kept %q)", retire.Name, keep[0].Name)
		}
		return fmt.Sprintf("stopped using %q for new leads", retire.Name)
	case improve.KindRewriteStep:
		st := findBeforeStep(sg.Before.Steps, sg.StepNo)
		return fmt.Sprintf("rewrote Step %d (Day %d)'s brief", sg.StepNo, st.OffsetDays)
	case improve.KindTryVariant:
		return fmt.Sprintf("added %q as a second active angle", sg.NewName)
	default:
		return "updated the campaign"
	}
}

func pastSuggestionWhat(sg improve.Suggestion) string {
	switch sg.Kind {
	case improve.KindRetireVariant:
		retire, keep := splitRetireAngles(sg)
		if len(keep) > 0 {
			return fmt.Sprintf("Stop using angle %q (kept %q)", retire.Name, keep[0].Name)
		}
		return fmt.Sprintf("Stop using angle %q", retire.Name)
	case improve.KindRewriteStep:
		st := findBeforeStep(sg.Before.Steps, sg.StepNo)
		return fmt.Sprintf("Rewrite Step %d (Day %d) brief", sg.StepNo, st.OffsetDays)
	case improve.KindTryVariant:
		return fmt.Sprintf("Try second angle %q", sg.NewName)
	default:
		return suggestionKindLabel(sg.Kind)
	}
}

func pastSuggestionOutcome(sg improve.Suggestion, campaignName, through string, loc *time.Location) string {
	switch sg.Status {
	case "applied":
		via := "Applied to campaign"
		if through == "strategy" {
			via = "Applied through strategy"
		}
		return fmt.Sprintf("%s · returned %s to review all.", via, campaignName)
	case "stale":
		return staleSuggestionMessage
	case "dismissed":
		until := sg.DecidedAt.In(loc).AddDate(0, 0, improve.QuietDays).Format("Mon 2 Jan")
		return fmt.Sprintf("Dismissed by you · same suggestion is held back for %d days (until %s).", improve.QuietDays, until)
	default:
		return ""
	}
}

func splitRetireAngles(sg improve.Suggestion) (angleBriefView, []angleBriefView) {
	var retire angleBriefView
	var keep []angleBriefView
	for _, v := range sg.Before.Variants {
		if v.ID == sg.VariantID {
			retire = angleBriefView{Name: v.Name, Brief: v.Brief}
		} else {
			keep = append(keep, angleBriefView{Name: v.Name, Brief: v.Brief})
		}
	}
	if retire.Name == "" && sg.Evidence.Verdict.Worse >= 0 && sg.Evidence.Verdict.Worse < len(sg.Evidence.Arms) {
		retire.Name = sg.Evidence.Arms[sg.Evidence.Verdict.Worse].Name
	}
	return retire, keep
}

func orderedArms(arms []results.Arm, v results.Verdict) []results.Arm {
	if len(arms) == 2 && v.Better == 1 && v.Worse == 0 {
		return []results.Arm{arms[1], arms[0]}
	}
	return arms
}

func findBeforeStep(steps []campaign.Step, stepNo int) campaign.Step {
	for _, st := range steps {
		if st.StepNo == stepNo {
			return st
		}
	}
	return campaign.Step{StepNo: stepNo}
}

func findStepEdit(edits []results.StepEdit, stepNo int) results.StepEdit {
	for _, e := range edits {
		if e.StepNo == stepNo {
			return e
		}
	}
	return results.StepEdit{StepNo: stepNo}
}

func formatReasonChips(reasons []results.Reason) []reasonChip {
	var out []reasonChip
	for _, r := range reasons {
		out = append(out, reasonChip{Label: fmt.Sprintf("%q · %d", r.Text, r.Count)})
	}
	return out
}

func armEvidenceWords(a results.Arm) string {
	pos := a.PositiveRate().Words()
	if a.Counted >= results.ShowRateFrom {
		pos = fmt.Sprintf("%s (%s of %s counted)", pos, comma(a.Positive), comma(a.Counted))
	}
	return fmt.Sprintf("Positive replies %s · all replies %s (%s) · stop requests %s (%s)",
		pos, a.ReplyRate().Words(), comma(a.Replied), a.StopRate().Words(), comma(a.Stops))
}

func suggestionKindLabel(kind string) string {
	switch kind {
	case improve.KindRetireVariant:
		return "Stop using an angle"
	case improve.KindRewriteStep:
		return "Rewrite a step's brief"
	case improve.KindTryVariant:
		return "Try a second angle"
	default:
		return "Suggestion"
	}
}

func suggestionStatusPill(status string) (string, string) {
	switch status {
	case "open":
		return "Open", "data"
	case "applied":
		return "Applied", "pos"
	case "dismissed":
		return "Dismissed", ""
	case "stale":
		return "Stale", "warn"
	default:
		return "Decided", ""
	}
}
