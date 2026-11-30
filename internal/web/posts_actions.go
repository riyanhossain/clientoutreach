package web

import (
	"net/http"
	"strings"
	"time"
)

// approvePostWeek approves every clean draft in the Monday week {week} and
// leaves drafts with validation problems or missing facts waiting.
func (s *Server) approvePostWeek(w http.ResponseWriter, r *http.Request) {
	if s.d.Posts == nil {
		http.NotFound(w, r)
		return
	}
	week := r.PathValue("week")
	d, err := time.Parse(time.DateOnly, week)
	if err != nil || d.Weekday() != time.Monday {
		http.Error(w, "Invalid week.", http.StatusBadRequest)
		return
	}
	if _, err := s.d.Posts.ApproveWeek(r.Context(), week); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/posts", http.StatusSeeOther)
}

// editPost saves the owner's revised body, clears any missing-fact hold, and
// returns an approved post to draft so it waits for approval again.
func (s *Server) editPost(w http.ResponseWriter, r *http.Request) {
	if s.d.Posts == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	body := strings.ReplaceAll(r.FormValue("body"), "\r\n", "\n")
	if err := s.d.Posts.Edit(r.Context(), id, body); err != nil {
		s.handlePostChangeErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/posts", http.StatusSeeOther)
}

// rejectPost marks post {id} rejected and cancels its waiting targets.
func (s *Server) rejectPost(w http.ResponseWriter, r *http.Request) {
	if s.d.Posts == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.FormValue("reason"))
	if err := s.d.Posts.Reject(r.Context(), id, reason); err != nil {
		s.handlePostChangeErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/posts", http.StatusSeeOther)
}

// cancelPost marks post {id} cancelled and cancels its waiting targets.
func (s *Server) cancelPost(w http.ResponseWriter, r *http.Request) {
	if s.d.Posts == nil {
		http.NotFound(w, r)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.d.Posts.Cancel(r.Context(), id); err != nil {
		s.handlePostChangeErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/posts", http.StatusSeeOther)
}

func (s *Server) handlePostChangeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case isNotFoundErr(err):
		http.NotFound(w, r)
	case strings.Contains(err.Error(), "can no longer change"):
		s.renderPosts(w, r, 0, "This post can no longer be changed because it was already handed over or decided.")
	default:
		s.fail(w, r, err)
	}
}
