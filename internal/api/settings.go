package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func (s *server) getSettings(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var hours settings.WorkingHours
	var caps []settings.Cap
	var ramp storedRamp
	var budget int64
	var followUp int
	var models map[string]string
	for _, read := range []struct {
		key  string
		dest any
	}{
		{"working_hours", &hours}, {"caps", &caps}, {"email_ramp", &ramp},
		{"llm_daily_budget_micros", &budget}, {"follow_up_not_now_days", &followUp},
		{"llm_models", &models},
	} {
		if err := svc.Settings.Get(r.Context(), read.key, read.dest); err != nil {
			internalError(w, r, err)
			return
		}
	}
	response := settingsResponse{
		WorkingHours: workingHoursResponse{Timezone: hours.Timezone, StartHour: hours.StartHour,
			EndHour: hours.EndHour, Weekdays: append([]time.Weekday{}, hours.Weekdays...)},
		Caps:      make([]capResponse, 0, len(caps)),
		EmailRamp: emailRamp(ramp), DailyBudgetMicros: budget, FollowUpNotNowDays: followUp,
		Models: make(map[string]string, len(models)),
	}
	for task, model := range models {
		response.Models[task] = model
	}
	for _, cap := range caps {
		response.Caps = append(response.Caps, capResponse{Channel: cap.Channel, Action: cap.Action, PerDay: cap.PerDay})
	}
	if err := addSendWithoutReview(r.Context(), svc, &response); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *server) patchSettings(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var input settingsPatch
	if err := readJSON(r, &input); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	changes, fields, err := settingChanges(r.Context(), svc.Settings, input)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	if err := saveSendWithoutReview(r.Context(), svc, input.SendWithoutReview); err != nil {
		internalError(w, r, err)
		return
	}
	if err := saveSettingChanges(r.Context(), svc, changes); err != nil {
		var bad invalidSetting
		if errors.As(err, &bad) {
			invalid(w, map[string]string{bad.field: bad.err.Error()})
			return
		}
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Saved bool `json:"saved"`
	}{true})
}

func settingChanges(ctx context.Context, st *settings.Store, input settingsPatch) ([]settingChange, map[string]string, error) {
	general, fields, err := generalSettingChanges(ctx, st, input)
	if err != nil {
		return nil, nil, err
	}
	model, modelFields, err := modelSettingChanges(ctx, st, input)
	if err != nil {
		return nil, nil, err
	}
	for key, message := range modelFields {
		fields[key] = message
	}
	return append(general, model...), fields, nil
}

func generalSettingChanges(ctx context.Context, st *settings.Store, input settingsPatch) ([]settingChange, map[string]string, error) {
	var changes []settingChange
	fields := make(map[string]string)
	if input.WorkingHours != nil {
		changes = append(changes, settingChange{"working_hours", settings.WorkingHours{
			Timezone: input.WorkingHours.Timezone, StartHour: input.WorkingHours.StartHour,
			EndHour: input.WorkingHours.EndHour, Weekdays: input.WorkingHours.Weekdays,
		}})
	}
	if input.Caps != nil {
		caps, errFields, err := updateCaps(ctx, st, *input.Caps)
		if err != nil {
			return nil, nil, err
		}
		for key, message := range errFields {
			fields[key] = message
		}
		if len(errFields) == 0 {
			changes = append(changes, settingChange{"caps", caps})
		}
	}
	if input.EmailRamp != nil {
		if input.EmailRamp.StartPerDay < 0 || input.EmailRamp.EndPerDay < 0 || input.EmailRamp.Days < 0 {
			fields["email_ramp"] = "Enter whole numbers, 0 or more."
		} else {
			changes = append(changes, settingChange{"email_ramp", storedRamp(*input.EmailRamp)})
		}
	}
	return changes, fields, nil
}

