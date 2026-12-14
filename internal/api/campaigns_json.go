package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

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
type campaignVariantCountJSON struct {
	Enrolled int `json:"enrolled"`
	Sent     int `json:"sent"`
	Replied  int `json:"replied"`
	Positive int `json:"positive"`
}
type campaignVariantJSON struct {
	ID     int64                     `json:"id,omitempty"`
	Name   string                    `json:"name"`
	Brief  string                    `json:"brief"`
	Active bool                      `json:"active"`
	Count  *campaignVariantCountJSON `json:"counts,omitempty"`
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
	// SendWithoutReview is the agent's setting: without it, trust sends
	// nothing alone.
	SendWithoutReview bool `json:"send_without_review"`
}
type campaignDetailCountsJSON struct {
	Enrolled  int `json:"enrolled"`
	Contacted int `json:"contacted"`
	Replied   int `json:"replied"`
	Waiting   int `json:"waiting"`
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
	StepResults  []campaignStepResultJSON `json:"step_results"`
	Warnings     []string                 `json:"warnings"`
}
type campaignListTotalsJSON struct {
	Enrolled   int   `json:"enrolled"`
	Contacted  int   `json:"contacted"`
	Counted    int   `json:"counted"`
	Positive   int   `json:"positive"`
	Waiting    int   `json:"waiting"`
	CostMicros int64 `json:"cost_micros"`
}
type campaignListJSON struct {
	Days         int                    `json:"days"`
	Campaigns    []campaignListRowJSON  `json:"campaigns"`
	Totals       campaignListTotalsJSON `json:"totals"`
	SettleDays   int                    `json:"settle_days"`
	ShowRateFrom int                    `json:"show_rate_from"`
}

func campaignRate(r results.Range) campaignRateJSON {
	return campaignRateJSON{Count: r.Count, Of: r.Of, Low: r.Low, High: r.High, Words: r.Words()}
}

func campaignListRow(arm results.Arm, c campaign.Campaign) campaignListRowJSON {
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
	return row
}

func campaignDetailID(id int64) struct {
	ID int64 `json:"id"`
} {
	return struct {
		ID int64 `json:"id"`
	}{ID: id}
}

func campaignFromSave(body campaignSaveJSON, stored campaign.Campaign) (campaign.Campaign, []campaign.Step, []campaign.Variant, error) {
	c := campaignSaveDefaults(stored)
	applyCampaignSave(&c, body)
	steps := campaignSaveSteps(body)
	variants := campaignSaveVariants(body)
	return c, steps, variants, nil
}

func campaignSaveDefaults(c campaign.Campaign) campaign.Campaign {
	if c.ID != 0 {
		return c
	}
	c.Segment = "A"
	c.Source = "manual"
	c.Channel = "email"
	c.Status = "draft"
	c.DailyCap = 5
	c.MinScore = 50
	return c
}

func applyCampaignSave(c *campaign.Campaign, body campaignSaveJSON) {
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
}

func campaignSaveSteps(body campaignSaveJSON) []campaign.Step {
	if body.Steps == nil {
		return nil
	}
	out := make([]campaign.Step, 0, len(*body.Steps))
	for i, row := range *body.Steps {
		out = append(out, campaign.Step{StepNo: i + 1, OffsetDays: row.OffsetDays, Brief: row.Brief})
	}
	return out
}

func campaignSaveVariants(body campaignSaveJSON) []campaign.Variant {
	if body.Variants == nil {
		return nil
	}
	out := make([]campaign.Variant, 0, len(*body.Variants))
	for _, row := range *body.Variants {
		out = append(out, campaign.Variant{ID: row.ID, Name: row.Name, Brief: row.Brief, Active: row.Active})
	}
	return out
}

func buildCampaignDetail(r *http.Request, svc app.Services, c campaign.Campaign, steps []campaign.Step, variants []campaign.Variant) (campaignDetailJSON, error) {
	out := campaignDetailBase(c)
	if err := addCampaignDetailVariants(r.Context(), svc, c.ID, variants, &out); err != nil {
		return campaignDetailJSON{}, err
	}
	addCampaignDetailStepsOnly(steps, &out)
	if err := addCampaignDetailCountries(r.Context(), svc, c.Countries, &out); err != nil {
		return campaignDetailJSON{}, err
	}
	if err := addCampaignDetailTrust(r.Context(), svc, c.ID, &out); err != nil {
		return campaignDetailJSON{}, err
	}
	if err := addCampaignDetailCounts(r.Context(), svc, c.ID, &out); err != nil {
		return campaignDetailJSON{}, err
	}
	stepResults, err := campaignStepResults(r.Context(), svc, c.ID)
	if err != nil {
		return campaignDetailJSON{}, err
	}
	out.StepResults = stepResults
	warnings, err := campaignWarnings(r.Context(), svc, c)
	if err != nil {
		return campaignDetailJSON{}, err
	}
	out.Warnings = warnings
	return out, nil
}

