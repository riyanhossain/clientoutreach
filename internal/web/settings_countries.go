package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

type countriesView struct {
	On, Off, Total int
	Tiers          []countryTier
}

type countryTier struct {
	Label     string
	Countries []countryRow
}

type countryRow struct {
	Code, Name, Note, Checked, Error string
	Modes                            []modeOption
}

type modeOption struct {
	Value, Label string
	Selected     bool
}

func (s *Server) countriesPage(w http.ResponseWriter, r *http.Request) {
	s.renderCountries(w, r, countryRow{})
}

// saveCountry sets one country's email mode. A mode the settings package
// refuses, such as one without a note, shows the page again with the entered
// values and the message on that country's row.
func (s *Server) saveCountry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	code := r.PathValue("code")
	if _, ok, err := s.d.Settings.Country(ctx, code); err != nil || !ok {
		if err != nil {
			s.fail(w, r, err)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	mode := settings.EmailMode(r.PostFormValue("mode"))
	note := strings.TrimSpace(r.PostFormValue("note"))
	err := store.InTx(ctx, s.d.DB, func(tx *sql.Tx) error {
		if err := s.d.Settings.WithTx(tx).SetCountryEmailMode(ctx, code, mode, note); err != nil {
			return invalidSetting{field: code, err: err}
		}
		entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": "countries", "code": code, "email_mode": string(mode)}}
		_, err := s.d.Log.RecordTx(ctx, tx, entry)
		return err
	})
	var inv invalidSetting
	if errors.As(err, &inv) {
		s.renderCountries(w, r, countryRow{Code: code, Note: note, Error: inv.err.Error(), Modes: modeOptions(mode)})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/countries", http.StatusSeeOther)
}

// renderCountries draws every country by tier. A non-empty entered row
// replaces the saved values of the country with its code.
func (s *Server) renderCountries(w http.ResponseWriter, r *http.Request, entered countryRow) {
	v, err := s.countriesView(r.Context(), entered)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "settings/countries", v)
}

func (s *Server) countriesView(ctx context.Context, entered countryRow) (countriesView, error) {
	countries, err := s.d.Settings.Countries(ctx)
	if err != nil {
		return countriesView{}, err
	}
	now, err := s.now(ctx)
	if err != nil {
		return countriesView{}, err
	}
	var v countriesView
	for _, c := range countries {
		v.Total++
		if c.EmailMode != "off" {
			v.On++
		}
		row := countryRow{Code: c.Code, Name: c.Name, Note: c.Note, Checked: "–", Modes: modeOptions(c.EmailMode)}
		if !c.VerifiedAt.IsZero() {
			row.Checked = c.VerifiedAt.In(now.Location()).Format("2 Jan")
		}
		if c.Code == entered.Code {
			row.Note, row.Error, row.Modes = entered.Note, entered.Error, entered.Modes
		}
		if len(v.Tiers) == 0 || v.Tiers[len(v.Tiers)-1].Label != tierLabel(c.Tier) {
			v.Tiers = append(v.Tiers, countryTier{Label: tierLabel(c.Tier)})
		}
		last := &v.Tiers[len(v.Tiers)-1]
		last.Countries = append(last.Countries, row)
	}
	v.Off = v.Total - v.On
	return v, nil
}

// tierLabel names a tier as PRD §5.1 groups them.
func tierLabel(tier int) string {
	switch tier {
	case 1:
		return "Tier 1, start here"
	case 2:
		return "Tier 2, large and non-English"
	case 3:
		return "Tier 3, smaller markets"
	}
	return "Other countries"
}

func modeOptions(selected settings.EmailMode) []modeOption {
	opts := []modeOption{
		{Value: "on", Label: "On"},
		{Value: "published_only", Label: "Published addresses only"},
		{Value: "companies_only", Label: "Companies only"},
		{Value: "off", Label: "Off"},
	}
	for i := range opts {
		opts[i].Selected = settings.EmailMode(opts[i].Value) == selected
	}
	return opts
}
