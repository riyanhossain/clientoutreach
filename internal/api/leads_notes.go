package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/app"
)

// maxNoteRunes is the longest note, in characters (architecture-r10 §9.2).
const maxNoteRunes = 2000

// addNote keeps the owner's note on a lead. The text is never logged: an
// error is logged without the request's body.
func (s *server) addNote(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	text := strings.TrimSpace(strings.ReplaceAll(in.Text, "\r\n", "\n"))
	switch n := utf8.RuneCountInString(text); {
	case n == 0:
		invalid(w, map[string]string{"text": "Write the note first."})
		return
	case n > maxNoteRunes:
		invalid(w, map[string]string{"text": "Keep the note to 2,000 characters."})
		return
	}
	err := svc.Leads.AddNote(r.Context(), id, text)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		noSuchLead(w)
	case err != nil:
		internalError(w, r, err)
	default:
		writeJSON(w, http.StatusCreated, struct{}{})
	}
}
