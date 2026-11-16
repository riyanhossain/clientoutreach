package web

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// newBotView is the New bot screen: the form, or why there is none.
type newBotView struct {
	Full      bool
	Place     int
	Form      newBotForm
	Goals     []goalOption
	Countries []countryOption
	Errors    map[string]string
}

// newBotForm is the form as the owner entered it, kept for showing again.
type newBotForm struct {
	Name, Goal, Offer, Audience, Proof, Never   string
	IdentityName, BusinessName, BusinessAddress string
	BookingURL, Budget                          string
	Countries                                   []string
}

type goalOption struct {
	Value, Label, Note string
	Checked            bool
}

type countryOption struct {
	Code, Name string
	Selected   bool
}

// briefParts are the questions the brief is written as, in order, with the
// form field each answer comes from.
func briefParts(f newBotForm) [][2]string {
	return [][2]string{
		{"What is being offered", f.Offer},
		{"Who it is for, and where", f.Audience},
		{"Proof you can point to", f.Proof},
		{"Never say", f.Never},
	}
}

func (s *server) newBotPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderNewBot(w, r, p, newBotForm{Goal: "book_calls", Budget: "$1.00", Countries: []string{"US"}}, nil)
}

func (s *server) createBot(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	f := formOf(r.PostForm)
	budget, errs := checkNewBot(f)
	if len(errs) > 0 || len(p.rows) >= maxBots {
		s.renderNewBot(w, r, p, f, errs)
		return
	}
	identity := settings.OwnerProfile{Name: f.IdentityName, BusinessName: f.BusinessName,
		BusinessAddress: f.BusinessAddress, BookingURL: f.BookingURL}
	b, err := s.app.CreateBot(r.Context(), f.Name, fleetclient.Goal(f.Goal), briefOf(f), identity, budget, f.Countries)
	result := func(r string) string { return fmt.Sprintf("/bots/%d?%s=create&slot=%d", b.Slot, r, b.Slot) }
	switch {
	case err == nil:
		http.Redirect(w, r, result("done"), http.StatusSeeOther)
	case b.Slot > 0:
		// Saved, but not running and configured: its page says so and can start it.
		slog.ErrorContext(r.Context(), "creating a bot", "slot", b.Slot, "err", err)
		http.Redirect(w, r, result("failed"), http.StatusSeeOther)
	case errors.Is(err, fleet.ErrNoFreeSlot):
		s.renderNewBot(w, r, p, f, nil)
	default:
		slog.ErrorContext(r.Context(), "creating a bot", "err", err)
		s.renderNewBot(w, r, p, f, map[string]string{"create": "The bot could not be created. The details are in the log."})
	}
}

func (s *server) renderNewBot(w http.ResponseWriter, r *http.Request, p page, f newBotForm, errs map[string]string) {
	v := newBotView{Full: len(p.rows) >= maxBots, Form: f, Errors: errs}
	taken := map[int]bool{}
	for _, row := range p.rows {
		taken[row.Slot] = true
	}
	for v.Place = 1; taken[v.Place]; v.Place++ {
	}
	for _, g := range [][3]string{
		{"book_calls", "Book calls", "A lead agrees to talk. For finding clients."},
		{"get_signups", "Get signups", "A lead tries or buys the product. You mark who did."},
		{"grow_audience", "Grow audience", "Posts and replies only. No cold email."},
	} {
		v.Goals = append(v.Goals, goalOption{Value: g[0], Label: g[1], Note: g[2], Checked: f.Goal == g[0]})
	}
	for _, c := range settings.TargetCountries() {
		v.Countries = append(v.Countries, countryOption{Code: c.Code, Name: c.Name, Selected: slices.Contains(f.Countries, c.Code)})
	}
	s.render(w, r, p, "new", "newbot/newbot", v)
}

func formOf(v url.Values) newBotForm {
	get := func(k string) string { return strings.TrimSpace(v.Get(k)) }
	return newBotForm{
		Name: get("name"), Goal: get("goal"),
		Offer: get("offer"), Audience: get("audience"), Proof: get("proof"), Never: get("never"),
		IdentityName: get("identity_name"), BusinessName: get("business_name"),
		BusinessAddress: get("business_address"), BookingURL: get("booking_url"),
		Budget: get("budget"), Countries: v["country"],
	}
}

// checkNewBot returns the daily budget in millionths of a dollar, and what
// is wrong with the form by field. Unknown countries are refused here,
// because CreateBot saves the bot before the instance can refuse them.
func checkNewBot(f newBotForm) (int64, map[string]string) {
	errs := map[string]string{}
	if f.Name == "" {
		errs["name"] = "Give the bot a name."
	}
	if !slices.Contains([]string{"book_calls", "get_signups", "grow_audience"}, f.Goal) {
		errs["goal"] = "Choose a goal."
	}
	if f.Offer == "" {
		errs["offer"] = "Say what is being offered."
	}
	if f.IdentityName == "" || f.BusinessName == "" {
		errs["identity"] = "Fill in the name and the business it speaks as."
	}
	dollars, err := strconv.ParseFloat(strings.TrimPrefix(f.Budget, "$"), 64)
	if err != nil || dollars < 0 || math.IsInf(dollars, 0) || math.IsNaN(dollars) {
		errs["budget"] = "Write the budget in dollars, such as $1.00."
	}
	known := settings.TargetCountries()
	switch {
	case len(f.Countries) == 0:
		errs["country"] = "Choose at least one country."
	case slices.ContainsFunc(f.Countries, func(code string) bool {
		return !slices.ContainsFunc(known, func(c settings.Country) bool { return c.Code == code })
	}):
		errs["country"] = "Choose countries from the list."
	}
	return int64(math.Round(dollars * 1e6)), errs
}

// briefOf writes the answered questions as the bot's brief, one per
// paragraph, each under its question.
func briefOf(f newBotForm) string {
	var parts []string
	for _, p := range briefParts(f) {
		if p[1] != "" {
			parts = append(parts, p[0]+": "+p[1])
		}
	}
	return strings.Join(parts, "\n\n")
}
