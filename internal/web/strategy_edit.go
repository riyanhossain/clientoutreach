package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

type strategyEditView struct {
	ID              int64
	BasedOnVersion  int
	BasedOnSummary  string
	NextVersion     int
	ApprovedVersion int
	WebSearch       bool

	Who, Places, Categories, Phrases, Pages string
	OvertureCategories                      string
	PhraseCount                             int
	Evidence, Fit                           string
	Angle1, Angle2                          string
	Steps                                   [3]stepRow
	Strip                                   template.HTML
	DailyVolume, StopWhen, Success          string

	Errors     map[string]string
	ErrorCount int
}

func (s *Server) strategyEditPage(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	base, err := s.d.Strategy.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.initEditView(ctx, base)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(base.Sections) > 0 {
		fillEditView(&v, base.Sections[0])
	}
	s.render(w, r, "strategy/edit", v)
}

func (s *Server) editStrategy(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || s.d.Strategy == nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	base, err := s.d.Strategy.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.initEditView(ctx, base)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	countries, err := s.d.Settings.Countries(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sec := parseEditForm(r.PostForm, base, countries, &v)
	problems, err := s.d.Strategy.Validate(ctx, []strategy.Section{sec})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range problems {
		field := editProblemField(p, v.WebSearch)
		if v.Errors[field] == "" {
			v.Errors[field] = p
		}
	}
	if len(v.Errors) > 0 {
		v.ErrorCount = len(v.Errors)
		s.render(w, r, "strategy/edit", v)
		return
	}
	if _, err := s.d.Strategy.Edit(ctx, id, []strategy.Section{sec}); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/strategy", http.StatusSeeOther)
}

func (s *Server) initEditView(ctx context.Context, base strategy.Version) (strategyEditView, error) {
	webSearch, err := s.strategyHasWebSearch(ctx)
	if err != nil {
		return strategyEditView{}, err
	}
	now, err := s.now(ctx)
	if err != nil {
		return strategyEditView{}, err
	}
	latest, hasLatest, err := s.d.Strategy.Latest(ctx)
	if err != nil {
		return strategyEditView{}, err
	}
	approved, hasApproved, err := s.d.Strategy.Approved(ctx)
	if err != nil {
		return strategyEditView{}, err
	}
	next := 1
	if hasLatest {
		next = latest.Version + 1
	}
	approvedVer := 0
	if hasApproved {
		approvedVer = approved.Version
	}
	label, _ := strategyStatusLabel(base.Status)
	return strategyEditView{
		ID:              base.ID,
		BasedOnVersion:  base.Version,
		BasedOnSummary:  fmt.Sprintf("Version %d (%s %s)", base.Version, strings.ToLower(label), when(base.CreatedAt, now)),
		NextVersion:     next,
		ApprovedVersion: approvedVer,
		WebSearch:       webSearch,
		Evidence:        campaign.EvidenceQuotes,
		Errors:          map[string]string{},
	}, nil
}

func fillEditView(v *strategyEditView, sec strategy.Section) {
	v.Who = sec.Who
	var places []string
	for _, p := range sec.Where.Places {
		places = append(places, p.Name+", "+p.Country)
	}
	v.Places = strings.Join(places, "\n")
	v.Categories = strings.Join(sec.Where.Categories, "\n")
	v.OvertureCategories = strings.Join(sec.Where.OvertureCategories, "\n")
	v.Phrases = strings.Join(sec.Where.Phrases, "\n")
	v.PhraseCount = len(sec.Where.Phrases)
	v.Pages = strings.Join(sec.Where.Pages, "\n")
	if sec.Evidence != "" {
		v.Evidence = sec.Evidence
	}
	v.Fit = sec.Fit
	if len(sec.Angles) > 0 {
		v.Angle1 = sec.Angles[0]
	}
	if len(sec.Angles) > 1 {
		v.Angle2 = sec.Angles[1]
	}
	for i := 0; i < len(sec.Steps) && i < 3; i++ {
		v.Steps[i] = stepRow{Offset: strconv.Itoa(sec.Steps[i].OffsetDays), Brief: sec.Steps[i].Brief}
	}
	v.Strip = editStrip(v.Steps)
	v.DailyVolume = strconv.Itoa(sec.DailyVolume)
	v.StopWhen = sec.StopWhen
	v.Success = sec.Success
}

func parseEditForm(f url.Values, base strategy.Version, countries []settings.Country, v *strategyEditView) strategy.Section {
	v.Who = strings.TrimSpace(f.Get("who"))
	v.Places = strings.TrimSpace(f.Get("places"))
	v.Categories = strings.TrimSpace(f.Get("categories"))
	v.OvertureCategories = strings.TrimSpace(f.Get("overture_categories"))
	v.Phrases = strings.TrimSpace(f.Get("phrases"))
	v.Pages = strings.TrimSpace(f.Get("pages"))
	v.Evidence = strings.TrimSpace(f.Get("evidence"))
	v.Fit = strings.TrimSpace(f.Get("fit"))
	v.Angle1 = strings.TrimSpace(f.Get("angle_1"))
	v.Angle2 = strings.TrimSpace(f.Get("angle_2"))
	v.DailyVolume = strings.TrimSpace(f.Get("daily_volume"))
	v.StopWhen = strings.TrimSpace(f.Get("stop_when"))
	v.Success = strings.TrimSpace(f.Get("success"))

	phrases := splitLines(v.Phrases)
	v.PhraseCount = len(phrases)
	places, placeErr := parsePlaces(splitLines(v.Places), base, countries)
	if placeErr != "" {
		v.Errors["places"] = placeErr
	}
	var angles []string
	if v.Angle1 != "" {
		angles = append(angles, v.Angle1)
	}
	if v.Angle2 != "" {
		angles = append(angles, v.Angle2)
	}
	var steps []campaign.Step
	for i := range 3 {
		dayKey := fmt.Sprintf("step_%d_day", i+1)
		briefKey := fmt.Sprintf("step_%d_brief", i+1)
		v.Steps[i] = stepRow{Offset: strings.TrimSpace(f.Get(dayKey)), Brief: strings.TrimSpace(f.Get(briefKey))}
		if v.Steps[i] == (stepRow{}) {
			continue
		}
		day, err := strconv.Atoi(v.Steps[i].Offset)
		if err != nil || day < 0 {
			v.Errors[dayKey] = "Enter a whole number of days, 0 or more."
		}
		steps = append(steps, campaign.Step{StepNo: len(steps) + 1, OffsetDays: day, Brief: v.Steps[i].Brief})
	}
	v.Strip = editStrip(v.Steps)
	vol, err := strconv.Atoi(v.DailyVolume)
	if err != nil {
		v.Errors["daily_volume"] = "Enter a daily volume from 1 to 50."
	}
	return strategy.Section{
		Channel: "email",
		Who:     v.Who,
		Where: strategy.Where{Places: places, Categories: splitLines(v.Categories),
			OvertureCategories: splitLines(v.OvertureCategories), Phrases: phrases, Pages: splitLines(v.Pages)},
		Evidence:    v.Evidence,
		Fit:         v.Fit,
		Angles:      angles,
		Steps:       steps,
		DailyVolume: vol,
		StopWhen:    v.StopWhen,
		Success:     v.Success,
	}
}

func parsePlaces(lines []string, base strategy.Version, countries []settings.Country) ([]osm.Area, string) {
	byKey := map[string]string{}
	for _, c := range countries {
		byKey[strings.ToLower(c.Code)] = c.Code
		byKey[strings.ToLower(c.Name)] = c.Code
	}
	var areas []osm.Area
	var bad string
	for _, line := range lines {
		at := strings.LastIndexByte(line, ',')
		if at < 0 {
			bad = "Write each place with its country, such as Austin, Texas, US."
			continue
		}
		name := strings.TrimSpace(line[:at])
		rawCountry := strings.TrimSpace(line[at+1:])
		code := byKey[strings.ToLower(rawCountry)]
		if code == "" {
			code = strings.ToUpper(rawCountry)
		}
		area := osm.Area{Name: name, Country: code}
		if len(base.Sections) > 0 {
			for _, prev := range base.Sections[0].Where.Places {
				if prev.Name == area.Name && prev.Country == area.Country {
					area.OSMAreaID, area.BBox = prev.OSMAreaID, prev.BBox
				}
			}
		}
		areas = append(areas, area)
	}
	return areas, bad
}

func editProblemField(p string, webSearch bool) string {
	switch {
	case strings.Contains(p, "search phrase"), strings.Contains(p, "search the web"):
		if !webSearch {
			return "where"
		}
		return "phrases"
	case strings.Contains(p, "pages to read"), strings.HasPrefix(p, "The page "):
		return "pages"
	case strings.Contains(p, "map category"):
		return "categories"
	case strings.Contains(p, "Overture categor"):
		return "overture_categories"
	case strings.Contains(p, "somewhere to find leads"):
		return "where"
	case strings.Contains(p, "Checking sites needs places"), strings.HasPrefix(p, "The evidence "):
		return "evidence"
	case strings.Contains(p, "can't be used:"), strings.Contains(p, "place has no name"):
		return "places"
	case strings.Contains(p, "two angles are the same"):
		return "angle_2"
	case strings.Contains(p, "angle"):
		return "angle_1"
	case strings.HasPrefix(p, "Step 1 is sent"):
		return "step_1_day"
	case strings.HasPrefix(p, "Step 2 must be sent"):
		return "step_2_day"
	case strings.HasPrefix(p, "Step 3 must be sent"):
		return "step_3_day"
	case strings.HasPrefix(p, "Step 1 says"):
		return "step_1_brief"
	case strings.HasPrefix(p, "Step 2 says"):
		return "step_2_brief"
	case strings.HasPrefix(p, "Step 3 says"), strings.Contains(p, "one to three steps"):
		return "step_3_brief"
	case strings.Contains(p, "daily volume"):
		return "daily_volume"
	default:
		return "where"
	}
}

func editStrip(rows [3]stepRow) template.HTML {
	var planned []message.Message
	for i, row := range rows {
		if day, err := strconv.Atoi(row.Offset); err == nil && day >= 0 && (row.Offset != "" || row.Brief != "") {
			planned = append(planned, message.Message{
				Direction:   "out",
				StepNo:      i + 1,
				ScheduledAt: time.Unix(0, 0).AddDate(0, 0, day),
			})
		}
	}
	svg, _, _ := sequenceStrip(planned, 220)
	return svg
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
