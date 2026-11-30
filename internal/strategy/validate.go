package strategy

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
)

// Limits on a section (architecture-fleet §14.6).
const (
	maxPhrases = 10
	maxPages   = 20
)

// Validate returns every problem with sections in plain words for the owner;
// none means they can be approved. The error is about reading the countries.
func (s *Service) Validate(ctx context.Context, sections []Section) ([]string, error) {
	if len(sections) != 1 {
		return []string{fmt.Sprintf("A strategy has one section, for email, not %d.", len(sections))}, nil
	}
	sec := sections[0]
	var problems []string
	if sec.Channel != "email" {
		problems = append(problems, fmt.Sprintf("The section is for %q, and only email is supported.", sec.Channel))
	}
	where, err := s.whereProblems(ctx, sec)
	if err != nil {
		return nil, err
	}
	problems = append(problems, where...)
	problems = append(problems, messageProblems(sec)...)
	if sec.DailyVolume < 1 || sec.DailyVolume > 50 {
		problems = append(problems, fmt.Sprintf("The daily volume %d is not from 1 to 50.", sec.DailyVolume))
	}
	return problems, nil
}

// whereProblems checks where a section's leads come from and what is
// gathered about them.
func (s *Service) whereProblems(ctx context.Context, sec Section) ([]string, error) {
	w := sec.Where
	var problems []string
	if len(w.Phrases) > 0 && !s.webSearch {
		problems = append(problems, "This bot cannot search the web, so it cannot use search phrases.")
	}
	if len(w.Phrases) > maxPhrases {
		problems = append(problems, fmt.Sprintf("Use at most %d search phrases, not %d.", maxPhrases, len(w.Phrases)))
	}
	if len(w.Pages) > maxPages {
		problems = append(problems, fmt.Sprintf("Use at most %d pages to read, not %d.", maxPages, len(w.Pages)))
	}
	for _, page := range w.Pages {
		u, err := url.Parse(page)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			problems = append(problems, fmt.Sprintf("The page %q is not a web address starting with http:// or https://.", page))
		}
	}
	for _, c := range w.Categories {
		key, value, ok := strings.Cut(c, "=")
		if !ok || strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			problems = append(problems, fmt.Sprintf("The map category %q is not written as key=value, "+
				"for example amenity=dentist.", c))
		}
	}
	for _, c := range w.OvertureCategories {
		if !overture.IsCategory(c) {
			problems = append(problems, fmt.Sprintf("The Overture category %q is not one of Overture's categories, "+
				"such as dental_clinic.", c))
		}
	}
	if len(w.OvertureCategories) > 0 && len(w.Places) == 0 {
		problems = append(problems, "Overture categories need places to look in.")
	}
	hasCategories := len(w.Categories) > 0 || len(w.OvertureCategories) > 0
	if (len(w.Places) == 0 || !hasCategories) && len(w.Phrases) == 0 && len(w.Pages) == 0 {
		problems = append(problems, "The section needs somewhere to find leads: places with map or Overture "+
			"categories, search phrases, or pages to read.")
	}
	switch sec.Evidence {
	case campaign.EvidenceQuotes:
	case campaign.EvidenceSiteCheck:
		if len(w.Places) == 0 {
			problems = append(problems, "Checking sites needs places from the map; use quotes for leads from "+
				"search phrases or pages.")
		}
	default:
		problems = append(problems, fmt.Sprintf("The evidence %q is not site_check or quotes.", sec.Evidence))
	}
	places, err := s.placeProblems(ctx, w)
	return append(problems, places...), err
}

// placeProblems refuses places in countries where cold email is off: a
// strategy cannot turn a country on.
func (s *Service) placeProblems(ctx context.Context, w Where) ([]string, error) {
	var problems []string
	for _, p := range w.Places {
		if strings.TrimSpace(p.Name) == "" {
			problems = append(problems, "A place has no name.")
			continue
		}
		country, ok, err := s.settings.Country(ctx, p.Country)
		switch {
		case err != nil:
			return nil, err
		case !ok:
			problems = append(problems, fmt.Sprintf("%s can't be used: %q is not one of the countries.", p.Name, p.Country))
		case country.EmailMode == "off":
			problems = append(problems, fmt.Sprintf("%s can't be used: cold email is off in %s.", p.Name, country.Name))
		}
	}
	return problems, nil
}

// messageProblems checks the angles and steps, which become a campaign's
// variants and sequence.
func messageProblems(sec Section) []string {
	var problems []string
	switch {
	case len(sec.Angles) < 1 || len(sec.Angles) > 2:
		problems = append(problems, fmt.Sprintf("Give one or two angles, not %d.", len(sec.Angles)))
	case strings.TrimSpace(sec.Angles[0]) == "" || strings.TrimSpace(sec.Angles[len(sec.Angles)-1]) == "":
		problems = append(problems, "An angle is empty.")
	case len(sec.Angles) == 2 && sec.Angles[0] == sec.Angles[1]:
		problems = append(problems, "The two angles are the same.")
	}
	if len(sec.Steps) < 1 || len(sec.Steps) > 3 {
		return append(problems, fmt.Sprintf("A sequence has one to three steps, not %d.", len(sec.Steps)))
	}
	if d := sec.Steps[0].OffsetDays; d != 0 {
		problems = append(problems, fmt.Sprintf("Step 1 is sent on day 0, not day %d.", d))
	}
	for i, st := range sec.Steps {
		if i > 0 && st.OffsetDays <= sec.Steps[i-1].OffsetDays {
			problems = append(problems, fmt.Sprintf("Step %d must be sent after step %d.", i+1, i))
		}
		if strings.TrimSpace(st.Brief) == "" {
			problems = append(problems, fmt.Sprintf("Step %d says nothing to write.", i+1))
		}
	}
	return problems
}
