package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// profileView is the profile form. Each repeatable list ends with one blank
// row for adding an entry; blank rows are dropped on save.
type profileView struct {
	Name, BusinessName, BusinessAddress, BookingURL, Availability string
	Services, Technologies, ToneExamples                          []string
	Portfolio                                                     []settings.PortfolioItem
	Prices                                                        []priceRow
	Missing                                                       []string
	Errors                                                        map[string]string
}

// priceRow holds From and To as entered, so a typo comes back to be fixed.
type priceRow struct{ Service, From, To, Currency string }

func (s *Server) profilePage(w http.ResponseWriter, r *http.Request) {
	p, err := s.d.Settings.Profile(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	prices := make([]priceRow, 0, len(p.PriceRanges))
	for _, pr := range p.PriceRanges {
		prices = append(prices, priceRow{pr.Service, strconv.Itoa(pr.From), strconv.Itoa(pr.To), pr.Currency})
	}
	s.render(w, r, "settings/profile", profileViewOf(p, prices, nil))
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	p, prices, errs := parseProfile(r.PostForm)
	if len(errs) == 0 {
		var err error
		errs, err = s.saveSettings(r.Context(), []setting{{"owner_profile", p}})
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if len(errs) > 0 {
		s.render(w, r, "settings/profile", profileViewOf(p, prices, errs))
		return
	}
	http.Redirect(w, r, "/settings/profile", http.StatusSeeOther)
}

// parseProfile reads the form, dropping blank rows. Prices are also returned
// as entered, for showing the form again.
func parseProfile(f url.Values) (settings.OwnerProfile, []priceRow, map[string]string) {
	errs := map[string]string{}
	p := settings.OwnerProfile{
		Name:            strings.TrimSpace(f.Get("name")),
		BusinessName:    strings.TrimSpace(f.Get("business_name")),
		BusinessAddress: strings.TrimSpace(f.Get("business_address")),
		BookingURL:      strings.TrimSpace(f.Get("booking_url")),
		Availability:    strings.TrimSpace(f.Get("availability")),
		Services:        nonBlank(f["service"]),
		Technologies:    nonBlank(f["technology"]),
		ToneExamples:    nonBlank(f["tone"]),
	}
	for i := range f["portfolio_title"] {
		it := settings.PortfolioItem{Title: at(f, "portfolio_title", i), URL: at(f, "portfolio_url", i), Summary: at(f, "portfolio_summary", i)}
		if it != (settings.PortfolioItem{}) {
			p.Portfolio = append(p.Portfolio, it)
		}
	}
	var prices []priceRow
	for i := range f["price_service"] {
		row := priceRow{at(f, "price_service", i), at(f, "price_from", i), at(f, "price_to", i), at(f, "price_currency", i)}
		if row == (priceRow{}) {
			continue
		}
		prices = append(prices, row)
		from, errFrom := strconv.Atoi(row.From)
		to, errTo := strconv.Atoi(row.To)
		if errFrom != nil || errTo != nil {
			errs["prices"] = "Enter whole numbers for From and To."
			continue
		}
		p.PriceRanges = append(p.PriceRanges, settings.PriceRange{Service: row.Service, From: from, To: to, Currency: row.Currency})
	}
	return p, prices, errs
}

func profileViewOf(p settings.OwnerProfile, prices []priceRow, errs map[string]string) profileView {
	v := profileView{
		Name: p.Name, BusinessName: p.BusinessName, BusinessAddress: p.BusinessAddress,
		BookingURL: p.BookingURL, Availability: p.Availability,
		Services:     append(append([]string{}, p.Services...), ""),
		Technologies: append(append([]string{}, p.Technologies...), ""),
		ToneExamples: append(append([]string{}, p.ToneExamples...), ""),
		Portfolio:    append(append([]settings.PortfolioItem{}, p.Portfolio...), settings.PortfolioItem{}),
		Prices:       append(append([]priceRow{}, prices...), priceRow{}),
		Errors:       errs,
	}
	for _, field := range p.Missing() {
		v.Missing = append(v.Missing, profileFieldLabel(field))
	}
	return v
}

// profileFieldLabel is the form's label for an OwnerProfile field that
// Missing reports.
func profileFieldLabel(field string) string {
	switch field {
	case "Name":
		return "Your name"
	case "BusinessName":
		return "Business name"
	case "BusinessAddress":
		return "Business address"
	}
	return field
}

func nonBlank(values []string) []string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// at is the i-th value of a repeated field, or "" when the row lacks it.
func at(f url.Values, key string, i int) string {
	if i < len(f[key]) {
		return strings.TrimSpace(f[key][i])
	}
	return ""
}
