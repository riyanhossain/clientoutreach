package web

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/approval"
)

type approvalsView struct {
	Total            int
	Oldest           string // how long the oldest item has waited
	Kinds            []kindTab
	SocialStamp      bool
	WaitingPosts     int
	WaitingPostsText string
	Queue            []queueRow
	Item             *itemView // the item shown beside the queue; nil when the queue is empty
}

// kindTab is one choice of the queue's filter.
type kindTab struct {
	Label, Href string
	Count       int
	Current     bool
}

type queueRow struct {
	ID         int64
	Name       string
	Urgent     bool
	SpotCheck  bool
	Social     bool
	Href       string
	When, Line string
	Current    bool
}

// approvalsPage lists the pending items, urgent first, and shows the one
// chosen with ?item= (or the first) beside the list.
func (s *Server) approvalsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items, err := s.d.Approvals.Pending(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	chosen, _ := strconv.ParseInt(r.URL.Query().Get("item"), 10, 64)
	v := approvalsView{Total: len(items), Kinds: kindTabs(items, kind)}
	if len(items) > 0 {
		v.Oldest = waited(now.Sub(oldest(items)))
	}
	if v.WaitingPosts, v.WaitingPostsText, err = s.waitingPostsCard(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, it := range items {
		k := it.Kind
		if k == "spot_check" {
			k = "sequence" // listed with the sequences, as kindTabs counts it
		}
		if kind != "" && k != kind {
			continue
		}
		row, err := s.queueRow(ctx, it, kind, now)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		v.Queue = append(v.Queue, row)
	}
	if len(v.Queue) > 0 {
		pick := 0
		for i, row := range v.Queue {
			if row.ID == chosen {
				pick = i
			}
		}
		v.Queue[pick].Current = true
		iv, err := s.itemView(ctx, v.Queue[pick].ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		v.Item = &iv
	}
	v.SocialStamp = kind == "social" || (v.Item != nil && v.Item.Social != nil)
	s.render(w, r, "approvals/approvals", v)
}

// queueRow is an item's line in the queue: who, when, and what it holds.
func (s *Server) queueRow(ctx context.Context, it approval.Item, kind string, now time.Time) (queueRow, error) {
	lead, err := s.d.Leads.Get(ctx, it.LeadID)
	if err != nil {
		return queueRow{}, err
	}
	_, msgs, err := s.d.Approvals.Get(ctx, it.ID)
	if err != nil {
		return queueRow{}, err
	}
	href := fmt.Sprintf("/approvals?item=%d", it.ID)
	if kind != "" {
		href = fmt.Sprintf("/approvals?kind=%s&item=%d", kind, it.ID)
	}
	row := queueRow{ID: it.ID, Name: lead.Name, Urgent: it.Urgent, Href: href, When: when(it.CreatedAt, now),
		Line: fmt.Sprintf("%d emails, first one goes today", len(msgs))}
	switch it.Kind {
	case "spot_check":
		row.SpotCheck, row.Line = true, "Spot check: first email already sent"
		return row, nil
	case "social":
		row.Social = true
		row.Line, err = s.socialQueueLine(ctx, it, msgs)
		return row, err
	case "reply":
		in, err := s.answered(ctx, msgs, now)
		if err != nil {
			return queueRow{}, err
		}
		row.Line = "Reply"
		if in != nil && in.Summary != "" {
			row.Line = "Reply: " + in.Summary
		}
	}
	return row, nil
}

func kindTabs(items []approval.Item, current string) []kindTab {
	var seqCount, replyCount, socialCount int
	for _, it := range items {
		switch it.Kind {
		case "reply":
			replyCount++
		case "social":
			socialCount++
		default:
			seqCount++
		}
	}
	tabs := []kindTab{{Label: "All", Href: "/approvals", Count: len(items), Current: current == ""}}
	if socialCount > 0 || current == "social" {
		tabs = append(tabs, kindTab{Label: "Social", Href: "/approvals?kind=social", Count: socialCount, Current: current == "social"})
	}
	tabs = append(tabs,
		kindTab{Label: "Sequences", Href: "/approvals?kind=sequence", Count: seqCount, Current: current == "sequence"},
		kindTab{Label: "Replies", Href: "/approvals?kind=reply", Count: replyCount, Current: current == "reply"},
	)
	return tabs
}

func oldest(items []approval.Item) time.Time {
	first := items[0].CreatedAt
	for _, it := range items {
		if it.CreatedAt.Before(first) {
			first = it.CreatedAt
		}
	}
	return first
}

// waited is a wait in the design's words: "40 m", "3 h 10 m" or "2 days".
func waited(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d m", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h %d m", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}

func (s *Server) waitingPostsCard(ctx context.Context) (int, string, error) {
	if s.d.Posts == nil {
		return 0, "", nil
	}
	pending, err := s.d.Posts.Pending(ctx)
	if err != nil || len(pending) == 0 {
		return 0, "", err
	}
	sameWeek := true
	for _, p := range pending[1:] {
		if p.WeekOf != pending[0].WeekOf {
			sameWeek = false
			break
		}
	}
	verb := "are"
	if len(pending) == 1 {
		verb = "is"
	}
	if sameWeek {
		if d, err := time.Parse(time.DateOnly, pending[0].WeekOf); err == nil {
			return len(pending), fmt.Sprintf("%s for the week of %s %s waiting",
				count(len(pending), "post", "posts"), d.Format("2 Jan"), verb), nil
		}
	}
	return len(pending), fmt.Sprintf("%s %s waiting", count(len(pending), "post", "posts"), verb), nil
}
