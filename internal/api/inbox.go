package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// replyClasses are architecture §6.4's classes, in the order the filter
// shows them.
var replyClasses = []string{"interested", "question", "not_now", "not_interested", "stop", "out_of_office",
	"bounce", "spam", "other"}

// timelineLimit is the most actions a lead's timeline, or the inbox's
// summaries, read.
const timelineLimit = 1000

type inboxPage struct {
	Total   int          `json:"total"`
	Waiting int          `json:"waiting"`
	Classes []classCount `json:"classes"`
	Replies []inboxReply `json:"replies"`
}

type classCount struct {
	Class string `json:"class"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type inboxReply struct {
	ID         int64     `json:"id"`
	LeadID     int64     `json:"lead_id"`
	Lead       string    `json:"lead"`
	Class      string    `json:"class"`
	ClassLabel string    `json:"class_label"`
	Summary    string    `json:"summary"`
	At         time.Time `json:"at"`
	Body       string    `json:"body"`
	ItemID     int64     `json:"item_id"`  // the pending item holding the drafted answer; 0 when none waits
	Answered   bool      `json:"answered"` // an answer was drafted and has been decided
	Pinned     bool      `json:"pinned"`
}

// pendingAnswer finds the pending approval item holding a drafted answer to
// inbound message m, by the draft's In-Reply-To. It is a correlated subquery
// over messages m.
const pendingAnswer = `(SELECT i.id FROM messages r
	JOIN approval_messages am ON am.message_id = r.id
	JOIN approval_items i ON i.id = am.item_id
	WHERE r.direction = 'out' AND m.external_id <> '' AND r.in_reply_to = m.external_id
	AND i.status = 'pending' ORDER BY i.id DESC LIMIT 1)`

// inbox lists the agent's inbound replies newest first, with interested and
// question replies pinned to the top while their drafted answer waits for
// the owner. ?class= filters by class; the totals count every reply.
func (s *server) inbox(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	class := r.URL.Query().Get("class")
	rows, err := inboxRows(r.Context(), svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	p := inboxPage{Total: len(rows), Classes: []classCount{}, Replies: []inboxReply{}}
	for _, c := range replyClasses {
		cc := classCount{Class: c, Label: classLabel(c)}
		for _, row := range rows {
			if row.Class == c {
				cc.Count++
			}
		}
		if cc.Count > 0 || c == class {
			p.Classes = append(p.Classes, cc)
		}
	}
	for _, row := range rows {
		if row.Pinned {
			p.Waiting++
		}
		if class == "" || row.Class == class {
			p.Replies = append(p.Replies, row)
		}
	}
	slices.SortStableFunc(p.Replies, func(a, b inboxReply) int {
		switch {
		case a.Pinned == b.Pinned:
			return 0
		case a.Pinned:
			return -1
		default:
			return 1
		}
	})
	writeJSON(w, http.StatusOK, p)
}

// inboxRows reads every inbound message, newest first.
func inboxRows(ctx context.Context, svc app.Services) ([]inboxReply, error) {
	summaries, err := replySummaries(ctx, svc.Log, 0)
	if err != nil {
		return nil, err
	}
	rs, err := svc.DB.QueryContext(ctx, `SELECT m.id, m.lead_id, l.name, m.classification,
		coalesce(m.sent_at, m.created_at), m.body, coalesce(`+pendingAnswer+`, 0),
		EXISTS (SELECT 1 FROM messages r JOIN approval_messages am ON am.message_id = r.id
			WHERE r.direction = 'out' AND m.external_id <> '' AND r.in_reply_to = m.external_id)
		FROM messages m JOIN leads l ON l.id = m.lead_id
		WHERE m.direction = 'in' ORDER BY coalesce(m.sent_at, m.created_at) DESC, m.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing replies: %w", err)
	}
	defer rs.Close()
	var rows []inboxReply
	for rs.Next() {
		var row inboxReply
		var at int64
		var drafted bool
		if err := rs.Scan(&row.ID, &row.LeadID, &row.Lead, &row.Class, &at, &row.Body, &row.ItemID, &drafted); err != nil {
			return nil, fmt.Errorf("scanning reply: %w", err)
		}
		row.ClassLabel, row.Summary, row.At = classLabel(row.Class), summaries[row.ID], store.FromMs(at)
		row.Pinned = row.ItemID != 0 && (row.Class == "interested" || row.Class == "question")
		row.Answered = drafted && row.ItemID == 0
		rows = append(rows, row)
	}
	return rows, rs.Err()
}

// replySummaries maps inbound message ids to the classifier's one-sentence
// summary, which lives only in the reply.classified action. leadID 0 reads
// every lead's.
func replySummaries(ctx context.Context, log *actionlog.Log, leadID int64) (map[int64]string, error) {
	es, err := log.List(ctx, actionlog.Filter{Types: []string{actionlog.ReplyClassified}, LeadID: leadID,
		Limit: timelineLimit})
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, e := range es {
		id, _ := e.Detail["message_id"].(float64)
		summary, _ := e.Detail["summary"].(string)
		if _, seen := out[int64(id)]; !seen {
			out[int64(id)] = summary
		}
	}
	return out, nil
}

// classLabel is the owner's word for a reply class.
func classLabel(class string) string {
	labels := map[string]string{"interested": "Interested", "question": "Question", "not_now": "Not now",
		"not_interested": "Not interested", "stop": "Stop", "out_of_office": "Out of office", "bounce": "Bounced",
		"spam": "Spam", "other": "Other"}
	return cmp.Or(labels[class], "Not read yet")
}
