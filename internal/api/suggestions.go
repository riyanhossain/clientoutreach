package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

const staleSuggestionText = "This campaign changed after the suggestion was made, so it wasn't applied."

func (s *server) getSuggestions(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	if svc.Improve == nil || svc.Campaigns == nil {
		internalError(w, r, fmt.Errorf("suggestion services are unavailable"))
		return
	}
	now := svc.Clock.Now()
	res := svc.Results
	if res == nil {
		res = results.New(svc.DB, svc.Settings, svc.Clock)
	}
	week, err := res.WeekStart(r.Context(), now)
	if err != nil {
		internalError(w, r, err)
		return
	}
	all, err := svc.Improve.List(r.Context(), "")
	if err != nil {
		internalError(w, r, err)
		return
	}
	campaigns, err := suggestionCampaigns(r, svc, all)
	if err != nil {
		internalError(w, r, err)
		return
	}
	review, hasReview, err := svc.Improve.FindLatestReview(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	out := suggestionsJSON{
		UpdatedAt: now, SettleDays: results.SettleDays, QuietDays: improve.QuietDays,
		NextReviewAt: week.AddDate(0, 0, 7), Open: []suggestionJSON{}, Past: []suggestionJSON{},
	}
	if hasReview {
		v := buildReviewJSON(review, campaigns)
		out.Review = &v
	}
	for _, sg := range all {
		item := buildSuggestionJSON(sg, campaigns[sg.CampaignID])
		if sg.Status == "open" {
			out.Open = append(out.Open, item)
		} else {
			out.Past = append(out.Past, item)
		}
	}
	out.OpenCount = len(out.Open)
	writeJSON(w, http.StatusOK, out)
}

func suggestionCampaigns(r *http.Request, svc app.Services, all []improve.Suggestion) (map[int64]campaign.Campaign, error) {
	campaigns, err := svc.Campaigns.List(r.Context())
	if err != nil {
		return nil, err
	}
	out := make(map[int64]campaign.Campaign, len(campaigns))
	for _, c := range campaigns {
		out[c.ID] = c
	}
	for _, sg := range all {
		if _, ok := out[sg.CampaignID]; ok {
			continue
		}
		c, _, _, err := svc.Campaigns.Get(r.Context(), sg.CampaignID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[c.ID] = c
	}
	return out, nil
}

func buildReviewJSON(review improve.Review, campaigns map[int64]campaign.Campaign) reviewJSON {
	out := reviewJSON{ID: review.ID, WeekAt: review.WeekAt, CreatedAt: review.CreatedAt,
		Campaigns: []reviewCampaignJSON{}, Quality: []qualityRowJSON{}, Notes: review.Notes}
	for _, item := range review.Campaigns {
		c := campaigns[item.CampaignID]
		row := reviewCampaignJSON{
			CampaignID: item.CampaignID, Name: c.Name, Status: c.Status,
			Activity: reviewActivityJSON{
				FirstContacts: item.Activity.FirstContacts, Replies: item.Activity.Replies,
				Positive: item.Activity.Positive, Stops: item.Activity.Stops,
			},
			Recent: reviewArm(item.Recent), Earlier: reviewArm(item.Earlier),
			Trend: item.Trend.State, TrendBetter: item.Trend.Better, TrendWords: item.Trend.Words,
		}
		if row.Name == "" {
			row.Name = item.Name
		}
		if item.Experiment != nil {
			row.Experiment = &reviewExperimentJSON{Verdict: item.Experiment.Verdict.State, Words: item.Experiment.Verdict.Words}
		}
		out.Campaigns = append(out.Campaigns, row)
	}
	for _, q := range review.Quality {
		out.Quality = append(out.Quality, buildQualityRowJSON(q))
		out.Totals.Decided += q.Unchanged + q.Edited + q.Rejected
		out.Totals.Unchanged += q.Unchanged
		out.Totals.Edited += q.Edited
		out.Totals.Rejected += q.Rejected
		out.Totals.Trusted += q.Trusted
	}
	out.Totals.UnchangedRate = improvementRate(results.RangeOf(out.Totals.Unchanged, out.Totals.Decided))
	out.Totals.EditedRate = improvementRate(results.RangeOf(out.Totals.Edited, out.Totals.Decided))
	out.Totals.RejectedRate = improvementRate(results.RangeOf(out.Totals.Rejected, out.Totals.Decided))
	return out
}

func reviewArm(arm results.Arm) reviewArmJSON {
	return reviewArmJSON{
		Enrolled: arm.Enrolled, Contacted: arm.Contacted, Counted: arm.Counted,
		Positive: arm.Positive, Replied: arm.Replied, Stops: arm.Stops,
		Rate: improvementRate(arm.PositiveRate()),
	}
}

func buildSuggestionJSON(sg improve.Suggestion, c campaign.Campaign) suggestionJSON {
	item := suggestionJSON{
		ID: sg.ID, CampaignID: sg.CampaignID, CampaignName: c.Name, Kind: sg.Kind, Status: sg.Status,
		CreatedAt: sg.CreatedAt, VariantID: sg.VariantID, StepNo: sg.StepNo,
		NewName: sg.NewName, NewBrief: sg.NewBrief,
		Before: suggestionBeforeJSON{Angles: []suggestionAngleJSON{}, Steps: []suggestionStepJSON{}},
		Evidence: suggestionEvidenceJSON{
			From: sg.Evidence.From, To: sg.Evidence.To,
			Arms: []suggestionArmJSON{}, Steps: []suggestionStepEditJSON{}, Reasons: []suggestionReasonJSON{},
			Verdict: suggestionVerdictJSON{
				State: sg.Evidence.Verdict.State, Better: sg.Evidence.Verdict.Better,
				Worse: sg.Evidence.Verdict.Worse, Words: sg.Evidence.Verdict.Words,
			},
		},
	}
	if !sg.DecidedAt.IsZero() {
		decidedAt := sg.DecidedAt
		item.DecidedAt = &decidedAt
	}
	if item.CampaignName == "" {
		item.CampaignName = fmt.Sprintf("Campaign %d", sg.CampaignID)
	}
	for _, angle := range sg.Before.Variants {
		item.Before.Angles = append(item.Before.Angles, suggestionAngleJSON{ID: angle.ID, Name: angle.Name, Brief: angle.Brief})
	}
	for _, step := range sg.Before.Steps {
		item.Before.Steps = append(item.Before.Steps, suggestionStepJSON{
			StepNo: step.StepNo, OffsetDays: step.OffsetDays, Brief: step.Brief,
		})
	}
	for _, arm := range sg.Evidence.Arms {
		item.Evidence.Arms = append(item.Evidence.Arms, suggestionArmJSON{
			Name: arm.Name, Enrolled: arm.Enrolled, Contacted: arm.Contacted, Counted: arm.Counted,
			Replied: arm.Replied, Positive: arm.Positive, Stops: arm.Stops,
			PositiveRate: improvementRate(arm.PositiveRate()), ReplyRate: improvementRate(arm.ReplyRate()),
			StopRate: improvementRate(arm.StopRate()),
		})
	}
	for _, step := range sg.Evidence.Steps {
		item.Evidence.Steps = append(item.Evidence.Steps, suggestionStepEditJSON{
			StepNo: step.StepNo, Decided: step.Decided, Edited: step.Edited,
		})
	}
	for _, reason := range sg.Evidence.Reasons {
		item.Evidence.Reasons = append(item.Evidence.Reasons, suggestionReasonJSON{Text: reason.Text, Count: reason.Count})
	}
	return item
}

func buildQualityRowJSON(row results.QualityRow) qualityRowJSON {
	decided := row.Unchanged + row.Edited + row.Rejected
	return qualityRowJSON{
		Kind: row.Kind, PromptID: row.PromptID, PromptVersion: row.PromptVersion,
		Unchanged: row.Unchanged, Edited: row.Edited, Rejected: row.Rejected, Trusted: row.Trusted, Decided: decided,
		UnchangedRate: improvementRate(results.RangeOf(row.Unchanged, decided)),
		EditedRate:    improvementRate(results.RangeOf(row.Edited, decided)),
		RejectedRate:  improvementRate(results.RangeOf(row.Rejected, decided)),
	}
}

func (s *server) applySuggestion(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := suggestionID(w, r)
	if !ok {
		return
	}
	if svc.Improve == nil {
		notFound(w, "no_such_suggestion", "There is no suggestion with this ID.")
		return
	}
	err := svc.Improve.Apply(r.Context(), id)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, suggestionActionJSON{ID: id, Status: "applied"})
	case errors.Is(err, improve.ErrStale):
		conflict(w, "suggestion_stale", staleSuggestionText)
	case errors.Is(err, improve.ErrNotOpen):
		conflict(w, "suggestion_decided", "This suggestion was already decided, so nothing changed.")
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_suggestion", "There is no suggestion with this ID.")
	default:
		internalError(w, r, err)
	}
}

func (s *server) dismissSuggestion(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := suggestionID(w, r)
	if !ok {
		return
	}
	if svc.Improve == nil {
		notFound(w, "no_such_suggestion", "There is no suggestion with this ID.")
		return
	}
	err := svc.Improve.Dismiss(r.Context(), id)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, suggestionActionJSON{ID: id, Status: "dismissed"})
	case errors.Is(err, improve.ErrNotOpen):
		conflict(w, "suggestion_decided", "This suggestion was already decided, so nothing changed.")
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_suggestion", "There is no suggestion with this ID.")
	default:
		internalError(w, r, err)
	}
}

func suggestionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil || id <= 0 {
		notFound(w, "no_such_suggestion", "There is no suggestion with this ID.")
		return 0, false
	}
	return id, true
}

type suggestionActionJSON struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}
