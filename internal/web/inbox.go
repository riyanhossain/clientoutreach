package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// replyClasses are architecture §6.4's classes, in the order the filter
// shows them.
var replyClasses = []string{"interested", "question", "not_now", "not_interested", "stop", "out_of_office",
	"bounce", "spam", "other"}

type inboxView struct {
	Total, Waiting int
	Classes        []kindTab
	Rows           []inboxRow
}

type inboxRow struct {
	ID, LeadID                   int64
	ItemID                       int64 // the pending item holding the drafted answer; 0 when none waits
	Lead                         string
	Class, ClassLabel, ClassPill string
	Summary, When, Body          string
	Answered                     bool // an answer was drafted and has been decided
	Pinned                       bool
}

// pendingAnswer finds the pending approval item holding a drafted answer to
// inbound message m, by the draft's In-Reply-To. It is a correlated subquery
// over messages m.
const pendingAnswer = `(SELECT i.id FROM messages r
	JOIN approval_messages am ON am.message_id = r.id
	JOIN approval_items i ON i.id = am.item_id
	WHERE r.direction = 'out' AND m.external_id <> '' AND r.in_reply_to = m.external_id
	AND i.status = 'pending' ORDER BY i.id DESC LIMIT 1)`

// inboxPage lists inbound replies newest first, with interested and question
// replies pinned to the top while their drafted answer waits for the owner.
// ?class= filters by class.
func (s *Server) inboxPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	class := r.URL.Query().Get("class")
	rows, err := s.inboxRows(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := inboxView{Total: len(rows), Classes: classTabs(rows, class)}
	for _, row := range rows {
		if row.Pinned {
			v.Waiting++
		}
		if class == "" || row.Class == class {
			v.Rows = append(v.Rows, row)
		}
	}
	slices.SortStableFunc(v.Rows, func(a, b inboxRow) int {
		switch {
		case a.Pinned == b.Pinned:
			return 0
		case a.Pinned:
			return -1
		default:
			return 1
		}
	})
	s.render(w, r, "inbox/inbox", v)
}

// inboxRows reads every inbound message, newest first.
func (s *Server) inboxRows(ctx context.Context) ([]inboxRow, error) {
	now, err := s.now(ctx)
	if err != nil {
		return nil, err
	}
	summaries, err := s.replySummaries(ctx, 0)
	if err != nil {
		return nil, err
	}
	rs, err := s.d.DB.QueryContext(ctx, `SELECT m.id, m.lead_id, l.name, m.classification,
		coalesce(m.sent_at, m.created_at), m.body, coalesce(`+pendingAnswer+`, 0),
		EXISTS (SELECT 1 FROM messages r JOIN approval_messages am ON am.message_id = r.id
			WHERE r.direction = 'out' AND m.external_id <> '' AND r.in_reply_to = m.external_id)
		FROM messages m JOIN leads l ON l.id = m.lead_id
		WHERE m.direction = 'in' ORDER BY coalesce(m.sent_at, m.created_at) DESC, m.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing replies: %w", err)
	}
	defer rs.Close()
	var rows []inboxRow
	for rs.Next() {
		var row inboxRow
		var at int64
		var drafted bool
		if err := rs.Scan(&row.ID, &row.LeadID, &row.Lead, &row.Class, &at, &row.Body, &row.ItemID, &drafted); err != nil {
			return nil, fmt.Errorf("scanning reply: %w", err)
		}
		row.ClassLabel, row.ClassPill = classLabel(row.Class)
		row.Summary, row.When = summaries[row.ID], when(store.FromMs(at), now)
		row.Pinned = row.ItemID != 0 && (row.Class == "interested" || row.Class == "question")
		row.Answered = drafted && row.ItemID == 0
		rows = append(rows, row)
	}
	return rows, rs.Err()
}

// replySummaries maps inbound message ids to the classifier's one-sentence
// summary, which lives only in the reply.classified action. leadID 0 reads
// every lead's.
func (s *Server) replySummaries(ctx context.Context, leadID int64) (map[int64]string, error) {
	es, err := s.d.Log.List(ctx, actionlog.Filter{Types: []string{actionlog.ReplyClassified}, LeadID: leadID,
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

// inboxWaiting counts the replies waiting for the owner's answer: interested
// or question replies whose drafted answer is pending. It is the Inbox's
// count in the sidebar.
func (s *Server) inboxWaiting(ctx context.Context) (int, error) {
	var n int
	err := s.d.DB.QueryRowContext(ctx, `SELECT count(*) FROM messages m WHERE m.direction = 'in'
		AND m.classification IN ('interested', 'question') AND `+pendingAnswer+` IS NOT NULL`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting replies waiting for an answer: %w", err)
	}
	return n, nil
}

func classTabs(rows []inboxRow, current string) []kindTab {
	tabs := []kindTab{{Label: "All", Href: "/inbox", Count: len(rows), Current: current == ""}}
	for _, c := range replyClasses {
		label, _ := classLabel(c)
		tab := kindTab{Label: label, Href: "/inbox?class=" + url.QueryEscape(c), Current: current == c}
		for _, row := range rows {
			if row.Class == c {
				tab.Count++
			}
		}
		if tab.Count > 0 || tab.Current {
			tabs = append(tabs, tab)
		}
	}
	return tabs
}

// classLabel is the owner's word for a reply class and its pill colour.
func classLabel(class string) (label, pill string) {
	switch class {
	case "interested":
		return "Interested", "pos"
	case "question":
		return "Question", "data"
	case "not_now":
		return "Not now", ""
	case "not_interested":
		return "Not interested", ""
	case "stop":
		return "Stop", "neg"
	case "out_of_office":
		return "Out of office", ""
	case "bounce":
		return "Bounced", "neg"
	case "spam":
		return "Spam", ""
	case "other":
		return "Other", ""
	default:
		return "Not read yet", ""
	}
}
