package api

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// alertsBody is the System screen's "Email me when something needs me":
// the owner's own address for alert emails, "" for none.
type alertsBody struct {
	AlertEmail string `json:"alert_email"`
}

func (s *server) systemAlerts(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var to string
	if err := svc.Settings.Get(r.Context(), "alert_email", &to); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alertsBody{AlertEmail: to})
}

// saveSystemAlerts saves the alert address, or clears it when it is empty.
func (s *server) saveSystemAlerts(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var in alertsBody
	if err := readJSON(r, &in); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	to := strings.TrimSpace(in.AlertEmail)
	if to != "" {
		problem, err := alertAddressProblem(r.Context(), svc, to)
		if err != nil {
			internalError(w, r, err)
			return
		}
		if problem != "" {
			invalid(w, map[string]string{"alert_email": problem})
			return
		}
	}
	if err := saveSetting(r.Context(), svc, "alert_email", to); err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alertsBody{AlertEmail: to})
}

// alertAddressProblem says in the owner's words why to cannot receive alert
// emails, or "". An address that is a lead's, at a lead's website domain or
// on the do-not-contact list is refused here, as the guard would refuse
// every email to it (owner_alert).
func alertAddressProblem(ctx context.Context, svc app.Services, to string) (string, error) {
	email := leads.NormalizeEmail(to)
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to || email == "" {
		return "Type an address of your own, such as you@example.com.", nil
	}
	_, domain, _ := strings.Cut(email, "@")
	var taken bool
	err := svc.DB.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM lead_identities WHERE kind = 'email' AND normalized = ?)
		OR EXISTS (SELECT 1 FROM leads WHERE domain = ?)
		OR EXISTS (SELECT 1 FROM suppressions WHERE (kind = 'email' AND value = ?) OR (kind = 'domain' AND value = ?))`,
		email, domain, email, domain).Scan(&taken)
	if err != nil {
		return "", fmt.Errorf("checking the alert address: %w", err)
	}
	if taken {
		return "This address is a lead's or on the do-not-contact list. Use an address of your own.", nil
	}
	return "", nil
}

// testSystemAlert raises one alert titled "Test alert" and runs the
// alerts.email job once, answering whether it sent.
func (s *server) testSystemAlert(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	var to string
	if err := svc.Settings.Get(r.Context(), "alert_email", &to); err != nil {
		internalError(w, r, err)
		return
	}
	if to == "" {
		invalid(w, map[string]string{"alert_email": "Save an address before sending a test."})
		return
	}
	err := svc.Notifier.Alert(r.Context(), notify.KindNeedsReview, "Test alert",
		"You sent this test from the System screen.", 0)
	if err != nil {
		internalError(w, r, err)
		return
	}
	sent, err := svc.Sequences.EmailAlerts(r.Context(), s.PublicURL)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Sent bool `json:"sent"`
	}{sent})
}