func campaignDetailBase(c campaign.Campaign) campaignDetailJSON {
	return campaignDetailJSON{
		ID: c.ID, Name: c.Name, Segment: c.Segment, Source: c.Source, SourceConfig: c.SourceConfig,
		Channel: c.Channel, DailyCap: c.DailyCap, MinScore: c.MinScore, Status: c.Status,
		Countries: []campaignCountryJSON{}, Steps: []campaignStepJSON{}, Variants: []campaignVariantJSON{},
		Warnings: []string{},
	}
}

func addCampaignDetailStepsOnly(steps []campaign.Step, out *campaignDetailJSON) {
	for _, st := range steps {
		out.Steps = append(out.Steps, campaignStepJSON{StepNo: st.StepNo, OffsetDays: st.OffsetDays, Brief: st.Brief})
	}
}

func addCampaignDetailVariants(ctx context.Context, svc app.Services, campaignID int64, variants []campaign.Variant, out *campaignDetailJSON) error {
	for _, variant := range variants {
		count, err := campaignVariantCounts(ctx, svc, campaignID, variant.ID)
		if err != nil {
			return err
		}
		out.Variants = append(out.Variants, campaignVariantJSON{
			ID: variant.ID, Name: variant.Name, Brief: variant.Brief, Active: variant.Active, Count: &count,
		})
	}
	return nil
}

func addCampaignDetailCountries(ctx context.Context, svc app.Services, codes []string, out *campaignDetailJSON) error {
	for _, code := range codes {
		country, ok, err := svc.Settings.Country(ctx, code)
		if err != nil {
			return err
		}
		if ok {
			out.Countries = append(out.Countries, campaignCountryJSON{
				Code: country.Code, Name: country.Name, EmailMode: string(country.EmailMode),
			})
		}
	}
	return nil
}

func addCampaignDetailTrust(ctx context.Context, svc app.Services, campaignID int64, out *campaignDetailJSON) error {
	level, streak, err := svc.Approvals.Trust(ctx, campaignID)
	if err != nil {
		return err
	}
	on, err := svc.Settings.SendWithoutReview(ctx)
	if err != nil {
		return err
	}
	out.Trust = campaignTrustJSON{Level: level, Streak: streak, StreakLeft: 20 - streak, SendWithoutReview: on}
	if streak > 20 {
		out.Trust.StreakLeft = 0
	}
	if err := addCampaignTrustSince(ctx, svc, campaignID, &out.Trust); err != nil {
		return err
	}
	if level == "trusted" {
		return addTrustedCampaignNumbers(ctx, svc, campaignID, &out.Trust)
	}
	return nil
}

func addCampaignTrustSince(ctx context.Context, svc app.Services, campaignID int64, trust *campaignTrustJSON) error {
	var since sql.NullInt64
	err := svc.DB.QueryRowContext(ctx, `SELECT trust_since_at FROM campaigns WHERE id = ?`, campaignID).Scan(&since)
	if err != nil || !since.Valid {
		return nil
	}
	trust.Since = store.FromMs(since.Int64).In(svc.Clock.Now().Location()).Format("Mon 2 Jan")
	return nil
}

func addTrustedCampaignNumbers(ctx context.Context, svc app.Services, campaignID int64, trust *campaignTrustJSON) error {
	err := svc.DB.QueryRowContext(ctx, `SELECT count(*) FROM actions
		WHERE type = ? AND campaign_id = ? AND json_extract(detail_json, '$.cause') = 'trusted'
			AND id > (SELECT coalesce(max(id), 0) FROM actions WHERE type = ? AND campaign_id = ?)`,
		actionlog.ApprovalApproved, campaignID, actionlog.CampaignTrustChanged, campaignID).Scan(&trust.SentAlone)
	if err != nil {
		return err
	}
	return svc.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(min(i.id), 0) FROM approval_items i
		JOIN enrollments e ON e.id = i.enrollment_id
		WHERE e.campaign_id = ? AND i.kind = 'spot_check' AND i.status = 'pending'`,
		campaignID).Scan(&trust.SpotChecks, &trust.FirstSpotCheckID)
}

func addCampaignDetailCounts(ctx context.Context, svc app.Services, campaignID int64, out *campaignDetailJSON) error {
	counts, err := svc.Campaigns.Counts(ctx, campaignID)
	if err != nil {
		return err
	}
	for _, count := range counts {
		out.Counts.Enrolled += count
	}
	return svc.DB.QueryRowContext(ctx, `SELECT
		(SELECT count(DISTINCT enrollment_id) FROM messages WHERE lead_id IN (SELECT lead_id FROM enrollments WHERE campaign_id = ?) AND direction = 'out' AND status = 'sent'),
		(SELECT count(DISTINCT lead_id) FROM messages WHERE lead_id IN (SELECT lead_id FROM enrollments WHERE campaign_id = ?) AND direction = 'in'),
		(SELECT count(*) FROM approval_items i JOIN enrollments e ON e.id = i.enrollment_id WHERE e.campaign_id = ? AND i.status = 'pending')`,
		campaignID, campaignID, campaignID).Scan(&out.Counts.Contacted, &out.Counts.Replied, &out.Counts.Waiting)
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
