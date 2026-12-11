package api

import (
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

const maxQualityReasons = 10

func (s *server) getQuality(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	days := qualityWindowDays(r)
	now := svc.Clock.Now()
	var from time.Time
	if days > 0 {
		from = now.AddDate(0, 0, -days)
	}
	res := svc.Results
	if res == nil {
		res = results.New(svc.DB, svc.Settings, svc.Clock)
	}
	rows, err := res.Quality(r.Context(), from, time.Time{})
	if err != nil {
		internalError(w, r, err)
		return
	}
	reasons, err := res.Reasons(r.Context(), 0, from, time.Time{}, maxQualityReasons)
	if err != nil {
		internalError(w, r, err)
		return
	}
	checks, err := res.Checks(r.Context(), from, time.Time{})
	if err != nil {
		internalError(w, r, err)
		return
	}
	stepRows, trusted, err := qualitySteps(r, svc, res, from)
	if err != nil {
		internalError(w, r, err)
		return
	}
	out := qualityJSON{
		UpdatedAt: now, Days: days, Rows: []qualityRowJSON{}, Reasons: []qualityReasonJSON{},
		StepEdits: stepRows, TrustedCampaigns: trusted, ShowRateFrom: results.ShowRateFrom,
		Checks: qualityChecksJSON{
			FactChecked: checks.FactChecked, FactPassed: checks.FactPassed,
			Held: checks.FactChecked - checks.FactPassed, MissingFacts: checks.MissingFacts,
			Rate: improvementRate(results.RangeOf(checks.FactPassed, checks.FactChecked)),
		},
	}
	for _, row := range rows {
		decided := row.Unchanged + row.Edited + row.Rejected
		out.Rows = append(out.Rows, qualityRowJSON{
			Kind: row.Kind, PromptID: row.PromptID, PromptVersion: row.PromptVersion,
			Unchanged: row.Unchanged, Edited: row.Edited, Rejected: row.Rejected, Trusted: row.Trusted,
			Decided:       decided,
			UnchangedRate: improvementRate(results.RangeOf(row.Unchanged, decided)),
			EditedRate:    improvementRate(results.RangeOf(row.Edited, decided)),
			RejectedRate:  improvementRate(results.RangeOf(row.Rejected, decided)),
		})
		out.Totals.Decided += decided
		out.Totals.Unchanged += row.Unchanged
		out.Totals.Edited += row.Edited
		out.Totals.Rejected += row.Rejected
		out.Totals.Trusted += row.Trusted
	}
	out.Totals.UnchangedRate = improvementRate(results.RangeOf(out.Totals.Unchanged, out.Totals.Decided))
	for _, reason := range reasons {
		out.Reasons = append(out.Reasons, qualityReasonJSON{Text: reason.Text, Count: reason.Count})
	}
	writeJSON(w, http.StatusOK, out)
}

func qualityWindowDays(r *http.Request) int {
	switch r.URL.Query().Get("days") {
	case "90":
		return 90
	case "0":
		return 0
	default:
		return 30
	}
}

func qualitySteps(r *http.Request, svc app.Services, res *results.Service, from time.Time) ([]qualityStepJSON, []string, error) {
	if svc.Campaigns == nil {
		return []qualityStepJSON{}, []string{}, nil
	}
	campaigns, err := svc.Campaigns.List(r.Context())
	if err != nil {
		return nil, nil, err
	}
	rows := []qualityStepJSON{}
	trusted := []string{}
	for _, c := range campaigns {
		if svc.Approvals != nil {
			level, _, err := svc.Approvals.Trust(r.Context(), c.ID)
			if err != nil {
				return nil, nil, err
			}
			if level == "trusted" {
				trusted = append(trusted, c.Name)
			}
		}
		edits, err := res.StepEdits(r.Context(), c.ID, from, time.Time{})
		if err != nil {
			return nil, nil, err
		}
		if len(edits) == 0 {
			continue
		}
		_, steps, _, err := svc.Campaigns.Get(r.Context(), c.ID)
		if err != nil {
			return nil, nil, err
		}
		offsets := make(map[int]int, len(steps))
		for _, step := range steps {
			offsets[step.StepNo] = step.OffsetDays
		}
		for _, edit := range edits {
			offset, hasOffset := offsets[edit.StepNo]
			rows = append(rows, qualityStepJSON{
				CampaignID: c.ID, Campaign: c.Name, StepNo: edit.StepNo,
				OffsetDays: offset, HasOffset: hasOffset, Decided: edit.Decided, Edited: edit.Edited,
				Flagged: edit.Decided >= improve.MinDecided && edit.Edited*3 >= edit.Decided,
				Rate:    improvementRate(results.RangeOf(edit.Edited, edit.Decided)),
			})
		}
	}
	return rows, trusted, nil
}