func modelSettingChanges(ctx context.Context, st *settings.Store, input settingsPatch) ([]settingChange, map[string]string, error) {
	var changes []settingChange
	fields := make(map[string]string)
	if input.DailyBudgetMicros != nil {
		if *input.DailyBudgetMicros < 0 {
			fields["llm_daily_budget_micros"] = "Enter an amount of 0 or more."
		} else {
			changes = append(changes, settingChange{"llm_daily_budget_micros", *input.DailyBudgetMicros})
		}
	}
	if input.FollowUpNotNowDays != nil {
		if *input.FollowUpNotNowDays < 0 {
			fields["follow_up_not_now_days"] = "Enter a whole number, 0 or more."
		} else {
			changes = append(changes, settingChange{"follow_up_not_now_days", *input.FollowUpNotNowDays})
		}
	}
	if input.Models != nil {
		models, errFields, err := updateModels(ctx, st, *input.Models)
		if err != nil {
			return nil, nil, err
		}
		for key, message := range errFields {
			fields[key] = message
		}
		if len(errFields) == 0 {
			changes = append(changes, settingChange{"llm_models", models})
		}
	}
	return changes, fields, nil
}

func updateCaps(ctx context.Context, st *settings.Store, updates []capInput) ([]settings.Cap, map[string]string, error) {
	var current []settings.Cap
	if err := st.Get(ctx, "caps", &current); err != nil {
		return nil, nil, err
	}
	fields := make(map[string]string)
	seen := make(map[string]bool)
	for _, update := range updates {
		key := update.Channel + "/" + update.Action
		field := "caps." + update.Channel + "." + update.Action
		if seen[key] {
			fields[field] = "Choose each cap once."
			continue
		}
		seen[key] = true
		if update.PerDay < 0 {
			fields[field] = "Enter a whole number, 0 or more."
			continue
		}
		found := false
		for i := range current {
			if current[i].Channel == update.Channel && current[i].Action == update.Action {
				current[i].PerDay = update.PerDay
				found = true
				break
			}
		}
		if !found {
			fields[field] = "Choose a cap already shown on this screen."
		}
	}
	return current, fields, nil
}

func updateModels(ctx context.Context, st *settings.Store, updates map[string]string) (map[string]string, map[string]string, error) {
	var current map[string]string
	if err := st.Get(ctx, "llm_models", &current); err != nil {
		return nil, nil, err
	}
	allowed := []string{"score", "classify", "extract", "draft", "reply", "review", "plan"}
	fields := make(map[string]string)
	for task, model := range updates {
		if !slices.Contains(allowed, task) {
			fields["llm_models"] = "Choose a model task from the list."
			continue
		}
		if model = strings.TrimSpace(model); model == "" {
			delete(current, task)
		} else {
			current[task] = model
		}
	}
	return current, fields, nil
}

func (s *server) getProfile(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	profile, err := svc.Settings.Profile(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	response := profileResponse{
		Name: profile.Name, BusinessName: profile.BusinessName, BusinessAddress: profile.BusinessAddress,
		BookingURL: profile.BookingURL, Services: append([]string{}, profile.Services...),
		Technologies: append([]string{}, profile.Technologies...),
		Portfolio:    make([]portfolioItem, 0, len(profile.Portfolio)),
		PriceRanges:  make([]priceRange, 0, len(profile.PriceRanges)),
		Availability: profile.Availability, ToneExamples: append([]string{}, profile.ToneExamples...),
	}
	for _, item := range profile.Portfolio {
		response.Portfolio = append(response.Portfolio, portfolioItem{Title: item.Title, URL: item.URL, Summary: item.Summary})
	}
	for _, price := range profile.PriceRanges {
		response.PriceRanges = append(response.PriceRanges, priceRange{
			Service: price.Service, From: price.From, To: price.To, Currency: price.Currency,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *server) patchProfile(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var input ownerProfilePayload
	if err := readJSON(r, &input); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	portfolio := make([]settings.PortfolioItem, 0, len(input.Portfolio))
	for _, item := range input.Portfolio {
		portfolio = append(portfolio, settings.PortfolioItem{Title: item.Title, URL: item.URL, Summary: item.Summary})
	}
	prices := make([]settings.PriceRange, 0, len(input.PriceRanges))
	for _, price := range input.PriceRanges {
		prices = append(prices, settings.PriceRange{
			Service: price.Service, From: price.From, To: price.To, Currency: price.Currency,
		})
	}
	profile := settings.OwnerProfile{
		Name: input.Name, BusinessName: input.BusinessName, BusinessAddress: input.BusinessAddress,
		BookingURL: input.BookingURL, Services: input.Services, Technologies: input.Technologies,
		Portfolio: portfolio, PriceRanges: prices,
		Availability: input.Availability, ToneExamples: input.ToneExamples,
	}
	if err := saveProfile(r.Context(), svc, profile); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Saved bool `json:"saved"`
	}{true})
}

func saveProfile(ctx context.Context, svc app.Services, profile settings.OwnerProfile) error {
	return store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		st := svc.Settings.WithTx(tx)
		var saved settings.OwnerProfile
		if err := st.Get(ctx, "owner_profile", &saved); err != nil {
			return err
		}
		if reflect.DeepEqual(saved, profile) {
			return nil
		}
		if err := st.SetProfile(ctx, profile); err != nil {
			return fmt.Errorf("saving owner profile: %w", err)
		}
		_, err := svc.Log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.SettingsChanged, Detail: map[string]any{"key": "owner_profile"},
		})
		return err
	})
}

