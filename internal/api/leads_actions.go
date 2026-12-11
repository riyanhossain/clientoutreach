package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/inbox"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// stopContact stops all contact with the lead for good, exactly as a stop
// reply does (inbox.StopContact). Nothing on this screen undoes it.
func (s *server) stopContact(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	err := svc.Inbox.StopContact(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			Stage leads.Stage `json:"stage"`
		}{leads.StageDoNotContact})
	}
}

type ownAnswerInput struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// writeReply queues the owner's own answer to the lead for approval
// (inbox.WriteReply) and answers the approval item's id.
func (s *server) writeReply(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	var in ownAnswerInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	in.Subject = strings.TrimSpace(in.Subject)
	fields := map[string]string{}
	if in.Subject == "" {
		fields["subject"] = "Write a subject."
	}
	if strings.TrimSpace(in.Body) == "" {
		fields["body"] = "Write your answer."
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	item, err := svc.Inbox.WriteReply(r.Context(), id, in.Subject, in.Body)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case errors.Is(err, inbox.ErrNothingToAnswer):
		invalid(w, map[string]string{"body": "This lead has sent no email to answer."})
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			ItemID int64 `json:"item_id"`
		}{item})
	}
}
