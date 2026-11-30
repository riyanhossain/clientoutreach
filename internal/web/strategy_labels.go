package web

import (
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func strategyStatusLabel(status string) (label, pill string) {
	switch status {
	case "writing":
		return "Being written", "data"
	case "proposed":
		return "Proposed", "warn"
	case "approved":
		return "Approved", "pos"
	case "superseded":
		return "Superseded", ""
	case "discarded":
		return "Discarded", ""
	case "failed":
		return "Failed", "neg"
	default:
		return "Draft", ""
	}
}

func originLabel(v strategy.Version, numbers map[int64]int) string {
	var base string
	switch v.Origin {
	case "owner":
		base = "Edited by you"
	case "dictated":
		base = "From your own words"
	default:
		base = "Proposed by the bot"
	}
	if v.BasedOn != 0 {
		if n, ok := numbers[v.BasedOn]; ok {
			return fmt.Sprintf("%s, from version %d", base, n)
		}
	}
	return base
}

func versionSummary(v strategy.Version) string {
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

func strategySubtitle(v strategyView) (lead, rest string) {
	if !v.HasBrief {
		return "Write the brief first.", "The bot plans its strategy from your brief and profile, and nothing runs until you approve a version."
	}
	switch {
	case v.Candidate != nil && v.Candidate.Status == "proposed" && v.Approved != nil:
		return fmt.Sprintf("Version %d is proposed and waiting for your decision,", v.Candidate.Version),
			fmt.Sprintf("beside version %d which is running now. Nothing runs until you approve it.", v.Approved.Version)
	case v.Candidate != nil && v.Candidate.Status == "proposed":
		return fmt.Sprintf("Version %d is proposed and waiting for your decision.", v.Candidate.Version),
			"Nothing hunts, scores or drafts until you approve it."
	case v.Candidate != nil && v.Candidate.Status == "writing" && v.Approved != nil:
		return fmt.Sprintf("Version %d is being written,", v.Candidate.Version),
			fmt.Sprintf("while version %d keeps running unchanged.", v.Approved.Version)
	case v.Candidate != nil && v.Candidate.Status == "writing":
		return fmt.Sprintf("Version %d is being written.", v.Candidate.Version),
			"Nothing runs until it finishes and you approve it."
	case v.Approved != nil:
		return fmt.Sprintf("Version %d is approved and running now.", v.Approved.Version),
			"The bot never changes its own strategy; edits and new proposals wait for your approval."
	default:
		return "No strategy yet.", "Nothing hunts, scores or drafts until you approve a version."
	}
}

func historyRowOf(v strategy.Version, now time.Time, numbers map[int64]int) strategyHistoryRow {
	label, pill := strategyStatusLabel(v.Status)
	stamp := v.CreatedAt
	if !v.DecidedAt.IsZero() {
		stamp = v.DecidedAt
	}
	note := versionSummary(v)
	if v.Status == "proposed" && len(v.Missing) > 0 {
		if len(v.Missing) == 1 {
			note = "1 missing fact listed; waiting for your decision"
		} else {
			note = fmt.Sprintf("%d missing facts listed; waiting for your decision", len(v.Missing))
		}
	}
	return strategyHistoryRow{
		ID:           v.ID,
		Version:      int64(v.Version),
		When:         when(stamp, now),
		StatusLabel:  label,
		Pill:         pill,
		Origin:       originLabel(v, numbers),
		Note:         note,
		DictatedText: v.DictatedText,
		Failed:       v.Status == "failed",
		FailReason:   v.FailReason,
		Editable:     v.Status == "proposed",
		CanView:      len(v.Sections) > 0,
	}
}
