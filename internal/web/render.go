package web

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// frame is what the base template draws around every screen.
type frame struct {
	Nav          []navLink
	Paused       bool
	Business     string
	RunningSince string // empty before the first uptime span
	BotName      string // in a fleet: this bot's name, shown under the product mark
	AllBotsURL   string // in a fleet: the fleet's main screen; empty when alone
	Content      any    // the screen's own data, passed to its "content" block
}

type navLink struct {
	navEntry
	Current bool
}

// render writes templates/<name>.html inside the page frame. The screen's
// file defines a "title" and a "content" block. Templates are parsed per
// request: there is one user on loopback, and a broken template then fails
// its request instead of the process.
func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	f, err := s.frame(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Content = data
	if err := Render(w, r, templateFS, f, "templates/base.html", "templates/"+name+".html"); err != nil {
		s.fail(w, r, err)
	}
}

// Render parses files from fsys and writes the page the first of them makes
// from data; the fleet's screens use it too. The page is built in full
// before anything is written, so on an error nothing is written and the
// caller can still answer 500.
func Render(w http.ResponseWriter, r *http.Request, fsys fs.FS, data any, files ...string) error {
	t, err := template.ParseFS(fsys, files...)
	if err != nil {
		return fmt.Errorf("parsing templates %v: %w", files, err)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, path.Base(files[0]), data); err != nil {
		return fmt.Errorf("rendering templates %v: %w", files, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := buf.WriteTo(w); err != nil {
		slog.DebugContext(r.Context(), "browser went away mid-page", "path", r.URL.Path, "err", err)
	}
	return nil
}

// Static serves the embedded stylesheet, script and fonts under /static/,
// so the fleet's screens load the same files and nothing from the network.
func Static() http.Handler { return http.FileServerFS(staticFS) }

func (s *Server) frame(r *http.Request) (frame, error) {
	ctx := r.Context()
	paused, err := s.d.Settings.Paused(ctx)
	if err != nil {
		return frame{}, err
	}
	profile, err := s.d.Settings.Profile(ctx)
	if err != nil {
		return frame{}, err
	}
	f := frame{Paused: paused, Business: profile.BusinessName}
	if s.d.FleetPublicURL != "" {
		if f.BotName, err = s.d.Settings.BotName(ctx); err != nil {
			return frame{}, err
		}
		f.AllBotsURL = s.d.FleetPublicURL
	}
	if err := s.navLinks(r, &f); err != nil {
		return frame{}, err
	}
	now, err := s.now(ctx)
	if err != nil {
		return frame{}, err
	}
	since, ok, err := s.findRunningSince(ctx)
	if err != nil {
		return frame{}, err
	}
	if ok {
		f.RunningSince = when(since, now)
	}
	return f, nil
}

// navLinks fills the sidebar, with the number of items waiting for a
// decision beside Approvals and of replies waiting for an answer beside Inbox.
func (s *Server) navLinks(r *http.Request, f *frame) error {
	pending, _, err := s.d.Approvals.Counts(r.Context())
	if err != nil {
		return err
	}
	waiting, err := s.inboxWaiting(r.Context())
	if err != nil {
		return err
	}
	counts := map[string]int{"/approvals": pending, "/inbox": waiting}
	for _, e := range navEntries() {
		e.Count = counts[e.Path]
		f.Nav = append(f.Nav, navLink{navEntry: e, Current: e.Path == r.URL.Path})
	}
	return nil
}

// fail logs err once, at the boundary, and answers 500.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "dashboard request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "Something went wrong. The details are in the log.", http.StatusInternalServerError)
}

// now is the current time in the owner's timezone, the one their working
// hours are set in ("Local" is the Mac's own zone).
func (s *Server) now(ctx context.Context) (time.Time, error) {
	wh, err := s.d.Settings.WorkingHours(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the owner's timezone: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading timezone %q: %w", wh.Timezone, err)
	}
	return s.d.Clock.Now().In(loc), nil
}

// findRunningSince returns when the latest uptime span started.
func (s *Server) findRunningSince(ctx context.Context) (time.Time, bool, error) {
	var ms int64
	err := s.d.DB.QueryRowContext(ctx, `SELECT started_at FROM uptime_spans ORDER BY started_at DESC LIMIT 1`).Scan(&ms)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("reading the latest uptime span: %w", err)
	}
	return store.FromMs(ms), true, nil
}

// when formats t for the owner relative to now: the time alone today,
// "Tomorrow 08:05", or with its date.
func when(t, now time.Time) string {
	t = t.In(now.Location())
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, 1)):
		return "Tomorrow " + t.Format("15:04")
	default:
		return t.Format("Mon 2 Jan 15:04")
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// dayStart is midnight at the start of t's day, in t's location.
func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}
