package web

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// healthz tells Docker's health check and the fleet that the dashboard is
// serving, and which version it runs (architecture-fleet §7).
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	err := json.NewEncoder(w).Encode(struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}{true, s.d.Version})
	if err != nil {
		slog.DebugContext(r.Context(), "health check went away mid-answer", "err", err)
	}
}
