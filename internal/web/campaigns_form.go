package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// campaignForm is the campaign form as entered, so a refused save comes
// back with every value kept, plus what the page shows around it.
type campaignForm struct {
	ID                             int64
	Name, Segment, Channel, Status string
	DailyCap, MinScore             string
	Areas                          []osm.Area
	FindPlace, FindCountry         string
	Categories                     []string
	Phrases                        []string
	Steps                          []stepRow
	Variants                       []variantRow
	Countries                      []countryChoice
	chosen                         []string // country codes

	Errors     map[string]string
	Warnings   []string
	Enrolled   int
	Enrolments []string
	Trust      *trustView // nil for a campaign not saved yet
}

type stepRow struct{ Offset, Brief string }

type variantRow struct {
	Name, Brief string
	Active      bool
	Counts      variantCounts
}

// variantCounts are leads, not messages: a lead enrolled with the variant,
// sent at least one email, replied, or replied with interest.
type variantCounts struct{ Enrolled, Sent, Replied, Positive int }

type countryChoice struct {
	Code, Name, Mode string
	On, Off, Chosen  bool
}

// maxSteps is campaign.Save's limit; the form always offers this many rows.
const (
	maxSteps        = 3
	maxPhraseInputs = 10
)

// osmCategory is the rule sources/osm applies to a category before it
// queries, checked here so a mistyped one is caught on the form.
var osmCategory = regexp.MustCompile(`^[a-z0-9_:]+=[a-z0-9_:]+$`)

type segmentOption struct{ Value, Label string }

// segments are PRD §5.1's, as the select shows them.
var segments = []segmentOption{
	{"A", "A. Weak website"},
	{"B", "B. Asking for a developer"},
	{"C", "C. Agency needing capacity"},
}

// categoryExamples are common OpenStreetMap tags for Segment A businesses,
// offered as suggestions in the category rows.
var categoryExamples = []string{
	"amenity=dentist", "amenity=veterinary", "amenity=restaurant", "amenity=cafe", "shop=optician",
	"shop=hairdresser", "office=lawyer", "office=accountant", "craft=plumber", "craft=electrician",
	"leisure=fitness_centre", "tourism=hotel",
}

func newCampaignForm(channel string) campaignForm {
	if channel == "linkedin" {
		return campaignForm{
			Segment: "B", Channel: "linkedin", Status: "draft",
			DailyCap: "10", MinScore: "0", FindCountry: "US",
			Errors: map[string]string{},
		}
	}
	return campaignForm{Segment: "A", Channel: "email", Status: "draft", DailyCap: "5", MinScore: "50", FindCountry: "US",
		Errors: map[string]string{}}
}

func campaignFormOf(c campaign.Campaign, steps []campaign.Step, variants []campaign.Variant) (campaignForm, error) {
	form := campaignForm{ID: c.ID, Name: c.Name, Segment: c.Segment, Channel: cmp.Or(c.Channel, "email"), Status: c.Status,
		DailyCap: strconv.Itoa(c.DailyCap), MinScore: strconv.Itoa(c.MinScore), FindCountry: "US",
		chosen: c.Countries, Errors: map[string]string{}}
	if len(c.Countries) > 0 {
		form.FindCountry = c.Countries[0]
	}
	switch c.Source {
	case "osm":
		var cfg campaign.SourceConfig
		if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
			return campaignForm{}, fmt.Errorf("decoding source config of campaign %d: %w", c.ID, err)
		}
		form.Areas, form.Categories = cfg.Areas, cfg.Categories
	case "posts":
		var cfg struct {
			Phrases []string `json:"phrases"`
		}
		if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
			return campaignForm{}, fmt.Errorf("decoding source config of campaign %d: %w", c.ID, err)
		}
		form.Phrases = cfg.Phrases
	}
	for _, st := range steps {
		form.Steps = append(form.Steps, stepRow{Offset: strconv.Itoa(st.OffsetDays), Brief: st.Brief})
	}
	for _, v := range variants {
		form.Variants = append(form.Variants, variantRow{Name: v.Name, Brief: v.Brief, Active: v.Active})
	}
	return form, nil
}

