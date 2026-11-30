package web

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// notThisBotsCountry is the note on a country the fleet took out of this
// bot's list.
const notThisBotsCountry = "Not one of this bot's countries"

// maxConfigureBytes bounds a configure body: an identity is a few kilobytes.
const maxConfigureBytes = 1 << 20

// fleetRoutes registers the calls the fleet makes on this instance
// (architecture-fleet §7). Each needs the shared token, which the fleet
// sends instead of the dashboard's same-origin proof.
func (s *Server) fleetRoutes(mux *http.ServeMux) {
	mux.Handle("GET /fleet/v1/summary", s.fleetOnly(s.fleetSummary))
	mux.Handle("POST /fleet/v1/configure", s.fleetOnly(s.fleetConfigure))
	mux.Handle("POST /fleet/v1/pause", s.fleetOnly(func(w http.ResponseWriter, r *http.Request) {
		s.fleetSetPaused(w, r, true)
	}))
	mux.Handle("POST /fleet/v1/resume", s.fleetOnly(func(w http.ResponseWriter, r *http.Request) {
		s.fleetSetPaused(w, r, false)
	}))
}

// fleetOnly lets a request through only when it carries the shared token,
// compared in constant time. The refusal never repeats what was sent.
func (s *Server) fleetOnly(next http.HandlerFunc) http.Handler {
	want := []byte("Bearer " + s.d.FleetToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "Unauthorized: this call needs the fleet's token.", http.StatusUnauthorized)
			return
		}
		next(w, r)
	})
}

func (s *Server) fleetSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.d.Summary.Now(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sum.Slot, sum.Version = s.d.BotSlot, s.d.Version
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(sum); err != nil {
		slog.DebugContext(r.Context(), "fleet summary went away mid-answer", "err", err)
	}
}

// fleetConfigure sets what the fleet decided for this bot. Everything is
// checked before anything is written, then written in one transaction with
// the settings.changed actions.
func (s *Server) fleetConfigure(w http.ResponseWriter, r *http.Request) {
	var c fleetclient.Configure
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConfigureBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		http.Error(w, "The configuration could not be read: "+err.Error(), http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	countries, err := s.d.Settings.Countries(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if problem := checkConfigure(c, countries); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	err = store.InTx(ctx, s.d.DB, func(tx *sql.Tx) error {
		st := s.d.Settings.WithTx(tx)
		if err := st.SetBot(ctx, c.Name, string(c.Goal)); err != nil {
			return err
		}
		if err := st.SetProfile(ctx, c.Identity); err != nil {
			return err
		}
		if err := st.Set(ctx, "llm_daily_budget_micros", c.BudgetMicros); err != nil {
			return err
		}
		if err := narrowCountries(ctx, st, countries, c.Countries); err != nil {
			return err
		}
		if err := st.SetBotBrief(ctx, c.Brief); err != nil {
			return err
		}
		if err := st.Set(ctx, "bot_start_hint", c.StartHint); err != nil {
			return err
		}
		for _, key := range []string{"bot_name", "bot_goal", "owner_profile", "llm_daily_budget_micros", "countries",
			"bot_brief", "bot_start_hint"} {
			entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": key, "by": "fleet"}}
			if _, err := s.d.Log.RecordTx(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkConfigure returns why c cannot be applied, or "" when it can. The
// countries can only narrow this bot's list: a code the instance does not
// know, or an empty list, is refused.
func checkConfigure(c fleetclient.Configure, known []settings.Country) string {
	switch c.Goal {
	case "book_calls", "get_signups", "grow_audience":
	default:
		return fmt.Sprintf("Unknown goal %q: want book_calls, get_signups or grow_audience.", c.Goal)
	}
	if c.BudgetMicros < 0 {
		return "The daily budget cannot be negative."
	}
	if len(c.Countries) == 0 {
		return "A bot needs at least one country."
	}
	for _, code := range c.Countries {
		if !slices.ContainsFunc(known, func(k settings.Country) bool { return k.Code == code }) {
			return fmt.Sprintf("Unknown country %q.", code)
		}
	}
	return ""
}

// narrowCountries turns email off in every country that is not in codes.
// A listed country keeps its mode: the fleet never turns a country on
// (architecture-fleet invariant 15); only the owner does, on Countries.
func narrowCountries(ctx context.Context, st *settings.Store, all []settings.Country, codes []string) error {
	for _, c := range all {
		if slices.Contains(codes, c.Code) {
			continue
		}
		if err := st.SetCountryEmailMode(ctx, c.Code, "off", notThisBotsCountry); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) fleetSetPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	errs, err := s.saveSettings(r.Context(), []setting{{"paused", paused}})
	if err == nil && len(errs) > 0 {
		err = errors.New(errs["paused"])
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
