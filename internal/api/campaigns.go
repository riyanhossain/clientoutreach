package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

type campaignStepJSON struct {
	StepNo     int    `json:"step_no"`
	OffsetDays int    `json:"offset_days"`
	Brief      string `json:"brief"`
}

type campaignVariantJSON struct {
	ID     int64                     `json:"id,omitempty"`
	Name   string                    `json:"name"`
	Brief  string                    `json:"brief"`
	Active bool                      `json:"active"`
	Count  *campaignVariantCountJSON `json:"counts,omitempty"`
}

type campaignVariantCountJSON struct {
	Enrolled int `json:"enrolled"`
	Sent     int `json:"sent"`
	Replied  int `json:"replied"`
	Positive int `json:"positive"`
}

type campaignRateJSON struct {
	Count int     `json:"count"`
	Of    int     `json:"of"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
	Words string  `json:"words"`
}

type campaignListRowJSON struct {
	ID              int64            `json:"id"`
	Name            string           `json:"name"`
	Segment         string           `json:"segment"`
	Source          string           `json:"source"`
	Channel         string           `json:"channel"`
	Status          string           `json:"status"`
	Countries       []string         `json:"countries"`
	Enrolled        int              `json:"enrolled"`
	Contacted       int              `json:"contacted"`
	Waiting         int              `json:"waiting"`
	Counted         int              `json:"counted"`
	Replies         campaignRateJSON `json:"replies"`
	Positive        campaignRateJSON `json:"positive"`
	Stops           campaignRateJSON `json:"stops"`
	CostMicros      int64            `json:"cost_micros"`
	CostPerPositive *int64           `json:"cost_per_positive,omitempty"`
}

type campaignSaveJSON struct {
	Name         *string                `json:"name"`
	Segment      *string                `json:"segment"`
	Source       *string                `json:"source"`
	SourceConfig json.RawMessage        `json:"source_config"`
	Channel      *string                `json:"channel"`
	Countries    *[]string              `json:"countries"`
	DailyCap     *int                   `json:"daily_cap"`
	MinScore     *int                   `json:"min_score"`
	Status       *string                `json:"status"`
	Steps        *[]campaignStepJSON    `json:"steps"`
	Variants     *[]campaignVariantJSON `json:"variants"`
	Trust        *string                `json:"trust"`
}

type campaignDetailJSON struct {
	ID           int64                    `json:"id"`
	Name         string                   `json:"name"`
	Segment      string                   `json:"segment"`
	Source       string                   `json:"source"`
	SourceConfig json.RawMessage          `json:"source_config,omitempty"`
	Channel      string                   `json:"channel"`
	Countries    []campaignCountryJSON    `json:"countries"`
	DailyCap     int                      `json:"daily_cap"`
	MinScore     int                      `json:"min_score"`
	Status       string                   `json:"status"`
	Steps        []campaignStepJSON       `json:"steps"`
	Variants     []campaignVariantJSON    `json:"variants"`
	Trust        campaignTrustJSON        `json:"trust"`
	Counts       campaignDetailCountsJSON `json:"counts"`
	Warnings     []string                 `json:"warnings"`
}

type campaignCountryJSON struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	EmailMode string `json:"email_mode"`
}

type campaignTrustJSON struct {
	Level            string `json:"level"`
	Streak           int    `json:"streak"`
	StreakLeft       int    `json:"streak_left"`
	SentAlone        int    `json:"sent_alone"`
	WaitedForYou     int    `json:"waited_for_you"`
	SpotChecks       int    `json:"spot_checks"`
	FirstSpotCheckID int64  `json:"first_spot_check_id,omitempty"`
	Since            string `json:"since,omitempty"`
}

type campaignDetailCountsJSON struct {
	Enrolled  int `json:"enrolled"`
	Contacted int `json:"contacted"`
	Replied   int `json:"replied"`
	Waiting   int `json:"waiting"`
}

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

func campaignRate(r results.Range) campaignRateJSON {
	return campaignRateJSON{Count: r.Count, Of: r.Of, Low: r.Low, High: r.High, Words: r.Words()}
}

func (s *server) getCampaigns(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	days := campaignWindowDays(r)
	var from time.Time
	if days > 0 {
		from = svc.Clock.Now().AddDate(0, 0, -days)
	}
	res := svc.Results
	if res == nil {
		res = results.New(svc.DB, svc.Settings, svc.Clock)
	}
	arms, err := res.Campaigns(r.Context(), from, time.Time{})
	if err != nil {
		internalError(w, r, err)
		return
	}
	campaigns, err := svc.Campaigns.List(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	byID := make(map[int64]campaign.Campaign, len(campaigns))
	for _, c := range campaigns {
		byID[c.ID] = c
	}
	rows := make([]campaignListRowJSON, 0, len(arms))
	var totals campaignDetailCountsJSON
	var totalCost int64
	for _, arm := range arms {
		c := byID[arm.CampaignID]
		waiting := arm.Contacted - arm.Counted
		if waiting < 0 {
			waiting = 0
		}
		row := campaignListRowJSON{
			ID: arm.CampaignID, Name: arm.Name, Segment: c.Segment, Source: c.Source,
			Channel: c.Channel, Status: c.Status, Countries: c.Countries,
			Enrolled: arm.Enrolled, Contacted: arm.Contacted, Waiting: waiting, Counted: arm.Counted,
			Replies: campaignRate(arm.ReplyRate()), Positive: campaignRate(arm.PositiveRate()),
			Stops: campaignRate(arm.StopRate()), CostMicros: arm.CostMicros,
		}
		if c.Name != "" {
			row.Name = c.Name
		}
		if arm.Positive > 0 {
			cost := (arm.CostMicros + int64(arm.Positive)/2) / int64(arm.Positive)
			row.CostPerPositive = &cost
		}
		rows = append(rows, row)
		totals.Enrolled += arm.Enrolled
		totals.Contacted += arm.Contacted
		totals.Replied += arm.Positive
		totals.Waiting += waiting
		totalCost += arm.CostMicros
	}
	writeJSON(w, http.StatusOK, struct {
		Days         int                    `json:"days"`
		Campaigns    []campaignListRowJSON  `json:"campaigns"`
		Totals       campaignListTotalsJSON `json:"totals"`
		SettleDays   int                    `json:"settle_days"`
		ShowRateFrom int                    `json:"show_rate_from"`
	}{
		Days: days, Campaigns: rows,
		Totals: campaignListTotalsJSON{
			Enrolled: totals.Enrolled, Contacted: totals.Contacted, Counted: totalsContactedCount(arms),
			Positive: totals.Replied, Waiting: totals.Waiting, CostMicros: totalCost,
		},
		SettleDays: results.SettleDays, ShowRateFrom: results.ShowRateFrom,
	})
}

type campaignListTotalsJSON struct {
	Enrolled   int   `json:"enrolled"`
	Contacted  int   `json:"contacted"`
	Counted    int   `json:"counted"`
	Positive   int   `json:"positive"`
	Waiting    int   `json:"waiting"`
	CostMicros int64 `json:"cost_micros"`
}

func totalsContactedCount(arms []results.Arm) int {
	n := 0
	for _, a := range arms {
		n += a.Counted
	}
	return n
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

func campaignDetailID(id int64) struct {
	ID int64 `json:"id"`
} {
	return struct {
		ID int64 `json:"id"`
	}{ID: id}
}

func campaignFromSave(body campaignSaveJSON, stored campaign.Campaign) (campaign.Campaign, []campaign.Step, []campaign.Variant, error) {
	c := stored
	if c.ID == 0 {
		c.Segment = "A"
		c.Source = "manual"
		c.Channel = "email"
		c.Status = "draft"
		c.DailyCap = 5
		c.MinScore = 50
	}
	if body.Name != nil {
		c.Name = *body.Name
	}
	if body.Segment != nil {
		c.Segment = *body.Segment
	}
	if body.Source != nil {
		c.Source = *body.Source
	}
	if body.SourceConfig != nil {
		c.SourceConfig = append(json.RawMessage(nil), body.SourceConfig...)
	}
	if body.Channel != nil {
		c.Channel = *body.Channel
	}
	if body.Countries != nil {
		c.Countries = append([]string(nil), (*body.Countries)...)
	}
	if body.DailyCap != nil {
		c.DailyCap = *body.DailyCap
	}
	if body.MinScore != nil {
		c.MinScore = *body.MinScore
	}
	if body.Status != nil {
		c.Status = *body.Status
	}
	var steps []campaign.Step
	if body.Steps != nil {
		for i, row := range *body.Steps {
			steps = append(steps, campaign.Step{StepNo: i + 1, OffsetDays: row.OffsetDays, Brief: row.Brief})
		}
	}
	var variants []campaign.Variant
	if body.Variants != nil {
		for _, row := range *body.Variants {
			variants = append(variants, campaign.Variant{ID: row.ID, Name: row.Name, Brief: row.Brief, Active: row.Active})
		}
	}
	return c, steps, variants, nil
}

func campaignSaveError(w http.ResponseWriter, r *http.Request, err error) {
	fields := map[string]string{}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
	case campaignError(err, "campaign name", "name"):
		fields["name"] = campaignInnermost(err)
	case campaignError(err, "segment", "segment"):
		fields["segment"] = campaignInnermost(err)
	case campaignError(err, "channel", "channel"), campaignError(err, "source", "source"):
		fields["channel"] = campaignInnermost(err)
	case campaignError(err, "daily cap", "daily_cap"):
		fields["daily_cap"] = campaignInnermost(err)
	case campaignError(err, "min score", "min_score"):
		fields["min_score"] = campaignInnermost(err)
	case campaignError(err, "step", "steps"):
		fields["steps"] = campaignInnermost(err)
	case campaignError(err, "variant", "variants"):
		fields["variants"] = campaignInnermost(err)
	default:
		internalError(w, r, err)
		return
	}
	if len(fields) > 0 {
		invalid(w, fields)
	}
}

func campaignError(err error, prefix, field string) bool {
	return len(field) > 0 && err != nil && strings.Contains(strings.ToLower(err.Error()), strings.ToLower(prefix))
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
	id, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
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
	detail, err := buildCampaignDetail(r.Context(), r, svc, c, steps, variants)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *server) patchCampaign(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		notFound(w, "no_such_campaign", "There is no campaign with this ID.")
		return
	}
	var body campaignSaveJSON
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if body.Trust != nil {
		if *body.Trust != "review_all" {
			invalid(w, map[string]string{"trust": "Trust can only be returned to review all."})
			return
		}
		if err := svc.Approvals.SetTrust(r.Context(), id, "review_all", "owner"); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				notFound(w, "no_such_campaign", "There is no campaign with this ID.")
				return
			}
			internalError(w, r, err)
			return
		}
		if body.Name == nil && body.Segment == nil && body.Source == nil && body.SourceConfig == nil &&
			body.Channel == nil && body.Countries == nil && body.DailyCap == nil && body.MinScore == nil &&
			body.Status == nil && body.Steps == nil && body.Variants == nil {
			s.getCampaign(w, r, nil, svc)
			return
		}
	}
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

func buildCampaignDetail(ctx context.Context, r *http.Request, svc app.Services, c campaign.Campaign, steps []campaign.Step, variants []campaign.Variant) (campaignDetailJSON, error) {
	out := campaignDetailJSON{
		ID: c.ID, Name: c.Name, Segment: c.Segment, Source: c.Source, SourceConfig: c.SourceConfig,
		Channel: c.Channel, DailyCap: c.DailyCap, MinScore: c.MinScore, Status: c.Status,
		Countries: []campaignCountryJSON{},
		Steps:     []campaignStepJSON{}, Variants: []campaignVariantJSON{},
	}
	for _, st := range steps {
		out.Steps = append(out.Steps, campaignStepJSON{StepNo: st.StepNo, OffsetDays: st.OffsetDays, Brief: st.Brief})
	}
	for _, v := range variants {
		count, err := campaignVariantCounts(ctx, svc, c.ID, v.ID)
		if err != nil {
			return campaignDetailJSON{}, err
		}
		out.Variants = append(out.Variants, campaignVariantJSON{ID: v.ID, Name: v.Name, Brief: v.Brief, Active: v.Active, Count: &count})
	}
	for _, code := range c.Countries {
		country, ok, err := svc.Settings.Country(ctx, code)
		if err != nil {
			return campaignDetailJSON{}, err
		}
		if ok {
			out.Countries = append(out.Countries, campaignCountryJSON{Code: country.Code, Name: country.Name, EmailMode: string(country.EmailMode)})
		}
	}
	level, streak, err := svc.Approvals.Trust(ctx, c.ID)
	if err != nil {
		return campaignDetailJSON{}, err
	}
	out.Trust = campaignTrustJSON{Level: level, Streak: streak, StreakLeft: 20 - streak}
	if streak > 20 {
		out.Trust.StreakLeft = 0
	}
	var since sql.NullInt64
	if err := svc.DB.QueryRowContext(ctx, `SELECT trust_since_at FROM campaigns WHERE id = ?`, c.ID).Scan(&since); err == nil && since.Valid {
		out.Trust.Since = store.FromMs(since.Int64).In(svc.Clock.Now().Location()).Format("Mon 2 Jan")
	}
	if level == "trusted" {
		if err := svc.DB.QueryRowContext(ctx, `SELECT count(*) FROM actions
			WHERE type = ? AND campaign_id = ? AND json_extract(detail_json, '$.cause') = 'trusted'
				AND id > (SELECT coalesce(max(id), 0) FROM actions WHERE type = ? AND campaign_id = ?)`,
			actionlog.ApprovalApproved, c.ID, actionlog.CampaignTrustChanged, c.ID).Scan(&out.Trust.SentAlone); err != nil {
			return campaignDetailJSON{}, err
		}
		if err := svc.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(min(i.id), 0) FROM approval_items i
			JOIN enrollments e ON e.id = i.enrollment_id
			WHERE e.campaign_id = ? AND i.kind = 'spot_check' AND i.status = 'pending'`,
			c.ID).Scan(&out.Trust.SpotChecks, &out.Trust.FirstSpotCheckID); err != nil {
			return campaignDetailJSON{}, err
		}
	}
	counts, err := svc.Campaigns.Counts(ctx, c.ID)
	if err != nil {
		return campaignDetailJSON{}, err
	}
	out.Counts.Enrolled = 0
	for _, n := range counts {
		out.Counts.Enrolled += n
	}
	if err := svc.DB.QueryRowContext(ctx, `SELECT
		(SELECT count(DISTINCT enrollment_id) FROM messages WHERE lead_id IN (SELECT lead_id FROM enrollments WHERE campaign_id = ?) AND direction = 'out' AND status = 'sent'),
		(SELECT count(DISTINCT lead_id) FROM messages WHERE lead_id IN (SELECT lead_id FROM enrollments WHERE campaign_id = ?) AND direction = 'in'),
		(SELECT count(*) FROM approval_items i JOIN enrollments e ON e.id = i.enrollment_id WHERE e.campaign_id = ? AND i.status = 'pending')`,
		c.ID, c.ID, c.ID).Scan(&out.Counts.Contacted, &out.Counts.Replied, &out.Counts.Waiting); err != nil {
		return campaignDetailJSON{}, err
	}
	return out, nil
}

func campaignVariantCounts(ctx context.Context, svc app.Services, campaignID, variantID int64) (campaignVariantCountJSON, error) {
	var out campaignVariantCountJSON
	err := svc.DB.QueryRowContext(ctx, `SELECT
		count(DISTINCT e.id),
		count(DISTINCT CASE WHEN EXISTS (
			SELECT 1 FROM messages m WHERE m.enrollment_id = e.id AND m.direction = 'out' AND m.status = 'sent'
		) THEN e.id END),
		count(DISTINCT CASE WHEN EXISTS (
			SELECT 1 FROM messages m WHERE m.lead_id = e.lead_id AND m.direction = 'in'
		) THEN e.id END),
		count(DISTINCT CASE WHEN l.stage IN ('positive','call_booked','won') THEN e.id END)
		FROM enrollments e JOIN leads l ON l.id = e.lead_id
		WHERE e.campaign_id = ? AND e.variant_id = ?`,
		campaignID, variantID).Scan(&out.Enrolled, &out.Sent, &out.Replied, &out.Positive)
	return out, err
}
