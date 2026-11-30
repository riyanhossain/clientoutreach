package strategy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/scoring"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// campaignName names the campaign a strategy creates; the owner may rename
// it, and later versions keep the name.
const campaignName = "Email from the strategy"

// HandleApply is the strategy.apply job handler. For the approved version
// only, it looks up the email section's places, then creates or updates the
// strategy's campaign and queues campaign.source. It is the only code that
// turns a strategy into a campaign, and it never changes a country's email
// rule, a cap or the do-not-contact list.
func (s *Service) HandleApply(ctx context.Context, payload json.RawMessage) error {
	var p jobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding strategy.apply payload: %w", err))
	}
	v, ok, err := s.Approved(ctx)
	if err != nil || !ok || v.ID != p.StrategyID {
		return err // nothing runs from a version that isn't the approved one
	}
	if len(v.Sections) != 1 {
		return jobs.Permanent(fmt.Errorf("approved strategy %d has %d sections, want 1", v.ID, len(v.Sections)))
	}
	done, err := s.resolvePlaces(ctx, &v, p.NextPlace)
	if err != nil || !done {
		return err
	}
	c, notFound, err := s.saveCampaign(ctx, v)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := s.jobs.EnqueueTx(ctx, tx, "campaign.source", struct{}{}); err != nil {
			return err
		}
		_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.StrategyApplied, Result: actionlog.ResultSuccess,
			CampaignID: c.ID, Detail: map[string]any{"strategy_id": v.ID, "version": v.Version,
				"places": len(v.Sections[0].Where.Places), "not_found": notFound}})
		return err
	})
}

// resolvePlaces looks up v's places from next on that lack an area id or a
// box, one at a time, and writes each area found back into v and its row. It
// returns false when the place search refused for its pace, having queued
// strategy.apply to go on from that place a second later. A place not found
// keeps what it had.
func (s *Service) resolvePlaces(ctx context.Context, v *Version, next int) (bool, error) {
	places := v.Sections[0].Where.Places
	for i := next; i < len(places); i++ {
		if places[i].OSMAreaID != 0 && places[i].BBox != ([4]float64{}) {
			continue
		}
		area, err := s.areas.ResolveArea(ctx, places[i].Name, places[i].Country)
		switch {
		case errors.Is(err, osm.ErrAreaNotFound):
			continue
		case errors.Is(err, osm.ErrRateLimited):
			_, err := s.jobs.Enqueue(ctx, "strategy.apply", jobPayload{StrategyID: v.ID, NextPlace: i},
				jobs.RunAt(s.clock.Now().Add(time.Second)))
			return false, err
		case err != nil:
			return false, fmt.Errorf("looking up a place of strategy %d: %w", v.ID, err)
		}
		places[i].OSMAreaID, places[i].BBox = area.OSMAreaID, area.BBox
		// The area id and box are the only change ever made to an approved version.
		sections, err := json.Marshal(v.Sections)
		if err != nil {
			return false, fmt.Errorf("encoding sections: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE strategies SET sections_json = ? WHERE id = ? AND status = 'approved'`,
			string(sections), v.ID); err != nil {
			return false, fmt.Errorf("storing the area of a place of strategy %d: %w", v.ID, err)
		}
	}
	return true, nil
}

// saveCampaign saves v's email section as the strategy's campaign: the one
// an earlier version made, which keeps its name and status, or a new active
// one. It also returns how many places were not found and left out.
func (s *Service) saveCampaign(ctx context.Context, v Version) (campaign.Campaign, int, error) {
	sec := v.Sections[0]
	cfg := campaign.SourceConfig{Categories: sec.Where.Categories, OvertureCategories: sec.Where.OvertureCategories,
		Phrases: sec.Where.Phrases, Pages: sec.Where.Pages, Evidence: sec.Evidence, Fit: sec.Fit}
	var countries []string
	notFound := 0
	for _, p := range sec.Where.Places {
		if !slices.Contains(countries, p.Country) {
			countries = append(countries, p.Country)
		}
		if p.OSMAreaID == 0 {
			notFound++
			continue
		}
		cfg.Areas = append(cfg.Areas, p)
	}
	var err error
	if len(sec.Where.Places) == 0 {
		if countries, err = s.emailCountries(ctx); err != nil {
			return campaign.Campaign{}, 0, err
		}
	}
	config, err := json.Marshal(cfg)
	if err != nil {
		return campaign.Campaign{}, 0, fmt.Errorf("encoding source config: %w", err)
	}
	c := campaign.Campaign{Name: campaignName, Segment: "A", Source: "osm", Channel: "email", SourceConfig: config,
		Countries: countries, DailyCap: sec.DailyVolume, MinScore: scoring.QualifiedThreshold, Status: "active",
		StrategyID: v.ID}
	if len(sec.Where.Phrases) > 0 || len(sec.Where.Pages) > 0 {
		c.Source = "web"
	}
	if err := s.keepEarlierCampaign(ctx, &c); err != nil {
		return campaign.Campaign{}, 0, err
	}
	steps, variants := sequenceOf(sec)
	c, err = s.campaigns.Save(ctx, c, steps, variants)
	return c, notFound, err
}

// keepEarlierCampaign makes c the update of the campaign an earlier version
// made, if there is one, keeping the owner's name and status for it.
func (s *Service) keepEarlierCampaign(ctx context.Context, c *campaign.Campaign) error {
	all, err := s.campaigns.List(ctx)
	if err != nil {
		return err
	}
	for _, earlier := range all {
		if earlier.StrategyID != 0 {
			c.ID, c.Name, c.Status = earlier.ID, earlier.Name, earlier.Status
			return nil
		}
	}
	return nil
}

// sequenceOf returns sec's steps, numbered in order, and one active variant
// per angle. A variant is named by its angle, so a changed angle is a new
// variant and the old one stops being used.
func sequenceOf(sec Section) ([]campaign.Step, []campaign.Variant) {
	steps := make([]campaign.Step, len(sec.Steps))
	for i, st := range sec.Steps {
		steps[i] = campaign.Step{StepNo: i + 1, OffsetDays: st.OffsetDays, Brief: st.Brief}
	}
	variants := make([]campaign.Variant, len(sec.Angles))
	for i, angle := range sec.Angles {
		variants[i] = campaign.Variant{Name: angle, Brief: angle, Active: true}
	}
	return steps, variants
}
