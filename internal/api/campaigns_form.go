package api

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// campaignCategory is the rule sources/osm applies to a category before it
// queries, checked on save so a mistyped one is refused on the screen.
var campaignCategory = regexp.MustCompile(`^[a-z0-9_:]+=[a-z0-9_:]+$`)

// campaignEntryErrors are the old form's own checks, which campaign.Save
// does not make: each category is key=value and each angle has a name.
func campaignEntryErrors(c campaign.Campaign, variants []campaign.Variant) map[string]string {
	fields := map[string]string{}
	if c.Source == "osm" || c.Source == "web" {
		var cfg campaign.SourceConfig
		// A config that does not decode is campaign.Save's to refuse.
		if json.Unmarshal(c.SourceConfig, &cfg) == nil {
			for _, category := range cfg.Categories {
				if !campaignCategory.MatchString(category) {
					fields["categories"] = "Write each category as key=value, such as amenity=dentist."
				}
			}
		}
	}
	for _, v := range variants {
		if strings.TrimSpace(v.Name) == "" {
			fields["variants"] = "Give each angle a name."
		}
	}
	return fields
}

// campaignErrorFields maps the start of each campaign.Save refusal to the
// field it is about, as the old form did.
var campaignErrorFields = []struct{ prefix, field string }{
	{"campaign name", "name"},
	{"segment", "segment"},
	{"channel", "channel"},
	{"source config", "source_config"},
	{"source", "channel"},
	{"posts source config", "phrases"},
	{"status", "status"},
	{"daily cap", "daily_cap"},
	{"min score", "min_score"},
	{"unknown country", "countries"},
	{"variant", "variants"},
	{"a campaign needs at least one active variant", "variants"},
	{"step", "steps"},
	{"a campaign has one to three steps", "steps"},
}

// campaignSaveFields names the field a campaign.Save refusal is about, or
// nil for an error that is not the owner's to fix, such as a database error.
func campaignSaveFields(err error) map[string]string {
	msg := campaignInnermost(err)
	for _, e := range campaignErrorFields {
		if strings.HasPrefix(msg, e.prefix) {
			return map[string]string{e.field: msg}
		}
	}
	return nil
}

// campaignWarnings lists what will keep an active campaign from sending.
// They are advice: the campaign is saved either way.
func campaignWarnings(ctx context.Context, svc app.Services, c campaign.Campaign) ([]string, error) {
	warnings := []string{}
	if c.Status != "active" {
		return warnings, nil
	}
	profile, err := svc.Settings.Profile(ctx)
	if err != nil {
		return nil, err
	}
	if len(profile.Missing()) > 0 {
		warnings = append(warnings, "Your profile is missing details drafting needs.")
	}
	if c.Channel == "linkedin" {
		return linkedinCampaignWarnings(ctx, svc, warnings)
	}
	for _, task := range []string{"score", "draft"} {
		_, err := svc.Settings.ModelFor(ctx, task)
		if errors.Is(err, settings.ErrNoModel) {
			warnings = append(warnings, "No model is set for scoring or drafting.")
			break
		}
		if err != nil {
			return nil, err
		}
	}
	state, err := svc.Guard.ChannelState(ctx, "email")
	if err != nil {
		return nil, err
	}
	if state.Status != "ok" {
		warnings = append(warnings, "The email channel is not working.")
	}
	sendable := false
	for _, code := range c.Countries {
		country, ok, err := svc.Settings.Country(ctx, code)
		if err != nil {
			return nil, err
		}
		sendable = sendable || (ok && country.EmailMode != "off")
	}
	if !sendable {
		warnings = append(warnings, "None of this campaign's countries allows email.")
	}
	return warnings, nil
}

func linkedinCampaignWarnings(ctx context.Context, svc app.Services, warnings []string) ([]string, error) {
	if _, err := svc.Settings.ModelFor(ctx, "draft"); errors.Is(err, settings.ErrNoModel) {
		warnings = append(warnings, "No model is set for drafting.")
	} else if err != nil {
		return nil, err
	}
	state, err := svc.Guard.ChannelState(ctx, "linkedin")
	if err != nil {
		return nil, err
	}
	if state.Status != "ok" {
		warnings = append(warnings, "The LinkedIn channel is not turned on.")
	}
	return warnings, nil
}
