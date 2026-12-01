package web

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// snoozeLengths are the snoozes the screen offers.
var snoozeLengths = map[string]time.Duration{"1d": 24 * time.Hour, "3d": 3 * 24 * time.Hour, "1w": 7 * 24 * time.Hour}

// decidedView replaces an item that has left the queue, and removes its
// line from the queue.
type decidedView struct {
	ID   int64
	Text string
}

// The actions below answer htmx with the item's new markup. None sends
// anything: approving only changes status, and the sequence runner sends.

func (s *Server) approveItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := s.itemView(r.Context(), id)
	if err != nil {
		s.decided(w, r, id, err, "")
		return
	}
	if v.Pending && v.Blocked {
		v.Problem = "Fix the problems in the emails before approving."
		if v.Social != nil {
			v.Problem = "Fix the problems in the draft before approving."
		}
		s.renderPart(w, r, "item", v)
		return
	}
	err = s.d.Approvals.Approve(r.Context(), id)
	if v.SpotCheck {
		s.decided(w, r, id, err, "Marked as looking right. Nothing about the campaign's trust changed.")
		return
	}
	if v.Social != nil {
		s.decided(w, r, id, err, "Approved. Nothing is sent now: the bot sends it in its next turn within your caps and working hours.")
		return
	}
	s.decided(w, r, id, err, "Approved. Nothing is sent now: the bot sends each email on its planned day.")
}

func (s *Server) rejectItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	reason := rejectReason(r.FormValue("pick"), r.FormValue("note"))
	if reason == "" {
		v, err := s.itemView(r.Context(), id)
		if err == nil && !v.Pending {
			err = approval.ErrNotPending
		}
		if err != nil {
			s.decided(w, r, id, err, "")
			return
		}
		v.Problem = "Give a reason to reject, so the next draft can avoid it."
		s.renderPart(w, r, "item", v)
		return
	}
	it, _, err := s.d.Approvals.Get(r.Context(), id)
	if err != nil {
		s.decided(w, r, id, err, "")
		return
	}
	done := "Rejected: " + reason + ". It will not be sent."
	if it.Kind == "spot_check" {
		done = "Rejected: " + reason + ". Nothing more goes to this lead, and the campaign is back to review all."
	}
	err = s.d.Approvals.Reject(r.Context(), id, reason)
	s.decided(w, r, id, err, done)
}

func (s *Server) snoozeItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	length, ok := snoozeLengths[r.FormValue("for")]
	if !ok {
		http.Error(w, "Choose 1 day, 3 days or 1 week.", http.StatusBadRequest)
		return
	}
	now, err := s.now(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	until := now.Add(length)
	err = s.d.Approvals.Snooze(r.Context(), id, until)
	s.decided(w, r, id, err, "Snoozed until "+when(until, now)+". It comes back to the queue then.")
}

// editMessage saves the owner's subject and body. A sequence message gets
// the footer appended again, so it cannot be changed or removed
// (architecture §9, invariant 5); a reply is stored as written.
func (s *Server) editMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	msgID, ok := pathID(w, r)
	if !ok {
		return
	}
	var itemID int64
	err := s.d.DB.QueryRowContext(ctx, `SELECT item_id FROM approval_messages WHERE message_id = ?
		ORDER BY item_id DESC LIMIT 1`, msgID).Scan(&itemID)
	if err != nil {
		s.decided(w, r, 0, fmt.Errorf("finding the item of message %d: %w", msgID, err), "")
		return
	}
	m, err := s.d.Messages.Get(ctx, msgID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.d.Settings.Profile(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, editable := editableBody(m, p); editable {
		// Browsers send a textarea's line breaks as CRLF.
		body := strings.ReplaceAll(r.FormValue("body"), "\r\n", "\n")
		if m.Channel != "" && m.Channel != "email" {
			body = strings.TrimSpace(body)
		}
		if m.EnrollmentID != 0 {
			body += message.Footer(p)
		}
		if err := s.d.Approvals.EditMessage(ctx, msgID, r.FormValue("subject"), body); err != nil {
			s.decided(w, r, itemID, err, "")
			return
		}
	}
	v, err := s.itemView(ctx, itemID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range v.Messages {
		v.Messages[i].Saved = v.Messages[i].ID == msgID && !v.Messages[i].Locked
	}
	s.renderPart(w, r, "item", v)
}

// decided answers an action that took the item out of the queue, or found
// it already gone. err from the action decides which.
func (s *Server) decided(w http.ResponseWriter, r *http.Request, id int64, err error, done string) {
	switch {
	case errors.Is(err, approval.ErrNotPending):
		s.renderPart(w, r, "decided", decidedView{ID: id, Text: "This item was already decided, so nothing changed."})
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		s.fail(w, r, err)
	default:
		s.renderPart(w, r, "decided", decidedView{ID: id, Text: done})
	}
}

// renderPart writes one block of the approvals template without the page
// frame, for htmx to swap into the page.
func (s *Server) renderPart(w http.ResponseWriter, r *http.Request, block string, data any) {
	t, err := template.ParseFS(templateFS, "templates/approvals/approvals.html")
	if err != nil {
		s.fail(w, r, fmt.Errorf("parsing approvals template: %w", err))
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, block, data); err != nil {
		s.fail(w, r, fmt.Errorf("rendering approvals %s: %w", block, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := buf.WriteTo(w); err != nil {
		slog.DebugContext(r.Context(), "browser went away mid-response", "path", r.URL.Path, "err", err)
	}
}

// rejectReason joins a quick pick and the owner's note: "wrong tone: too
// formal". Either may be empty.
func rejectReason(pick, note string) string {
	var parts []string
	for _, p := range []string{pick, note} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ": ")
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
