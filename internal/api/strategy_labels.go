package api

import (
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// strategyRow is one line of the version history.
type strategyRow struct {
	ID           int64  `json:"id"`
	Version      int    `json:"version"`
	When         string `json:"when"`
	Status       string `json:"status"`
	StatusLabel  string `json:"status_label"`
	Origin       string `json:"origin"`
	Note         string `json:"note"`
	DictatedText string `json:"dictated_text"`
	FailReason   string `json:"fail_reason"`
	Editable     bool   `json:"editable"`
	CanView      bool   `json:"can_view"`
}

func (sr strategyReader) card(v strategy.Version) strategyVersion {
	c := strategyVersion{
		ID:           v.ID,
		Version:      v.Version,
		Status:       v.Status,
		StatusLabel:  strategyStatusLabel(v.Status),
		Origin:       sr.origin(v) + ", " + sr.clock.when(strategyStamp(v)),
		Summary:      strategySummary(v),
		DictatedText: v.DictatedText,
		FailReason:   v.FailReason,
		Missing:      append([]string{}, v.Missing...),
	}
	if len(v.Sections) > 0 {
		c.Section = &v.Sections[0]
	}
	return c
}

func (sr strategyReader) row(v strategy.Version) strategyRow {
	note := strategySummary(v)
	if v.Status == "proposed" && len(v.Missing) > 0 {
		note = countOf(len(v.Missing), "missing fact", "missing facts") + " listed; waiting for your decision"
	}
	return strategyRow{
		ID:           v.ID,
		Version:      v.Version,
		When:         sr.clock.when(strategyStamp(v)),
		Status:       v.Status,
		StatusLabel:  strategyStatusLabel(v.Status),
		Origin:       sr.origin(v),
		Note:         note,
		DictatedText: v.DictatedText,
		FailReason:   v.FailReason,
		Editable:     v.Status == "proposed",
		CanView:      len(v.Sections) > 0,
	}
}

func (sr strategyReader) origin(v strategy.Version) string {
	base := "Proposed by the agent"
	switch v.Origin {
	case "owner":
		base = "Edited by you"
	case "dictated":
		base = "From your own words"
	}
	if n, ok := sr.numbers[v.BasedOn]; ok && v.BasedOn != 0 {
		return fmt.Sprintf("%s, from version %d", base, n)
	}
	return base
}

// strategyStamp is when version v was decided, or made while undecided.
func strategyStamp(v strategy.Version) time.Time {
	if !v.DecidedAt.IsZero() {
		return v.DecidedAt
	}
	return v.CreatedAt
}

func strategyStatusLabel(status string) string {
	switch status {
	case "writing":
		return "Being written"
	case "proposed":
		return "Proposed"
	case "approved":
		return "Approved"
	case "superseded":
		return "Superseded"
	case "discarded":
		return "Discarded"
	case "failed":
		return "Failed"
	default:
		return "Draft"
	}
}

func strategySummary(v strategy.Version) string {
	switch v.Status {
	case "writing":
		return "The planning model is writing sections from your brief and profile."
	case "proposed":
		return "Waiting for your decision. Does not hunt or draft until approved."
	case "approved":
		return "In use now."
	case "superseded":
		return "Replaced when a newer version was approved."
	case "discarded":
		return "Set aside without approving."
	case "failed":
		return v.FailReason
	default:
		return ""
	}
}

// strategySubtitle is the screen's one line under its title, in two parts:
// the lead in bold and the rest.
func strategySubtitle(p strategyPage) (lead, rest string) {
	c, a := p.Candidate, p.Approved
	switch {
	case !p.HasBrief:
		return "Write the brief first.", "The agent plans its strategy from your brief and profile, and nothing runs until you approve a version."
	case c != nil && c.Status == "proposed" && a != nil:
		return fmt.Sprintf("Version %d is proposed and waiting for your decision,", c.Version),
			fmt.Sprintf("beside version %d which is running now. Nothing runs until you approve it.", a.Version)
	case c != nil && c.Status == "proposed":
		return fmt.Sprintf("Version %d is proposed and waiting for your decision.", c.Version),
			"Nothing hunts, scores or drafts until you approve it."
	case c != nil && c.Status == "writing" && a != nil:
		return fmt.Sprintf("Version %d is being written,", c.Version),
			fmt.Sprintf("while version %d keeps running unchanged.", a.Version)
	case c != nil && c.Status == "writing":
		return fmt.Sprintf("Version %d is being written.", c.Version), "Nothing runs until it finishes and you approve it."
	case a != nil:
		return fmt.Sprintf("Version %d is approved and running now.", a.Version),
			"The agent never changes its own strategy; edits and new proposals wait for your approval."
	default:
		return "No strategy yet.", "Nothing hunts, scores or drafts until you approve a version."
	}
}
