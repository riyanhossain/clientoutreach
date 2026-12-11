package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/start"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// notThisAgentsCountry is the note on a country the job took out of an
// agent's list.
const notThisAgentsCountry = "Not one of this agent's countries"

// postWelcome takes step 2, the job: the whole form is checked before
// anything is saved, then the agent is created and configured. Steps 3 and 4
// post to the agent's settings and connections routes instead.
func (s *server) postWelcome(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("step") != "2" {
		notFound(w, "no_such_step", "Only the job is posted here; the model and the mailbox have their own routes.")
		return
	}
	var in jobInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	trimJob(&in)
	budget, fields := checkJob(in)
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	ctx := r.Context()
	a, err := s.Host.Create(ctx, in.Name, in.Goal)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if err := s.configureAgent(ctx, a, in, budget); err != nil {
		// Nothing half-made is left behind, even when the owner has gone.
		err = errors.Join(err, s.Host.Delete(context.WithoutCancel(ctx), a.ID))
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, agentOf(a))
}

func trimJob(in *jobInput) {
	for _, f := range []*string{&in.Start, &in.Name, &in.Goal, &in.IdentityName, &in.BusinessName,
		&in.BusinessAddress, &in.BookingURL, &in.Budget} {
		*f = strings.TrimSpace(*f)
	}
	for i := range in.Answers {
		in.Answers[i] = strings.TrimSpace(in.Answers[i])
	}
}

// checkJob returns the daily budget in millionths of a dollar, and what is
// wrong with the form by field.
func checkJob(in jobInput) (int64, map[string]string) {
	fields := map[string]string{}
	if in.Name == "" {
		fields["name"] = "Give the agent a name."
	}
	if !slices.Contains(goals, in.Goal) {
		fields["goal"] = "Choose a goal."
	}
	if len(in.Answers) == 0 || in.Answers[0] == "" {
		fields["answers"] = "Answer the first question. The agent builds its strategy from it."
	}
	if in.IdentityName == "" || in.BusinessName == "" {
		fields["identity"] = "Fill in the name and the business it speaks as."
	}
	dollars, err := strconv.ParseFloat(strings.TrimPrefix(in.Budget, "$"), 64)
	if err != nil || dollars < 0 || math.IsInf(dollars, 0) || math.IsNaN(dollars) {
		fields["budget"] = "Write the budget in dollars, such as $1.00."
	}
	known := settings.TargetCountries()
	switch {
	case len(in.Countries) == 0:
		fields["countries"] = "Choose at least one country."
	case slices.ContainsFunc(in.Countries, func(code string) bool {
		return !slices.ContainsFunc(known, func(c settings.Country) bool { return c.Code == code })
	}):
		fields["countries"] = "Choose countries from the list."
	}
	return int64(math.Round(dollars * 1e6)), fields
}

// pointOf is the starting point called id; any other id starts from nothing.
func pointOf(id string) start.Point {
	p, err := start.Get(id)
	if err != nil {
		p, _ = start.Get("nothing")
	}
	return p
}

// jobBrief writes the answered questions as the agent's brief, one per
// paragraph, each after its question.
func jobBrief(in jobInput) string {
	var parts []string
	for i, label := range pointOf(in.Start).Questions {
		if i < len(in.Answers) && in.Answers[i] != "" {
			parts = append(parts, label+": "+in.Answers[i])
		}
	}
	return strings.Join(parts, "\n\n")
}

// configureAgent writes the job to the new agent in one transaction, with a
// settings.changed row per key. Countries only narrow: a listed country
// keeps its mode and every other one goes off, so nothing is turned on
// (architecture-fleet invariant 15).
func (s *server) configureAgent(ctx context.Context, a fleet.Agent, in jobInput, budget int64) error {
	inst, ok := s.Agents.Agent(a.ID)
	if !ok {
		return fmt.Errorf("agent %s was created but is not running", a.ID)
	}
	svc := inst.Services()
	countries, err := svc.Settings.Countries(ctx)
	if err != nil {
		return err
	}
	return store.InTx(ctx, svc.DB, func(tx *sql.Tx) error {
		st := svc.Settings.WithTx(tx)
		if err := st.SetBot(ctx, in.Name, in.Goal); err != nil {
			return err
		}
		profile := settings.OwnerProfile{Name: in.IdentityName, BusinessName: in.BusinessName,
			BusinessAddress: in.BusinessAddress, BookingURL: in.BookingURL}
		if err := st.SetProfile(ctx, profile); err != nil {
			return err
		}
		if err := st.Set(ctx, "llm_daily_budget_micros", budget); err != nil {
			return err
		}
		for _, c := range countries {
			if !slices.Contains(in.Countries, c.Code) {
				if err := st.SetCountryEmailMode(ctx, c.Code, "off", notThisAgentsCountry); err != nil {
					return err
				}
			}
		}
		if err := st.SetBotBrief(ctx, jobBrief(in)); err != nil {
			return err
		}
		if err := st.Set(ctx, "bot_start_hint", pointOf(in.Start).Hint); err != nil {
			return err
		}
		for _, key := range []string{"bot_name", "bot_goal", "owner_profile", "llm_daily_budget_micros", "countries",
			"bot_brief", "bot_start_hint"} {
			entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": key}}
			if _, err := svc.Log.RecordTx(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
}
