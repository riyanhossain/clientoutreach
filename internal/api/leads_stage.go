package api

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// followUpStages are the stages where a lead's planned follow-ups still make
// sense. A move to any other stage cancels them (architecture-r10 §4).
var followUpStages = []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted}

type stageInput struct {
	To   leads.Stage `json:"to"`
	Note string      `json:"note"`
}

// setStage moves a lead to the stage the owner chose, with cause
// "manual: <note>". A move the pipeline refuses answers 422 with its reason.
// A move out of followUpStages stops the lead's enrolments; it suppresses nothing.
func (s *server) setStage(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	var in stageInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if !slices.Contains(allStages, in.To) {
		invalid(w, map[string]string{"to": "Choose a stage from the list."})
		return
	}
	cause := strings.TrimSpace("manual: " + strings.TrimSpace(in.Note))
	var err error
	if !slices.Contains(followUpStages, in.To) {
		// Stop first, as the inbox does, so a failure in between leaves
		// nothing planned for a lead the owner has already answered.
		err = svc.Campaigns.StopForLead(r.Context(), id, "owner_stage")
	}
	if err == nil {
		err = svc.Leads.SetStage(r.Context(), id, in.To, cause)
	}
	if err == nil && in.To == leads.StageQualified {
		// The owner saying the lead is real is a verdict, so drafting's
		// "only a verified lead" has no side door.
		err = svc.Verify.Decide(r.Context(), id, verify.Verified, in.Note)
	}
	switch {
	case errors.Is(err, leads.ErrIllegalStage):
		invalid(w, map[string]string{"to": err.Error()})
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			Stage leads.Stage `json:"stage"`
		}{in.To})
	}
}
