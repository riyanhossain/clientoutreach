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

type stageInput struct {
	To   leads.Stage `json:"to"`
	Note string      `json:"note"`
}

// setStage moves a lead to the stage the owner chose, with cause
// "manual: <note>". A move the pipeline refuses answers 422 with its reason.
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
	err := svc.Leads.SetStage(r.Context(), id, in.To, cause)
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
