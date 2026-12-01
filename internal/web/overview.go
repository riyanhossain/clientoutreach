package web

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// minForPercent is the smallest denominator a percentage is shown for;
// below it the counts alone are shown (PRD §7.4).
const minForPercent = 20

// flightsShown is how many sequences in flight the Overview lists.
const flightsShown = 5

// funnelStages are the Overview's pipeline columns, in order.
var funnelStages = []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted,
	leads.StageReplied, leads.StagePositive, leads.StageCallBooked}

type overviewView struct {
	Days               int
	Updated            string
	Pending, Urgent    int
	Funnel             []funnelRow
	Replied            funnelRow
	NeedsYou           []needRow
	Channels           []channelRow
	SpendToday, Budget string
	SpendPeriod        string
	Flights            []flightRow
	FlightLegend       []legendItem
}

type funnelRow struct {
	Label string
	Count int
	Width string // the bar's share of found, as a CSS percentage
	Conv  string // conversion from the stage before, with its counts
}

type needRow struct{ Href, Title, Note, Button string }

type channelRow struct {
	Name                         string
	Contacted, Replied, Positive int
	Status, StatusClass, Reason  string
	Today                        string // first contacts sent today against today's cap
}

type flightRow struct {
	ID    int64
	Name  string
	Strip template.HTML
}

type legendItem struct {
	Icon  template.HTML
	Label string
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	days := 30
	if r.URL.Query().Get("days") == "7" {
		days = 7
	}
	v, err := s.overviewView(r.Context(), days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "overview/overview", v)
}

func (s *Server) overviewView(ctx context.Context, days int) (overviewView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return overviewView{}, err
	}
	today := dayStart(now)
	since := today.AddDate(0, 0, 1-days)
	v := overviewView{Days: days, Updated: now.Format("15:04"), FlightLegend: legend("Sent", "Planned", "Reply", "Cancelled")}

	goal, err := s.d.Settings.BotGoal(ctx)
	if err != nil {
		return overviewView{}, err
	}
	if v.Funnel, err = s.funnel(ctx, since, goal); err != nil {
		return overviewView{}, err
	}
	v.Replied = v.Funnel[3]
	if v.Pending, v.Urgent, err = s.d.Approvals.Counts(ctx); err != nil {
		return overviewView{}, err
	}
	if v.Channels, err = s.channelRows(ctx, since, today); err != nil {
		return overviewView{}, err
	}
	if v.NeedsYou, err = s.needsYou(ctx, v.Pending, v.Urgent, v.Channels); err != nil {
		return overviewView{}, err
	}
	if v.SpendToday, v.Budget, v.SpendPeriod, err = s.spend(ctx, today, since); err != nil {
		return overviewView{}, err
	}
	if v.Flights, err = s.flights(ctx); err != nil {
		return overviewView{}, err
	}
	return v, nil
}

