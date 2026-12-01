package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// control runs pause, resume, start or stop on one bot.
func (s *server) control(w http.ResponseWriter, r *http.Request) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > maxBots {
		http.NotFound(w, r)
		return
	}
	var act func(context.Context, int) error
	switch r.PathValue("action") {
	case "pause":
		act = s.app.PauseBot
	case "resume":
		act = s.app.ResumeBot
	case "start":
		act = s.app.StartBot
	case "stop":
		act = s.app.StopBot
	default:
		http.NotFound(w, r)
		return
	}
	s.done(w, r, r.PathValue("action"), slot, act(r.Context(), slot))
}

func (s *server) pauseAll(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, "pause-all", 0, s.app.PauseAll(r.Context()))
}

func (s *server) resumeAll(w http.ResponseWriter, r *http.Request) {
	s.done(w, r, "resume-all", 0, s.app.ResumeAll(r.Context()))
}

// done sends the browser back to the page the control was on, which shows
// the result. An error is logged here and named only by its action on the
// page, since it may carry an instance's answer.
func (s *server) done(w http.ResponseWriter, r *http.Request, action string, slot int, err error) {
	q := url.Values{}
	if err != nil {
		slog.ErrorContext(r.Context(), "fleet control failed", "action", action, "slot", slot, "err", err)
		q.Set("failed", action)
	} else {
		q.Set("done", action)
	}
	if slot > 0 {
		q.Set("slot", strconv.Itoa(slot))
	}
	http.Redirect(w, r, backOf(r)+"?"+q.Encode(), http.StatusSeeOther)
}

// backOf is the form's "back" path when it is a path on this server, else
// the Fleet screen.
func backOf(r *http.Request) string {
	back := r.PostFormValue("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.ContainsAny(back, `\?#`) {
		return "/"
	}
	return back
}

// noticeOf is the result line a control's redirect asked for, or "".
func noticeOf(r *http.Request, rows []botRow) string {
	q := r.URL.Query()
	action, failed := q.Get("done"), false
	if action == "" {
		action, failed = q.Get("failed"), true
	}
	name := "Bot " + q.Get("slot")
	for _, row := range rows {
		if strconv.Itoa(row.Slot) == q.Get("slot") {
			name = row.Name
		}
	}
	outcome, doing := "", ""
	switch action {
	case "pause":
		outcome, doing = name+" is paused.", "Pausing "+name
	case "resume":
		outcome, doing = name+" is sending again.", "Resuming "+name
	case "start":
		outcome, doing = name+" is starting.", "Starting "+name
	case "stop":
		outcome, doing = name+" is stopped.", "Stopping "+name
	case "create":
		outcome, doing = name+" is created and starting.", "Setting up "+name
	case "pause-all":
		outcome, doing = "Every running bot is paused.", "Pausing every bot"
	case "resume-all":
		outcome, doing = "Every running bot is sending again.", "Resuming every bot"
	case "env-own":
		outcome, doing = name+" now uses its own browser.", "Setting up a browser for "+name
	case "env-shared":
		outcome, doing = "Browser choice saved for "+name+". Changes take effect at its next turn.", "Saving the browser choice for "+name
	case "env-none":
		outcome, doing = name+" no longer uses a browser.", "Updating the browser choice for "+name
	case "env-start":
		outcome, doing = "The environment was saved.", "Starting the browser for "+name
	case "env":
		outcome, doing = "Browser choice saved.", "Updating the browser for "+name
	default:
		return ""
	}
	if failed {
		return doing + " did not work. The details are in the log."
	}
	return outcome
}
