package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
)

// approvalDone answers a decision that took the item out of the queue.
type approvalDone struct {
	Text string `json:"text"`
}

// snoozeLengths are the snoozes the screen offers.
var snoozeLengths = map[string]time.Duration{"1d": 24 * time.Hour, "3d": 3 * 24 * time.Hour, "1w": 7 * 24 * time.Hour}

// None of the decisions below sends anything: approving only changes status
// in approval.Service, and the sequence runner sends through the guard.

func (s *server) approveItem(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "aid")
	if !ok {
		return
	}
	rd, err := newApprovalReader(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	v, err := rd.item(r.Context(), id)
	if err != nil {
		approvalFailed(w, r, err)
		return
	}
	if v.Pending && v.Blocked {
		what := "emails"
		if v.Social != nil {
			what = "draft"
		}
		conflict(w, "blocked", "Fix the problems in the "+what+" before approving.")
		return
	}
	if err := svc.Approvals.Approve(r.Context(), id); err != nil {
		approvalFailed(w, r, err)
		return
	}
	text := "Approved. Nothing is sent now: the agent sends each email on its planned day."
	switch v.Kind {
	case "spot":
		text = "Marked as looking right. Nothing about the campaign's trust changed."
	case "social":
		text = "Approved. Nothing is sent now: the agent sends it in its next turn within your caps and working hours."
	}
	writeJSON(w, http.StatusOK, approvalDone{text})
}

func (s *server) rejectItem(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "aid")
	if !ok {
		return
	}
	var req struct{ Pick, Note string }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	// A quick pick and the owner's note join as "wrong tone: too formal".
	var parts []string
	for _, p := range []string{req.Pick, req.Note} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	reason := strings.Join(parts, ": ")
	if reason == "" {
		invalid(w, map[string]string{"reason": "Give a reason to reject, so the next draft can avoid it."})
		return
	}
	it, _, err := svc.Approvals.Get(r.Context(), id)
	if err != nil {
		approvalFailed(w, r, err)
		return
	}
	if err := svc.Approvals.Reject(r.Context(), id, reason); err != nil {
		approvalFailed(w, r, err)
		return
	}
	text := "Rejected: " + reason + ". It will not be sent."
	if it.Kind == "spot_check" {
		text = "Rejected: " + reason + ". Nothing more goes to this lead, and the campaign is back to review all."
	}
	writeJSON(w, http.StatusOK, approvalDone{text})
}

func (s *server) snoozeItem(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "aid")
	if !ok {
		return
	}
	var req struct{ For string }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	length, ok := snoozeLengths[req.For]
	if !ok {
		invalid(w, map[string]string{"for": "Choose 1 day, 3 days or 1 week."})
		return
	}
	rd, err := newApprovalReader(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	until := rd.now.Add(length)
	if err := svc.Approvals.Snooze(r.Context(), id, until); err != nil {
		approvalFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, approvalDone{"Snoozed until " + rd.when(until) + ". It comes back to the queue then."})
}
