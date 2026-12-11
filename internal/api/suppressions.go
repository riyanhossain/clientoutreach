package api

import (
	"bytes"
	"log/slog"
	"net/http"
)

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