// parseCampaignForm reads the posted form, dropping blank rows and the area
// whose Remove button was pressed. What cannot be read is in Errors.
func parseCampaignForm(f url.Values) campaignForm {
	form := campaignForm{
		Name: strings.TrimSpace(f.Get("name")), Segment: f.Get("segment"),
		Channel: cmp.Or(strings.TrimSpace(f.Get("channel")), "email"), Status: f.Get("status"),
		DailyCap: strings.TrimSpace(f.Get("daily_cap")), MinScore: strings.TrimSpace(f.Get("min_score")),
		FindPlace: strings.TrimSpace(f.Get("find_place")), FindCountry: f.Get("find_country"),
		Phrases: nonBlank(f["phrase"]), chosen: f["country"], Errors: map[string]string{},
	}
	for field, value := range map[string]string{"daily_cap": form.DailyCap, "min_score": form.MinScore} {
		if _, err := strconv.Atoi(value); err != nil {
			form.Errors[field] = "Enter a whole number."
		}
	}
	for i := range f["area_name"] {
		if f.Get("remove_area") == strconv.Itoa(i) {
			continue
		}
		id, err := strconv.ParseInt(at(f, "area_id", i), 10, 64)
		if err != nil {
			form.Errors["areas"] = "A place could not be read. Remove it and find it again."
		}
		form.Areas = append(form.Areas, osm.Area{Country: at(f, "area_country", i), Name: at(f, "area_name", i), OSMAreaID: id})
	}
	for _, c := range nonBlank(f["category"]) {
		if !osmCategory.MatchString(c) {
			form.Errors["categories"] = "Write each category as key=value, such as amenity=dentist."
		}
		form.Categories = append(form.Categories, c)
	}
	for i := range f["step_brief"] {
		row := stepRow{Offset: at(f, "step_offset", i), Brief: at(f, "step_brief", i)}
		if row == (stepRow{}) {
			continue
		}
		if _, err := strconv.Atoi(row.Offset); err != nil {
			form.Errors["steps"] = "Enter the day of each email as a whole number."
		}
		form.Steps = append(form.Steps, row)
	}
	for i := range f["variant_name"] {
		row := variantRow{Name: at(f, "variant_name", i), Brief: at(f, "variant_brief", i),
			Active: slices.Contains(f["variant_active"], strconv.Itoa(i))}
		if row.Name == "" && row.Brief == "" {
			continue
		}
		if row.Name == "" {
			form.Errors["variants"] = "Give each angle a name."
		}
		form.Variants = append(form.Variants, row)
	}
	return form
}

// campaign is the form as campaign.Save takes it. Call it only when the form
// has no Errors. On edit, stored's StrategyID, any Source the form doesn't
// offer with its SourceConfig, and an osm campaign's Evidence, Fit, Overture
// categories and area boxes are kept.
func (f campaignForm) campaign(stored campaign.Campaign) (campaign.Campaign, []campaign.Step, []campaign.Variant, error) {
	dailyCap, _ := strconv.Atoi(f.DailyCap)
	minScore, _ := strconv.Atoi(f.MinScore)
	c := campaign.Campaign{
		ID: f.ID, Name: f.Name, Segment: f.Segment, Source: "manual", Channel: cmp.Or(f.Channel, "email"),
		Countries: f.chosen, DailyCap: dailyCap, MinScore: minScore, Status: f.Status,
		StrategyID: stored.StrategyID,
	}
	switch {
	case c.Channel == "linkedin":
		raw, err := json.Marshal(struct {
			Phrases []string `json:"phrases"`
		}{Phrases: append([]string{}, f.Phrases...)})
		if err != nil {
			return campaign.Campaign{}, nil, nil, fmt.Errorf("encoding posts source config: %w", err)
		}
		c.Source, c.SourceConfig = "posts", raw
	case stored.ID != 0 && stored.Source != "osm" && stored.Source != "manual" && stored.Source != "posts":
		c.Source, c.SourceConfig = stored.Source, stored.SourceConfig
	case len(f.Areas) > 0 || len(f.Categories) > 0:
		var cfg campaign.SourceConfig
		if stored.Source == "osm" && len(stored.SourceConfig) > 0 {
			if err := json.Unmarshal(stored.SourceConfig, &cfg); err != nil {
				return campaign.Campaign{}, nil, nil, fmt.Errorf("decoding stored source config: %w", err)
			}
		} else {
			cfg.Evidence = campaign.EvidenceSiteCheck
		}
		cfg.Areas = keepBoxes(f.Areas, cfg.Areas)
		cfg.Categories = append([]string{}, f.Categories...)
		raw, err := json.Marshal(cfg)
		if err != nil {
			return campaign.Campaign{}, nil, nil, fmt.Errorf("encoding source config: %w", err)
		}
		c.Source, c.SourceConfig = "osm", raw
	}
	var steps []campaign.Step
	for i, row := range f.Steps {
		offset, _ := strconv.Atoi(row.Offset)
		steps = append(steps, campaign.Step{StepNo: i + 1, OffsetDays: offset, Brief: row.Brief})
	}
	var variants []campaign.Variant
	for _, row := range f.Variants {
		variants = append(variants, campaign.Variant{Name: row.Name, Brief: row.Brief, Active: row.Active})
	}
	return c, steps, variants, nil
}

