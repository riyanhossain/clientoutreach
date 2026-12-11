package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/approval"
)

// approvalQueue is the Approvals screen's queue: every pending item counted
// by kind, and the ones the filter shows grouped with replies first.
type approvalQueue struct {
	Total        int             `json:"total"`
	OldestWait   string          `json:"oldest_wait"` // "" when nothing waits
	Counts       map[string]int  `json:"counts"`
	WaitingPosts *approvalPosts  `json:"waiting_posts,omitempty"`
	Groups       []approvalGroup `json:"groups"`
}

// approvalPosts are the weekly posts waiting on the Posts screen.
type approvalPosts struct {
	Count int    `json:"count"`
	Text  string `json:"text"`
}

type approvalGroup struct {
	Kind  string        `json:"kind"`
	Title string        `json:"title"`
	Items []approvalRow `json:"items"`
}

type approvalRow struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Urgent bool   `json:"urgent"`
	When   string `json:"when"`
	Line   string `json:"line"`
}

// approvalGroups are the queue's groups in the screen's order, by the kind
// the API names them with.
var approvalGroups = []struct{ kind, title string }{
	{"reply", "Replies, answer these first"},
	{"spot", "Spot checks"},
	{"sequence", "New sequences"},
	{"social", "Social"},
}

// apiKind is the API's word for an approval item's kind.
func apiKind(kind string) string {
	if kind == "spot_check" {
		return "spot"
	}
	return kind
}

func (s *server) getApprovals(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	ctx := r.Context()
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "all"
	}
	if _, ok := map[string]bool{"all": true, "sequence": true, "reply": true, "spot": true, "social": true}[kind]; !ok {
		badRequest(w, "bad_kind", "Kind is all, sequence, reply, spot or social.")
		return
	}
	rd, err := newApprovalReader(ctx, svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	items, err := svc.Approvals.Pending(ctx)
	if err != nil {
		internalError(w, r, err)
		return
	}
	q := approvalQueue{Total: len(items), Counts: map[string]int{"all": len(items)}, Groups: []approvalGroup{}}
	if len(items) > 0 {
		q.OldestWait = waitedFor(rd.now.Sub(oldestItem(items)))
	}
	if q.WaitingPosts, err = rd.waitingPosts(ctx); err != nil {
		internalError(w, r, err)
		return
	}
	for _, g := range approvalGroups {
		q.Counts[g.kind] = 0
		group := approvalGroup{Kind: g.kind, Title: g.title}
		for _, it := range items {
			if apiKind(it.Kind) != g.kind {
				continue
			}
			q.Counts[g.kind]++
			if kind != "all" && kind != g.kind {
				continue
			}
			row, err := rd.queueRow(ctx, it)
			if err != nil {
				internalError(w, r, err)
				return
			}
			group.Items = append(group.Items, row)
		}
		if len(group.Items) > 0 {
			q.Groups = append(q.Groups, group)
		}
	}
	writeJSON(w, http.StatusOK, q)
}

// queueRow is an item's line in the queue: who, when, and what it holds.
func (rd approvalReader) queueRow(ctx context.Context, it approval.Item) (approvalRow, error) {
	lead, err := rd.svc.Leads.Get(ctx, it.LeadID)
	if err != nil {
		return approvalRow{}, err
	}
	_, msgs, err := rd.svc.Approvals.Get(ctx, it.ID)
	if err != nil {
		return approvalRow{}, err
	}
	row := approvalRow{ID: it.ID, Name: lead.Name, Urgent: it.Urgent, When: rd.when(it.CreatedAt),
		Line: fmt.Sprintf("%d emails, first one goes today", len(msgs))}
	switch it.Kind {
	case "spot_check":
		row.Line = "Spot check: first email already sent"
	case "social":
		row.Line, err = rd.socialQueueLine(ctx, it, msgs)
	case "reply":
		var in *approvalInbound
		in, err = rd.answered(ctx, msgs)
		row.Line = "Reply"
		if in != nil && in.Summary != "" {
			row.Line = "Reply: " + in.Summary
		}
	}
	return row, err
}

func oldestItem(items []approval.Item) time.Time {
	first := items[0].CreatedAt
	for _, it := range items {
		if it.CreatedAt.Before(first) {
			first = it.CreatedAt
		}
	}
	return first
}

// waitedFor is a wait in the design's words: "40 m", "3 h 10 m" or "2 days".
func waitedFor(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d m", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h %d m", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}

// waitingPosts says how many weekly posts wait on the Posts screen, or nil.
func (rd approvalReader) waitingPosts(ctx context.Context) (*approvalPosts, error) {
	if rd.svc.Posts == nil {
		return nil, nil
	}
	pending, err := rd.svc.Posts.Pending(ctx)
	if err != nil || len(pending) == 0 {
		return nil, err
	}
	n := len(pending)
	what, verb := fmt.Sprintf("%d posts", n), "are"
	if n == 1 {
		what, verb = "1 post", "is"
	}
	for _, p := range pending[1:] {
		if p.WeekOf != pending[0].WeekOf {
			return &approvalPosts{Count: n, Text: fmt.Sprintf("%s %s waiting", what, verb)}, nil
		}
	}
	if d, err := time.Parse(time.DateOnly, pending[0].WeekOf); err == nil {
		what += " for the week of " + d.Format("2 Jan")
	}
	return &approvalPosts{Count: n, Text: fmt.Sprintf("%s %s waiting", what, verb)}, nil
}
