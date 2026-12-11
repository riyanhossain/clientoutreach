package api

import (
	"errors"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

// addAccount adds a network to an environment, signed out, only once the
// owner has accepted that network's terms (R6-10).
func (s *server) addAccount(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	var in struct {
		Network     string `json:"network"`
		AcceptTerms bool   `json:"accept_terms"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if _, found, err := s.Registry.Environment(r.Context(), slot); err != nil || !found {
		if err != nil {
			internalError(w, r, err)
			return
		}
		noSuchEnvironment(w)
		return
	}
	if !in.AcceptTerms {
		invalid(w, map[string]string{"accept_terms": "Tick the box accepting the network's terms before adding it."})
		return
	}
	err := s.Browsers.AddAccount(r.Context(), slot, in.Network, true)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, fleet.ErrInvalid):
		invalid(w, map[string]string{"network": "Choose a supported network this environment does not have yet."})
	default:
		internalError(w, r, err)
	}
}

// checkSignIn is the owner's "I've signed in": a signed-in account that was
// signed out or stopped moves to Reading only.
func (s *server) checkSignIn(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	signedIn, err := s.Browsers.CheckSignIn(r.Context(), slot, r.PathValue("network"))
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, struct {
			SignedIn bool `json:"signed_in"`
		}{signedIn})
	case errors.Is(err, fleet.ErrInvalid):
		notFound(w, "no_such_account", "This environment has no account on that network.")
	default:
		internalError(w, r, err)
	}
}

// goLive is the owner's "Go live", only from Reading only.
func (s *server) goLive(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlot(w, r)
	if !ok {
		return
	}
	err := s.Browsers.GoLive(r.Context(), slot, r.PathValue("network"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, fleet.ErrInvalid):
		conflict(w, "not_reading_only", "The account must be in Reading only before it goes live.")
	default:
		internalError(w, r, err)
	}
}

// useEnvironment sets the environment the agent uses, or none for slot 0;
// the agent takes it up at its next turn.
func (s *server) useEnvironment(w http.ResponseWriter, r *http.Request, _ *app.App, _ app.Services) {
	var in struct {
		Slot int `json:"slot"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	refuse := func() { invalid(w, map[string]string{"slot": "Choose an environment that is set up, or none."}) }
	if in.Slot < 0 || in.Slot > maxEnvironments {
		refuse()
		return
	}
	id := r.PathValue("id")
	err := s.Browsers.UseEnvironment(r.Context(), id, in.Slot)
	if errors.Is(err, fleet.ErrInvalid) {
		refuse()
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	if a, ok := s.findAgent(w, r, id); ok {
		writeJSON(w, http.StatusOK, envUserJSON{ID: a.ID, Name: a.Name, EnvSlot: a.EnvSlot})
	}
}