// keepBoxes returns areas, each with the box of the stored area of the same
// id, since the form carries no boxes and Overture reads only areas with one.
func keepBoxes(areas, stored []osm.Area) []osm.Area {
	out := append([]osm.Area{}, areas...)
	for i := range out {
		for _, s := range stored {
			if s.OSMAreaID == out[i].OSMAreaID {
				out[i].BBox = s.BBox
			}
		}
	}
	return out
}

// campaignErrorFields maps the start of each campaign.Save validation
// message to the form field it is about.
var campaignErrorFields = []struct{ prefix, field string }{
	{"campaign name", "name"},
	{"segment", "segment"},
	{"channel", "channel"},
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

// campaignErrorField reports which field a campaign.Save error is about, or
// false for an error that is not about the form, such as a database error.
func campaignErrorField(err error) (string, bool) {
	msg := innermost(err).Error()
	for _, e := range campaignErrorFields {
		if strings.HasPrefix(msg, e.prefix) {
			return e.field, true
		}
	}
	return "", false
}

// innermost is the error at the end of err's wrap chain: Save's own message
// without the "saving campaign" context.
func innermost(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}

func (f *campaignForm) setCountries(countries []settings.Country) {
	f.Countries = nil
	for _, c := range countries {
		f.Countries = append(f.Countries, countryChoice{Code: c.Code, Name: c.Name, Mode: emailModeLabel(c.EmailMode),
			On: c.EmailMode == "on", Off: c.EmailMode == "off", Chosen: slices.Contains(f.chosen, c.Code)})
	}
}

func (f campaignForm) chosenCountries(countries []settings.Country) []settings.Country {
	var out []settings.Country
	for _, c := range countries {
		if slices.Contains(f.chosen, c.Code) {
			out = append(out, c)
		}
	}
	return out
}

func emailModeLabel(m settings.EmailMode) string {
	switch m {
	case "on":
		return "Email on"
	case "published_only":
		return "Published addresses only"
	case "companies_only":
		return "Companies only"
	}
	return "No email will be sent here"
}

// StepRows are the saved or entered steps followed by blank rows up to
// maxSteps.
func (f campaignForm) StepRows() []stepRow {
	rows := append([]stepRow{}, f.Steps...)
	for len(rows) < maxSteps {
		rows = append(rows, stepRow{})
	}
	return rows
}

// VariantRows are the variants followed by one blank, active row for adding.
func (f campaignForm) VariantRows() []variantRow {
	return append(append([]variantRow{}, f.Variants...), variantRow{Active: true})
}

// CategoryRows are the categories followed by one blank row for adding.
func (f campaignForm) CategoryRows() []string {
	return append(append([]string{}, f.Categories...), "")
}

// PhraseRows are the entered search phrases followed by blank rows (up to 10)
// so the owner can add several phrases in one save.
func (f campaignForm) PhraseRows() []string {
	rows := append([]string{}, f.Phrases...)
	if len(rows) < maxPhraseInputs {
		rows = append(rows, "")
	}
	for len(rows) < 3 {
		rows = append(rows, "")
	}
	return rows
}

func (f campaignForm) ShowEmailSections() bool   { return f.Channel != "linkedin" }
func (f campaignForm) ShowLinkedInPhrases() bool { return f.ID == 0 || f.Channel == "linkedin" }

// Segments are the choices of the segment select.
func (f campaignForm) Segments() []segmentOption { return segments }

// CategoryExamples are the suggestions offered in the category rows.
func (f campaignForm) CategoryExamples() []string { return categoryExamples }

// Strip draws the steps as planned marks on the design's sequence strip.
func (f campaignForm) Strip() template.HTML {
	var planned []message.Message
	for i, row := range f.Steps {
		if day, err := strconv.Atoi(row.Offset); err == nil && day >= 0 {
			planned = append(planned, message.Message{Direction: "out", StepNo: i + 1,
				ScheduledAt: time.Unix(0, 0).AddDate(0, 0, day)})
		}
	}
	svg, _, _ := sequenceStrip(planned, 220)
	return svg
}
