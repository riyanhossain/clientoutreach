package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// sendingSettings are the saved values the Sending form edits.
type sendingSettings struct {
	hours    settings.WorkingHours
	caps     []settings.Cap
	ramp     struct{ StartPerDay, EndPerDay, Days int }
	budget   int64
	followUp int
	models   map[string]string
}

// sendingView is the Sending form. Values are strings as the owner entered
// them, so a form with an error comes back exactly as it was sent.
type sendingView struct {
	Summary, RampNote            string
	Timezone                     string
	StartHours, EndHours         []hourOption
	Days                         []dayBox
	Caps, Models                 []formField
	RampStart, RampEnd, RampDays string
	Budget, FollowUpDays         string
	Approvals                    []approvalRow
	Errors                       map[string]string // by field name
}

type hourOption struct {
	Value    int
	Label    string
	Selected bool
}

type dayBox struct {
	Value int
	Label string
	On    bool
}

type formField struct{ Name, Label, Value string }

type approvalRow struct {
	Label string
	Auto  bool
}

// setting is one key the owner saves from a form.
type setting struct {
	key   string
	value any
}

// invalidSetting is a value the settings package refused. It is shown beside
// its field instead of failing the request. The settings package does not
// mark its validation errors apart from a failed write, so a write failure
// is shown there too, and logged.
type invalidSetting struct {
	field string
	err   error
}

func (e invalidSetting) Error() string { return e.err.Error() }
func (e invalidSetting) Unwrap() error { return e.err }

