package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// editStrategy saves the owner's sections as a new proposed version based on
// {sid}, or answers each problem under the editor field it belongs to.
func (s *server) editStrategy(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "sid")
	if !ok {
		return
	}
	var req struct{ Sections []strategy.Section }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	ctx := r.Context()
	base, err := svc.Strategy.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w, "no_such_version", "There is no such strategy version.")
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	countries, err := svc.Settings.Countries(ctx)
	if err != nil {
		internalError(w, r, err)
		return
	}
	fields := map[string]string{}
	for i := range req.Sections {
		strategyTidy(&req.Sections[i], base, countries, fields)
	}
	problems, err := svc.Strategy.Validate(ctx, req.Sections)
	if err != nil {
		internalError(w, r, err)
		return
	}
	webSearch, err := strategyWebSearch(ctx, svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	for _, p := range problems {
		if f := strategyField(p, webSearch); fields[f] == "" {
			fields[f] = p
		}
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	newID, err := svc.Strategy.Edit(ctx, id, req.Sections)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, strategyStarted{newID})
}

// strategyTidy makes sec an email section with numbered steps, and each place
// a country code. A place keeps the boundary found for it in base only when
// its name and country are unchanged, so the editor cannot send its own.
func strategyTidy(sec *strategy.Section, base strategy.Version, countries []settings.Country, fields map[string]string) {
	sec.Channel = "email"
	for i := range sec.Steps {
		sec.Steps[i].StepNo = i + 1
	}
	codes := map[string]string{}
	for _, c := range countries {
		codes[strings.ToLower(c.Code)] = c.Code
		codes[strings.ToLower(c.Name)] = c.Code
	}
	for i := range sec.Where.Places {
		p := &sec.Where.Places[i]
		p.Name, p.Country = strings.TrimSpace(p.Name), strings.TrimSpace(p.Country)
		if p.Country == "" {
			fields["places"] = "Write each place with its country, such as Austin, Texas, US."
		} else if code := codes[strings.ToLower(p.Country)]; code != "" {
			p.Country = code
		} else {
			p.Country = strings.ToUpper(p.Country)
		}
		p.OSMAreaID, p.BBox = 0, [4]float64{}
		for _, prev := range base.Sections {
			for _, was := range prev.Where.Places {
				if was.Name == p.Name && was.Country == p.Country {
					p.OSMAreaID, p.BBox = was.OSMAreaID, was.BBox
				}
			}
		}
	}
}

// strategyField is the editor field a problem from strategy.Validate belongs
// under, by its wording.
func strategyField(p string, webSearch bool) string {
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
