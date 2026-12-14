package api

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// maxSuppressionLines is the most entries one import takes.
const maxSuppressionLines = 1000

// suppressionsCSV answers the shared do-not-contact list as a file to
// download. It holds people's addresses, so the browser keeps no copy.
func (s *server) suppressionsCSV(w http.ResponseWriter, r *http.Request) {
	// Written in full first, so a failure still answers a clean 500.
	var b bytes.Buffer
	if err := s.Registry.WriteSuppressionsCSV(r.Context(), &b); err != nil {
		internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="do-not-contact.csv"`)
	if _, err := w.Write(b.Bytes()); err != nil {
		slog.ErrorContext(r.Context(), "writing the do-not-contact list", "err", err)
	}
}

// importSuppressions adds the owner's own entries, one email address or
// domain per line, to the shared do-not-contact list for the whole install.
// The entries are people's addresses, so none is echoed or logged.
func (s *server) importSuppressions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Entries string `json:"entries"`
		Confirm bool   `json:"confirm"`
	}
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	var lines []string
	for line := range strings.Lines(body.Entries) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	switch {
	case !body.Confirm:
		invalid(w, map[string]string{"confirm": "Confirm that the entries are permanent before adding them."})
		return
	case len(lines) == 0:
		invalid(w, map[string]string{"entries": "Enter at least one email address or domain."})
		return
	case len(lines) > maxSuppressionLines:
		invalid(w, map[string]string{"entries": "Enter at most 1,000 lines at a time."})
		return
	}

	var res struct {
		Added   int `json:"added"`
		Skipped int `json:"skipped"`
		Invalid int `json:"invalid"`
	}
	for _, line := range lines {
		// Suppress normalises and validates each kind, and refuses a free-mail domain.
		e := fleetclient.Suppression{Kind: "domain", Value: line, Reason: "owner_import"}
		if strings.Contains(line, "@") {
			e.Kind = "email"
		}
		added, err := s.Registry.Suppress(r.Context(), e)
		switch {
		case errors.Is(err, fleet.ErrInvalid), errors.Is(err, fleet.ErrFreeMailDomain):
			res.Invalid++
		case err != nil:
			internalError(w, r, err)
			return
		case added:
			res.Added++
		default:
			res.Skipped++
		}
	}
	writeJSON(w, http.StatusOK, res)
}
