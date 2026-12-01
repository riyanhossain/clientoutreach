package improve

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/scoring"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// sectionMakes reports whether campaign c, with its steps and variants, is
// exactly what approved version v's section makes, in every field
// strategy.apply writes. Only then does approving that section with one
// change alter nothing else (R7-2); a campaign the owner edited by hand
// changes through campaign.Save instead, which keeps the hand edits.
func (s *Service) sectionMakes(ctx context.Context, v strategy.Version, c campaign.Campaign, steps []campaign.Step,
	variants []campaign.Variant) (bool, error) {
	if len(v.Sections) != 1 {
		return false, nil
	}
	sec := v.Sections[0]
	cfg := campaign.SourceConfig{Categories: sec.Where.Categories, OvertureCategories: sec.Where.OvertureCategories,
		Phrases: sec.Where.Phrases, Pages: sec.Where.Pages, Evidence: sec.Evidence, Fit: sec.Fit}
	var countries []string
	for _, p := range sec.Where.Places {
		// strategy.apply looks such a place up again, and finding it now would change the campaign's areas.
		if p.OSMAreaID == 0 || p.BBox == ([4]float64{}) {
			return false, nil
		}
		cfg.Areas = append(cfg.Areas, p)
		if !slices.Contains(countries, p.Country) {
			countries = append(countries, p.Country)
		}
	}
	if len(sec.Where.Places) == 0 {
		all, err := s.settings.Countries(ctx)
		if err != nil {
			return false, err
		}
		for _, country := range all {
			if country.EmailMode != "off" {
				countries = append(countries, country.Code)
			}
		}
	}
	config, err := json.Marshal(cfg)
	if err != nil {
		return false, fmt.Errorf("encoding source config: %w", err)
	}
	source := "osm"
	if len(sec.Where.Phrases) > 0 || len(sec.Where.Pages) > 0 {
		source = "web"
	}
	if c.Segment != "A" || c.Source != source || c.Channel != "email" || string(c.SourceConfig) != string(config) ||
		!slices.Equal(c.Countries, countries) || c.DailyCap != sec.DailyVolume || c.MinScore != scoring.QualifiedThreshold {
		return false, nil
	}
	if !slices.EqualFunc(steps, sec.Steps, func(a, b campaign.Step) bool {
		return a.OffsetDays == b.OffsetDays && a.Brief == b.Brief
	}) {
		return false, nil
	}
	active := 0
	for _, va := range variants {
		if va.Active {
			active++
			if va.Brief != va.Name || !slices.Contains(sec.Angles, va.Name) {
				return false, nil
			}
		}
	}
	return active == len(sec.Angles), nil
}

// changeSection saves approved version v with its section changed by sg as
// the owner's edit, and approves it as the owner's; strategy.apply then
// changes the campaign. variants are the campaign's, each named by its angle.
func (s *Service) changeSection(ctx context.Context, sg Suggestion, v strategy.Version, variants []campaign.Variant) error {
	sec := v.Sections[0]
	sec.Angles, sec.Steps = slices.Clone(sec.Angles), slices.Clone(sec.Steps)
	switch sg.Kind {
	case KindRetireVariant:
		for _, va := range variants {
			if va.ID == sg.VariantID {
				sec.Angles = slices.DeleteFunc(sec.Angles, func(a string) bool { return a == va.Name })
			}
		}
	case KindTryVariant:
		// A section's angle is both its variant's name and brief, so the
		// angle is the brief the drafts follow (architecture-fleet §17.6).
		sec.Angles = append(sec.Angles, sg.NewBrief)
	case KindRewriteStep:
		sec.Steps[sg.StepNo-1].Brief = sg.NewBrief
	}
	id, err := s.strategy.Edit(ctx, v.ID, []strategy.Section{sec})
	if err != nil {
		return err
	}
	return s.strategy.Approve(ctx, id)
}
