package web

import (
	"database/sql"
	"net/http"
	"net/url"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func (s *Server) pause(w http.ResponseWriter, r *http.Request)  { s.setPaused(w, r, true) }
func (s *Server) resume(w http.ResponseWriter, r *http.Request) { s.setPaused(w, r, false) }

// setPaused flips the global pause switch and records the change in one
// transaction, then sends the browser back to the page it came from.
func (s *Server) setPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	ctx := r.Context()
	err := store.InTx(ctx, s.d.DB, func(tx *sql.Tx) error {
		if err := s.d.Settings.WithTx(tx).Set(ctx, "paused", paused); err != nil {
			return err
		}
		entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": "paused", "value": paused}}
		_, err := s.d.Log.RecordTx(ctx, tx, entry)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, back(r), http.StatusSeeOther)
}

// back is the path of the page that posted. Only the path is kept, and a
// "//" path is refused, so the redirect cannot leave the dashboard.
func back(r *http.Request) string {
	u, err := url.Parse(r.Referer())
	if err != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return u.Path
}
