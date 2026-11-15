package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
)

func (s *Server) pause(w http.ResponseWriter, r *http.Request)  { s.setPaused(w, r, true) }
func (s *Server) resume(w http.ResponseWriter, r *http.Request) { s.setPaused(w, r, false) }

// setPaused flips the global pause switch, records the change and sends the
// browser back to the page it came from.
func (s *Server) setPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	ctx := r.Context()
	if err := s.d.Settings.Set(ctx, "paused", paused); err != nil {
		s.fail(w, r, err)
		return
	}
	entry := actionlog.Entry{Type: actionlog.SettingsChanged, Detail: map[string]any{"key": "paused", "value": paused}}
	if _, err := s.d.Log.Record(ctx, entry); err != nil {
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