func (s *server) getCountries(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	countries, err := svc.Settings.Countries(r.Context())
	if err != nil {
		internalError(w, r, err)
		return
	}
	response := countriesResponse{Countries: []countryResponse{}}
	for _, country := range countries {
		row := countryResponse{Code: country.Code, Name: country.Name, Tier: country.Tier,
			EmailMode: country.EmailMode, Note: country.Note}
		if !country.VerifiedAt.IsZero() {
			verifiedAt := country.VerifiedAt
			row.VerifiedAt = &verifiedAt
		}
		if country.EmailMode != "off" {
			response.On++
		}
		response.Countries = append(response.Countries, row)
	}
	response.Total = len(response.Countries)
	writeJSON(w, http.StatusOK, response)
}

func (s *server) patchCountry(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	code := r.PathValue("code")
	var input countryPatch
	if err := readJSON(r, &input); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if _, ok, err := svc.Settings.Country(r.Context(), code); err != nil {
		internalError(w, r, err)
		return
	} else if !ok {
		notFound(w, "no_such_country", "There is no country with this code.")
		return
	}
	err := store.InTx(r.Context(), svc.DB, func(tx *sql.Tx) error {
		if err := svc.Settings.WithTx(tx).SetCountryEmailMode(r.Context(), code, input.EmailMode, strings.TrimSpace(input.Note)); err != nil {
			return invalidSetting{field: "email_mode", err: err}
		}
		_, err := svc.Log.RecordTx(r.Context(), tx, actionlog.Entry{
			Type:   actionlog.SettingsChanged,
			Detail: map[string]any{"key": "countries", "code": code, "email_mode": string(input.EmailMode)},
		})
		return err
	})
	var bad invalidSetting
	if errors.As(err, &bad) {
		invalid(w, map[string]string{bad.field: bad.err.Error()})
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Saved bool `json:"saved"`
	}{true})
}

func saveSettingChanges(ctx context.Context, svc app.Services, changes []settingChange) error {
	return store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		st := svc.Settings.WithTx(tx)
		for _, change := range changes {
			var saved any
			if err := st.Get(ctx, change.key, &saved); err != nil {
				return err
			}
			encoded, err := json.Marshal(change.value)
			if err != nil {
				return fmt.Errorf("encoding setting %q: %w", change.key, err)
			}
			var next any
			if err := json.Unmarshal(encoded, &next); err != nil {
				return fmt.Errorf("decoding setting %q: %w", change.key, err)
			}
			if reflect.DeepEqual(saved, next) {
				continue
			}
			if err := st.Set(ctx, change.key, change.value); err != nil {
				return invalidSetting{field: change.key, err: err}
			}
			if _, err := svc.Log.RecordTx(ctx, tx, actionlog.Entry{
				Type: actionlog.SettingsChanged, Detail: map[string]any{"key": change.key},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
