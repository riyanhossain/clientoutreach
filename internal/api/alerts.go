package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
)

// alertsLimit is the most alerts the Inbox shows; there is no paging.
const alertsLimit = 100

type alertJSON struct {
	ID     int64     `json:"id"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
	Read   bool      `json:"read"`
	LeadID int64     `json:"leadId"`
}

// listAlerts answers the agent's alerts, read or not, newest first.
func (s *server) listAlerts(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	alerts, err := svc.Notifier.List(r.Context(), false)
	if err != nil {
		internalError(w, r, err)
		return
	}
	out := []alertJSON{} // never nil, so the answer is "alerts": [] and not null
	for _, a := range alerts[:min(len(alerts), alertsLimit)] {
		out = append(out, alertJSON{ID: a.ID, Kind: string(a.Kind), Title: a.Title, Body: a.Body, At: a.At,
			Read: !a.ReadAt.IsZero(), LeadID: a.LeadID})
	}
	writeJSON(w, http.StatusOK, struct {
		Alerts []alertJSON `json:"alerts"`
	}{out})
}

// readAlert marks one alert read. An alert already read answers the same.
func (s *server) readAlert(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, err := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	if err != nil {
		badRequest(w, "bad_id", "An alert's ID is a whole number.")
		return
	}
	// MarkRead changes nothing for an unknown ID, so the 404 needs its own look.
	var one int
	err = svc.DB.QueryRowContext(r.Context(), `SELECT 1 FROM alerts WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w, "no_such_alert", "There is no alert with this ID.")
		return
	}
	if err == nil {
		err = svc.Notifier.MarkRead(r.Context(), id)
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
