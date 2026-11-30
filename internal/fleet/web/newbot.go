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
	"github.com/riyanhossain/clientoutreach/internal/fleet/start"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// newBotView is the New bot form, on its own screen or as the first run's
// second step, or why there is none.
type newBotView struct {
	Full      bool
	Place     int
	Form      newBotForm
	Starts    []startOption
	Questions []question
	Goals     []goalOption
	Countries []countryOption
	Errors    map[string]string
}

// newBotForm is the form as the owner entered it, kept for showing again.
type newBotForm struct {
	Start, Name, Goal                           string
	Answers                                     []string // in the order of the starting point's questions
	IdentityName, BusinessName, BusinessAddress string
	BookingURL, Budget                          string
	Countries                                   []string
}

// startOption is one starting point's card; choosing it reloads the form.
type startOption struct {
	Title, Description, Href string
	Chosen                   bool
}

// question is one of the brief's questions with the owner's answer.
type question struct {
	Label, Answer string
	First         bool
}

type goalOption struct {
	Value, Label, Note string
	Checked            bool
}

type countryOption struct {
	Code, Name string
	Selected   bool
}

// pointOf is the starting point called id; any other id starts from nothing.
func pointOf(id string) start.Point {
	p, err := start.Get(id)
	if err != nil {
		p, _ = start.Get("nothing")
	}
	return p
}

// formFor is the form as a starting point pre-fills it.
func formFor(id string) newBotForm {
	p := pointOf(id)
	goal := string(p.Goal)
	if goal == "" {
		goal = "book_calls"
	}
	return newBotForm{Start: p.ID, Goal: goal, Budget: money(p.BudgetMicros), Countries: []string{"US"}}
}

func (s *server) newBotPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderNewBot(w, r, p, formFor(r.URL.Query().Get("start")), nil)
}

func (s *server) createBot(w http.ResponseWriter, r *http.Request) {
	s.create(w, r, s.renderNewBot, func(slot int) string { return fmt.Sprintf("/bots/%d?done=create&slot=%d", slot, slot) })
}

// create makes a bot from the posted form and sends the browser to next once
// it is configured. A refused form is shown again through again.
func (s *server) create(w http.ResponseWriter, r *http.Request,
	again func(http.ResponseWriter, *http.Request, page, newBotForm, map[string]string), next func(slot int) string) {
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
		again(w, r, p, f, errs)
		return
	}
	identity := settings.OwnerProfile{Name: f.IdentityName, BusinessName: f.BusinessName,
		BusinessAddress: f.BusinessAddress, BookingURL: f.BookingURL}
	b, err := s.app.CreateBot(r.Context(), f.Name, fleetclient.Goal(f.Goal), briefOf(f), pointOf(f.Start).Hint,
		identity, budget, f.Countries)
	switch {
	case err == nil:
		http.Redirect(w, r, next(b.Slot), http.StatusSeeOther)
	case b.Slot > 0:
		// Saved, but not running and configured: its page says so and can start it.
		slog.ErrorContext(r.Context(), "creating a bot", "slot", b.Slot, "err", err)
		http.Redirect(w, r, fmt.Sprintf("/bots/%d?failed=create&slot=%d", b.Slot, b.Slot), http.StatusSeeOther)
	case errors.Is(err, fleet.ErrNoFreeSlot):
		again(w, r, p, f, nil)
	default:
		slog.ErrorContext(r.Context(), "creating a bot", "err", err)
		again(w, r, p, f, map[string]string{"create": "The bot could not be created. The details are in the log."})
	}
}

func (s *server) renderNewBot(w http.ResponseWriter, r *http.Request, p page, f newBotForm, errs map[string]string) {
	s.render(w, r, p, "new", "newbot/*", newBotViewOf(p, f, errs, "/bots/new?"))
}

// newBotViewOf builds the form's view. startBase is the address a starting
// point's card adds its id to.
func newBotViewOf(p page, f newBotForm, errs map[string]string, startBase string) newBotView {
	v := newBotView{Full: len(p.rows) >= maxBots, Form: f, Errors: errs}
	taken := map[int]bool{}
	for _, row := range p.rows {
		taken[row.Slot] = true
	}
	for v.Place = 1; taken[v.Place]; v.Place++ {
	}
	chosen := pointOf(f.Start)
	for _, sp := range start.All() {
		v.Starts = append(v.Starts, startOption{Title: sp.Title, Description: sp.Description,
			Href: startBase + "start=" + url.QueryEscape(sp.ID), Chosen: sp.ID == chosen.ID})
	}
	for i, label := range chosen.Questions {
		q := question{Label: label, First: i == 0}
		if i < len(f.Answers) {
			q.Answer = f.Answers[i]
		}
		v.Questions = append(v.Questions, q)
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
	return v
}

func formOf(v url.Values) newBotForm {
	get := func(k string) string { return strings.TrimSpace(v.Get(k)) }
	f := newBotForm{
		Start: get("start"), Name: get("name"), Goal: get("goal"),
		IdentityName: get("identity_name"), BusinessName: get("business_name"),
		BusinessAddress: get("business_address"), BookingURL: get("booking_url"),
		Budget: get("budget"), Countries: v["country"],
	}
	for _, a := range v["answer"] {
		f.Answers = append(f.Answers, strings.TrimSpace(a))
	}
	return f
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
	if len(f.Answers) == 0 || f.Answers[0] == "" {
		errs["answer"] = "Answer the first question. The bot builds its strategy from it."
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
// paragraph, each after its question.
func briefOf(f newBotForm) string {
	var parts []string
	for i, label := range pointOf(f.Start).Questions {
		if i < len(f.Answers) && f.Answers[i] != "" {
			parts = append(parts, label+": "+f.Answers[i])
		}
	}
	return strings.Join(parts, "\n\n")
}