func (s *Server) sendingPage(w http.ResponseWriter, r *http.Request) {
	cur, err := s.loadSending(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderSending(w, r, cur, sendingValues(cur), nil)
}

func (s *Server) saveSending(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	cur, err := s.loadSending(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	next, errs := parseSending(r.PostForm, cur.caps)
	if len(errs) == 0 {
		errs, err = s.saveSettings(r.Context(), []setting{
			{"working_hours", next.hours}, {"caps", next.caps}, {"email_ramp", next.ramp},
			{"llm_daily_budget_micros", next.budget}, {"follow_up_not_now_days", next.followUp},
			{"llm_models", next.models},
		})
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if len(errs) > 0 {
		s.renderSending(w, r, cur, r.PostForm, errs)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (s *Server) loadSending(ctx context.Context) (sendingSettings, error) {
	var cur sendingSettings
	for _, t := range []struct {
		key  string
		dest any
	}{
		{"working_hours", &cur.hours}, {"caps", &cur.caps}, {"email_ramp", &cur.ramp},
		{"llm_daily_budget_micros", &cur.budget}, {"follow_up_not_now_days", &cur.followUp},
		{"llm_models", &cur.models},
	} {
		if err := s.d.Settings.Get(ctx, t.key, t.dest); err != nil {
			return sendingSettings{}, err
		}
	}
	return cur, nil
}

// renderSending draws the form from values, with the summary, the ramp and
// the approval switches taken from what is saved.
func (s *Server) renderSending(w http.ResponseWriter, r *http.Request, cur sendingSettings, values url.Values, errs map[string]string) {
	ctx := r.Context()
	v := sendingViewOf(values, cur.caps)
	v.Errors = errs
	first := 0
	for _, c := range cur.caps {
		if c.Channel == "email" && c.Action == "first_contact" {
			first = c.PerDay
		}
		auto, err := s.d.Settings.AutoMode(ctx, c.Channel, c.Action)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		v.Approvals = append(v.Approvals, approvalRow{Label: actionLabel(c.Action), Auto: auto})
	}
	v.Summary = fmt.Sprintf("Up to %d first contacts a day, between %s and %s,", first, hourLabel(cur.hours.StartHour), hourLabel(cur.hours.EndHour))
	var started time.Time
	if err := s.d.Settings.Get(ctx, "ramp_started_at", &started); err != nil {
		s.fail(w, r, err)
		return
	}
	v.RampNote = "The ramp starts with the first live send."
	if !started.IsZero() {
		now, err := s.now(ctx)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		v.RampNote = "The ramp started on " + started.In(now.Location()).Format("2 Jan 2006") + "."
	}
	s.render(w, r, "settings/sending", v)
}

// sendingValues is the form a browser would send for cur unchanged.
func sendingValues(cur sendingSettings) url.Values {
	f := url.Values{
		"timezone":       {cur.hours.Timezone},
		"start_hour":     {strconv.Itoa(cur.hours.StartHour)},
		"end_hour":       {strconv.Itoa(cur.hours.EndHour)},
		"ramp_start":     {strconv.Itoa(cur.ramp.StartPerDay)},
		"ramp_end":       {strconv.Itoa(cur.ramp.EndPerDay)},
		"ramp_days":      {strconv.Itoa(cur.ramp.Days)},
		"budget":         {dollars(cur.budget)},
		"follow_up_days": {strconv.Itoa(cur.followUp)},
	}
	for _, d := range cur.hours.Weekdays {
		f.Add("weekday", strconv.Itoa(int(d)))
	}
	for _, c := range cur.caps {
		f.Set(capField(c), strconv.Itoa(c.PerDay))
	}
	for _, t := range llmTasks() {
		f.Set("model."+t, cur.models[t])
	}
	return f
}

// parseSending reads the form into settings, with a message for each field
// that is not a number where one is needed. The settings package checks the
// rest when the values are saved.
func parseSending(f url.Values, caps []settings.Cap) (sendingSettings, map[string]string) {
	errs := map[string]string{}
	num := func(name string) int {
		n, err := strconv.Atoi(strings.TrimSpace(f.Get(name)))
		if err != nil || n < 0 {
			errs[name] = "Enter a whole number, 0 or more."
		}
		return n
	}
	var next sendingSettings
	next.hours = settings.WorkingHours{Timezone: strings.TrimSpace(f.Get("timezone")), StartHour: num("start_hour"), EndHour: num("end_hour")}
	for _, d := range f["weekday"] {
		n, err := strconv.Atoi(d)
		if err != nil || n < 0 || n > 6 {
			errs["weekday"] = "Choose days from the list."
			continue
		}
		next.hours.Weekdays = append(next.hours.Weekdays, time.Weekday(n))
	}
	for _, c := range caps {
		c.PerDay = num(capField(c))
		next.caps = append(next.caps, c)
	}
	next.ramp.StartPerDay, next.ramp.EndPerDay, next.ramp.Days = num("ramp_start"), num("ramp_end"), num("ramp_days")
	next.followUp = num("follow_up_days")
	budget, ok := parseDollars(f.Get("budget"))
	if !ok {
		errs["budget"] = "Enter an amount in dollars, such as 1.00."
	}
	next.budget = budget
	next.models = map[string]string{}
	for _, t := range llmTasks() {
		if m := strings.TrimSpace(f.Get("model." + t)); m != "" {
			next.models[t] = m
		}
	}
	return next, errs
}

func sendingViewOf(f url.Values, caps []settings.Cap) sendingView {
	v := sendingView{
		Timezone:   f.Get("timezone"),
		StartHours: hourOptions(f.Get("start_hour")),
		EndHours:   hourOptions(f.Get("end_hour")),
		RampStart:  f.Get("ramp_start"), RampEnd: f.Get("ramp_end"), RampDays: f.Get("ramp_days"),
		Budget: f.Get("budget"), FollowUpDays: f.Get("follow_up_days"),
	}
	on := map[string]bool{}
	for _, d := range f["weekday"] {
		on[d] = true
	}
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
		v.Days = append(v.Days, dayBox{Value: int(d), Label: d.String()[:3], On: on[strconv.Itoa(int(d))]})
	}
	for _, c := range caps {
		v.Caps = append(v.Caps, formField{Name: capField(c), Label: capLabel(c), Value: f.Get(capField(c))})
	}
	for _, t := range llmTasks() {
		v.Models = append(v.Models, formField{Name: "model." + t, Label: taskName(t), Value: f.Get("model." + t)})
	}
	return v
}

// saveSettings saves every changed key and records one settings.changed
// action per key, all in one transaction. The action names the key only:
// a value such as the owner profile is not for the log. A value the settings
// package refuses comes back as a message for its field, and nothing is saved.
func (s *Server) saveSettings(ctx context.Context, changes []setting) (map[string]string, error) {
	err := store.InTx(ctx, s.d.DB, func(tx *sql.Tx) error {
		st := s.d.Settings.WithTx(tx)
		for _, c := range changes {
			changed, err := settingChanged(ctx, st, c)
			if err != nil {
				return err
			}
			if !changed {
				continue
			}
			if err := st.Set(ctx, c.key, c.value); err != nil {
				return invalidSetting{field: c.key, err: err}
			}
			entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": c.key}}
			if _, err := s.d.Log.RecordTx(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
	var inv invalidSetting
	if errors.As(err, &inv) {
		slog.InfoContext(ctx, "setting refused", "key", inv.field, "err", inv.err)
		return map[string]string{inv.field: inv.err.Error()}, nil
	}
	return nil, err
}

// settingChanged compares the saved value of c's key with c's value as JSON,
// the form they are stored in.
func settingChanged(ctx context.Context, st *settings.Store, c setting) (bool, error) {
	var saved, next any
	if err := st.Get(ctx, c.key, &saved); err != nil {
		return false, err
	}
	raw, err := json.Marshal(c.value)
	if err != nil {
		return false, fmt.Errorf("encoding setting %q: %w", c.key, err)
	}
	if err := json.Unmarshal(raw, &next); err != nil {
		return false, fmt.Errorf("decoding setting %q: %w", c.key, err)
	}
	return !reflect.DeepEqual(saved, next), nil
}

// llmTasks are the tasks the owner picks a model for (llm.Task).
func llmTasks() []string { return []string{"score", "classify", "extract", "draft", "reply", "review"} }

func capField(c settings.Cap) string { return "cap." + c.Channel + "." + c.Action }

// capLabel is the owner's name for a cap.
func capLabel(c settings.Cap) string {
	switch c.Action {
	case "first_contact":
		return "First contacts a day"
	case "follow_up":
		return "Follow-ups a day"
	case "reply":
		return "Replies a day"
	}
	return c.Channel + " " + c.Action + " a day"
}

// actionLabel is the owner's name for what an action sends.
func actionLabel(action string) string {
	switch action {
	case "first_contact":
		return "First emails"
	case "follow_up":
		return "Follow-ups"
	case "reply":
		return "Replies"
	}
	return action
}

func hourOptions(selected string) []hourOption {
	var opts []hourOption
	for h := 0; h <= 24; h++ {
		opts = append(opts, hourOption{Value: h, Label: hourLabel(h), Selected: strconv.Itoa(h) == selected})
	}
	return opts
}

func hourLabel(h int) string { return fmt.Sprintf("%02d:00", h) }

// dollars shows micros as dollars with every non-zero digit, so saving the
// form unchanged never rounds the budget.
func dollars(micros int64) string {
	s := strings.TrimRight(fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000), "0")
	if i := strings.IndexByte(s, '.'); len(s)-i < 3 {
		s += strings.Repeat("0", 3-(len(s)-i))
	}
	return "$" + s
}

// parseDollars reads an amount such as "$1.50" or "2" as micros.
func parseDollars(s string) (int64, bool) {
	f, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(s), "$"), 64)
	if err != nil || !(f >= 0) || math.IsInf(f, 0) { // !(f >= 0) also refuses NaN
		return 0, false
	}
	return int64(math.Round(f * 1_000_000)), true
}
