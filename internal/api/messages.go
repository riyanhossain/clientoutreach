package api

import (
	"net/http"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// editMessage saves the owner's subject and body of one queued step and
// answers with its item. A sequence message gets the footer appended again,
// so it cannot be changed or removed (architecture §9, invariant 5); a reply
// is stored as written. A step threaded to step 1 keeps its stored subject,
// its fallback: it goes out under step 1's.
func (s *server) editMessage(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	msgID, ok := pathInt64(w, r, "mid")
	if !ok {
		return
	}
	var req struct{ Subject, Body string }
	if err := readJSON(r, &req); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	// Read-only, as the old screen's handler ran it: the newest item the message is queued in.
	var itemID int64
	err := svc.DB.QueryRowContext(ctx, `SELECT item_id FROM approval_messages WHERE message_id = ?
		ORDER BY item_id DESC LIMIT 1`, msgID).Scan(&itemID)
	if err != nil {
		approvalFailed(w, r, err)
		return
	}
	m, err := svc.Messages.Get(ctx, msgID)
	if err != nil {
		internalError(w, r, err)
		return
	}
	p, err := svc.Settings.Profile(ctx)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if _, editable := editableBody(m, p); !editable {
		conflict(w, "locked", "The profile changed after this was drafted. Reject it so it's redrafted.")
		return
	}
	if !stillToCome(m) {
		conflict(w, "already_sent", "This email has started to go out, so it can no longer change.")
		return
	}
	// Browsers send a textarea's line breaks as CRLF.
	body := strings.ReplaceAll(req.Body, "\r\n", "\n")
	if m.Channel != "" && m.Channel != "email" {
		body = strings.TrimSpace(body)
	}
	if m.EnrollmentID != 0 {
		body += message.Footer(p)
	}
	_, msgs, err := svc.Approvals.Get(ctx, itemID)
	if err != nil {
		internalError(w, r, err)
		return
	}
	if _, threaded := threadFirst(m, msgs); threaded {
		req.Subject = m.Subject
	}
	if err := svc.Approvals.EditMessage(ctx, msgID, req.Subject, body); err != nil {
		approvalFailed(w, r, err)
		return
	}
	rd, err := newApprovalReader(ctx, svc)
	if err == nil {
		var it approvalItem
		if it, err = rd.item(ctx, itemID); err == nil {
			writeJSON(w, http.StatusOK, it)
			return
		}
	}
	internalError(w, r, err)
}
