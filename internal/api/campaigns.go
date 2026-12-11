package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

func campaignWindowDays(r *http.Request) int {
	switch r.URL.Query().Get("days") {
	case "30":
		return 30
	case "0":
		return 0
	default:
		return 90
	}
}

func (s *server) getCampaigns(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	days := campaignWindowDays(r)
	arms, err := campaignArms(r, svc, days)
	if err != nil {
		internalError(w, r, err)
		return
	}
	response, err := campaignListResponse(r, svc, days, arms)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func campaignArms(r *http.Request, svc app.Services, days int) ([]results.Arm, error) {
	var from time.Time
	if days > 0 {
		from = svc.Clock.Now().AddDate(0, 0, -days)
	}
	res := svc.Results
	if res == nil {
		res = results.New(svc.DB, svc.Settings, svc.Clock)
	}
	return res.Campaigns(r.Context(), from, time.Time{})
}

func campaignListResponse(r *http.Request, svc app.Services, days int, arms []results.Arm) (campaignListJSON, error) {
	all, err := svc.Campaigns.List(r.Context())
	if err != nil {
		return campaignListJSON{}, err
	}
	byID := make(map[int64]campaign.Campaign, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	rows, totals, totalCost := campaignListRows(r, svc, arms, byID)
	return campaignListJSON{
		Days: days, Campaigns: rows,
		Totals: campaignListTotalsJSON{
			Enrolled: totals.Enrolled, Contacted: totals.Contacted,
			Counted: totalsCounted(arms), Positive: totals.Replied,
			Waiting: totals.Waiting, CostMicros: totalCost,
		},
		SettleDays: results.SettleDays, ShowRateFrom: results.ShowRateFrom,
	}, nil
}

func campaignListRows(_ *http.Request, _ app.Services, arms []results.Arm, byID map[int64]campaign.Campaign) ([]campaignListRowJSON, campaignDetailCountsJSON, int64) {
	rows := make([]campaignListRowJSON, 0, len(arms))
	totals := campaignDetailCountsJSON{}
	var totalCost int64
	for _, arm := range arms {
		row := campaignListRow(arm, byID[arm.CampaignID])
		rows = append(rows, row)
		totals.Enrolled += arm.Enrolled
		totals.Contacted += arm.Contacted
		totals.Replied += arm.Positive
		totals.Waiting += row.Waiting
		totalCost += arm.CostMicros
	}
	return rows, totals, totalCost
}

func totalsCounted(arms []results.Arm) int {
	total := 0
	for _, arm := range arms {
		total += arm.Counted
	}
	return total
}

func (s *server) createCampaign(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var body campaignSaveJSON
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	c, steps, variants, err := campaignFromSave(body, campaign.Campaign{})
	if err != nil {
		internalError(w, r, err)
		return
	}
	saved, err := svc.Campaigns.Save(r.Context(), c, steps, variants)
	if err != nil {
		campaignSaveError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, campaignDetailID(saved.ID))
}

func campaignSaveError(w http.ResponseWriter, r *http.Request, err error) {
	fields := campaignSaveFields(err)
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
		return
	}
	internalError(w, r, err)
}

func campaignSaveFields(err error) map[string]string {
	cases := []struct {
		prefix, field string
	}{
		{"campaign name", "name"}, {"segment", "segment"},
		{"channel", "channel"}, {"source", "channel"},
		{"daily cap", "daily_cap"}, {"min score", "min_score"},
		{"step", "steps"}, {"variant", "variants"},
	}
	for _, c := range cases {
		if strings.Contains(strings.ToLower(err.Error()), c.prefix) {
			return map[string]string{c.field: campaignInnermost(err)}
		}
	}
	return nil
}

func campaignInnermost(err error) string {
	for err != nil {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err.Error()
		}
		next := u.Unwrap()
		if next == nil {
			return err.Error()
		}
		err = next
	}
	return "The campaign could not be saved."
}

func (s *server) getCampaign(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, err := campaignID(w, r)
	if err != nil {
		return
	}
	c, steps, variants, err := svc.Campaigns.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	detail, err := buildCampaignDetail(r, svc, c, steps, variants)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func campaignID(w http.ResponseWriter, r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
	}
	return id, err
}

func (s *server) patchCampaign(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, err := campaignID(w, r)
	if err != nil {
		return
	}
	var body campaignSaveJSON
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if body.Trust != nil {
		if !s.patchCampaignTrust(w, r, svc, id, body.Trust) {
			return
		}
		if campaignSaveOnlyTrust(body) {
			s.getCampaign(w, r, nil, svc)
			return
		}
	}
	s.patchCampaignFields(w, r, svc, id, body)
}

func (s *server) patchCampaignTrust(w http.ResponseWriter, r *http.Request, svc app.Services, id int64, level *string) bool {
	if *level != "review_all" {
		invalid(w, map[string]string{"trust": "Trust can only be returned to review all."})
		return false
	}
	if err := svc.Approvals.SetTrust(r.Context(), id, "review_all", "owner"); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			notFound(w, "no_such_campaign", "There is no campaign with this ID.")
		} else {
			internalError(w, r, err)
		}
		return false
	}
	return true
}

func campaignSaveOnlyTrust(body campaignSaveJSON) bool {
	return body.Name == nil && body.Segment == nil && body.Source == nil && body.SourceConfig == nil &&
		body.Channel == nil && body.Countries == nil && body.DailyCap == nil && body.MinScore == nil &&
		body.Status == nil && body.Steps == nil && body.Variants == nil
}

func (s *server) patchCampaignFields(w http.ResponseWriter, r *http.Request, svc app.Services, id int64, body campaignSaveJSON) {
	stored, steps, variants, err := svc.Campaigns.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	c, saveSteps, saveVariants, err := campaignFromSave(body, stored)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if body.Steps == nil {
		saveSteps = steps
	}
	if body.Variants == nil {
		saveVariants = variants
	}
	saved, err := svc.Campaigns.Save(r.Context(), c, saveSteps, saveVariants)
	if err != nil {
		campaignSaveError(w, r, err)
		return
	}
	s.getCampaign(w, r, nil, svc)
	_ = saved
}