// funnel counts the leads that reached each stage since since: found from
// lead.found, the rest from lead.stage_changed.
func (s *Server) funnel(ctx context.Context, since time.Time, goal string) ([]funnelRow, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT
			CASE WHEN type = ? THEN 'found' ELSE json_extract(detail_json, '$.to') END AS stage,
			COUNT(DISTINCT lead_id)
		FROM actions WHERE type IN (?, ?) AND at >= ? GROUP BY stage`,
		actionlog.LeadFound, actionlog.LeadFound, actionlog.LeadStageChanged, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("counting the funnel: %w", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var stage string
		var n int
		if err := rows.Scan(&stage, &n); err != nil {
			return nil, fmt.Errorf("counting the funnel: %w", err)
		}
		counts[stage] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting the funnel: %w", err)
	}

	found := counts[string(leads.StageFound)]
	out := make([]funnelRow, len(funnelStages))
	for i, st := range funnelStages {
		n := counts[string(st)]
		out[i] = funnelRow{Label: goalStageLabel(st, goal), Count: n, Width: "0%"}
		if found > 0 {
			out[i].Width = fmt.Sprintf("%.1f%%", min(float64(n)*100/float64(found), 100))
		}
		if i > 0 {
			out[i].Conv = conversion(n, out[i-1].Count, strings.ToLower(out[i-1].Label))
		}
	}
	return out, nil
}

// conversion is n as a share of prev, with prev's count beside it, or the
// two counts alone when prev is too small to say anything.
func conversion(n, prev int, prevLabel string) string {
	if prev < minForPercent {
		return fmt.Sprintf("%d of %d, too few to say", n, prev)
	}
	return fmt.Sprintf("%d%% of %d %s", (n*200+prev)/(2*prev), prev, prevLabel)
}

// needsYou lists what is waiting on the owner, each linked to its screen.
func (s *Server) needsYou(ctx context.Context, pending, urgent int, chans []channelRow) ([]needRow, error) {
	var out []needRow
	if pending > 0 {
		out = append(out, needRow{Href: "/approvals", Title: countOf(pending, "draft", "drafts") + " to approve",
			Note: fmt.Sprintf("%d urgent", urgent), Button: "Review"})
	}
	unread, err := s.d.Notifier.UnreadCount(ctx)
	if err != nil {
		return nil, err
	}
	if unread > 0 {
		out = append(out, needRow{Href: "/inbox", Title: countOf(unread, "unread alert", "unread alerts"),
			Note: "Hot leads, stopped channels and budget warnings", Button: "Open"})
	}
	var stopped []string
	for _, c := range chans {
		if c.StatusClass == "neg" {
			stopped = append(stopped, c.Name+": "+c.Reason)
		}
	}
	if len(stopped) > 0 {
		out = append(out, needRow{Href: "/channels", Title: countOf(len(stopped), "channel", "channels") + " stopped",
			Note: strings.Join(stopped, "; "), Button: "Check"})
	}
	unresolved, err := s.d.Guard.Unresolved(ctx)
	if err != nil {
		return nil, err
	}
	if n := len(unresolved); n > 0 {
		out = append(out, needRow{Href: "/channels", Title: countOf(n, "send", "sends") + " to check",
			Note: "It may or may not have gone out", Button: "Check"})
	}
	if s.d.Improve != nil {
		open, err := s.d.Improve.CountOpen(ctx)
		if err != nil {
			return nil, err
		}
		if open > 0 {
			out = append(out, needRow{Href: "/suggestions", Title: countOf(open, "suggestion", "suggestions"),
				Note: "From the weekly review", Button: "Review"})
		}
	}
	return out, nil
}

// channelRows reports each channel that is turned on or carried a message
// since since.
func (s *Server) channelRows(ctx context.Context, since, today time.Time) ([]channelRow, error) {
	names, err := s.activeChannels(ctx, since)
	if err != nil {
		return nil, err
	}
	var out []channelRow
	for _, ch := range names {
		row := channelRow{Name: channelName(ch)}
		err := s.d.DB.QueryRowContext(ctx, `SELECT
				COUNT(DISTINCT CASE WHEN direction = 'out' AND status = 'sent' AND sent_at >= ? THEN lead_id END),
				COUNT(DISTINCT CASE WHEN direction = 'in' AND created_at >= ? THEN lead_id END),
				COUNT(DISTINCT CASE WHEN direction = 'in' AND classification = 'interested' AND created_at >= ? THEN lead_id END)
			FROM messages WHERE channel = ?`, store.Ms(since), store.Ms(since), store.Ms(since), ch).
			Scan(&row.Contacted, &row.Replied, &row.Positive)
		if err != nil {
			return nil, fmt.Errorf("counting %s outcomes: %w", ch, err)
		}
		state, err := s.d.Guard.ChannelState(ctx, ch)
		if err != nil {
			return nil, err
		}
		row.Status, row.StatusClass = channelStatus(state.Status)
		row.Reason = state.Reason
		// A failed send does not count against the cap; one with an unknown
		// outcome does, as in safety.
		var sent int
		if err := s.d.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger
			WHERE channel = ? AND action = 'first_contact' AND intent_at >= ? AND failed_at IS NULL`,
			ch, store.Ms(today)).Scan(&sent); err != nil {
			return nil, fmt.Errorf("counting today's %s sends: %w", ch, err)
		}
		limit, _, err := s.d.Guard.EffectiveCap(ctx, ch, "first_contact")
		if err != nil {
			return nil, err
		}
		row.Today = fmt.Sprintf("%d of %d", sent, limit)
		out = append(out, row)
	}
	return out, nil
}

func (s *Server) activeChannels(ctx context.Context, since time.Time) ([]string, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT channel FROM channel_state
		UNION SELECT channel FROM messages WHERE COALESCE(sent_at, created_at) >= ? ORDER BY channel`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("listing active channels: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var ch string
		if err := rows.Scan(&ch); err != nil {
			return nil, fmt.Errorf("listing active channels: %w", err)
		}
		names = append(names, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing active channels: %w", err)
	}
	return names, nil
}

// spend returns model spend today, the daily budget and spend since since.
func (s *Server) spend(ctx context.Context, today, since time.Time) (spentToday, budget, spentPeriod string, err error) {
	day, err := llm.SpendSince(ctx, s.d.DB, today)
	if err != nil {
		return "", "", "", err
	}
	period, err := llm.SpendSince(ctx, s.d.DB, since)
	if err != nil {
		return "", "", "", err
	}
	b, err := s.d.Settings.DailyBudgetMicros(ctx)
	if err != nil {
		return "", "", "", err
	}
	return money(day), money(b), money(period), nil
}

// flights lists the leads whose sequences are running, most recently
// changed first, with each one's strip.
func (s *Server) flights(ctx context.Context) ([]flightRow, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT l.id, l.name FROM enrollments e JOIN leads l ON l.id = e.lead_id
		WHERE e.status = 'active' ORDER BY e.updated_at DESC, e.id DESC LIMIT ?`, flightsShown)
	if err != nil {
		return nil, fmt.Errorf("listing sequences in flight: %w", err)
	}
	var out []flightRow
	for rows.Next() {
		var f flightRow
		if err := rows.Scan(&f.ID, &f.Name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("listing sequences in flight: %w", err)
		}
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing sequences in flight: %w", err)
	}
	// The strips are read after the rows are closed: the pool has one
	// connection.
	for i := range out {
		msgs, err := s.d.Messages.ListByLead(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Strip, _, _ = sequenceStrip(msgs, 168)
	}
	return out, nil
}

func legend(labels ...string) []legendItem {
	kinds := []string{markSent, markPlanned, markReply, markCancelled}
	out := make([]legendItem, len(labels))
	for i, l := range labels {
		out[i] = legendItem{Icon: markIcon(kinds[i]), Label: l}
	}
	return out
}

// countOf is n with the singular or plural noun.
func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func channelName(ch string) string {
	if ch == "email" {
		return "Email"
	}
	return ch
}

// channelStatus is the owner's word for a safety.State status and its pill.
func channelStatus(status string) (label, class string) {
	switch status {
	case "ok":
		return "Working", "pos"
	case "stopped":
		return "Stopped", "neg"
	default:
		return "Off", ""
	}
}
