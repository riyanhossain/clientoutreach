// routes.go is an append-only registry (architecture §3). Each screen adds
// the packages it needs to Deps and its routes to the table, and never
// reorders or removes existing lines, so parallel tasks merge cleanly.

package web

import (
	"database/sql"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// Deps are the packages the dashboard reads from and acts through.
type Deps struct {
	DB       *sql.DB
	Settings *settings.Store
	Log      *actionlog.Log
	Jobs     *jobs.Queue
	Clock    clock.Clock
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.Handle("GET /static/", http.FileServerFS(staticFS))
	mux.Handle("GET /{$}", http.RedirectHandler("/system", http.StatusSeeOther)) // until CO-022 adds Overview
	mux.HandleFunc("GET /system", s.system)
	mux.HandleFunc("GET /costs", s.costs)
	mux.HandleFunc("POST /pause", s.pause)
	mux.HandleFunc("POST /resume", s.resume)
}
