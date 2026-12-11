package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	// flightsShown is how many sequences in flight the Overview lists.
	flightsShown = 5
	// stripDays is how many days a sequence strip spans.
	stripDays = 10
)

// funnelStages are the pipeline's columns, in order.
var funnelStages = []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted,
	leads.StageReplied, leads.StagePositive, leads.StageCallBooked}

// agentOverview answers one agent's Overview over the last 7 or 30 days.
func (s *server) agentOverview(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	days := 30
	if r.URL.Query().Get("days") == "7" {
		days = 7
	}
	v, err := agentOverviewOf(r.Context(), svc, days)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func agentOverviewOf(ctx context.Context, svc app.Services, days int) (agentOverviewJSON, error) {
	wh, err := svc.Settings.WorkingHours(ctx)
	if err != nil {
		return agentOverviewJSON{}, err
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return agentOverviewJSON{}, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	now := svc.Clock.Now().In(loc)
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	since := today.AddDate(0, 0, 1-days)
	v := agentOverviewJSON{UpdatedAt: now, Days: days, StripDays: stripDays}

	goal, err := svc.Settings.BotGoal(ctx)
	if err != nil {
		return v, err
	}
	if v.Funnel, err = funnel(ctx, svc, since, goal); err != nil {
		return v, err
	}
	if v.Pending, v.Urgent, err = svc.Approvals.Counts(ctx); err != nil {
		return v, err
	}
	if v.Channels, err = channels(ctx, svc, since, today); err != nil {
		return v, err
	}
	if svc.Improve != nil {
		if v.Suggestions, err = svc.Improve.CountOpen(ctx); err != nil {
			return v, err
		}
	}
	if v.Needs, err = agentNeedsOf(ctx, svc, v); err != nil {
		return v, err
	}
	if v.Spend, err = spend(ctx, svc, today, since); err != nil {
		return v, err
	}
	v.Flights, err = flights(ctx, svc)
	return v, err
}

// funnel counts the leads that reached each stage since since: found from
// lead.found, the rest from lead.stage_changed.
func funnel(ctx context.Context, svc app.Services, since time.Time, goal string) ([]stageJSON, error) {
	rows, err := svc.DB.QueryContext(ctx, `SELECT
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
	labels := map[leads.Stage]string{leads.StageFound: "Found", leads.StageQualified: "Qualified",
		leads.StageContacted: "Contacted", leads.StageReplied: "Replied", leads.StagePositive: "Positive",
		leads.StageCallBooked: "Call booked"}
	if goal == "get_signups" {
		labels[leads.StageCallBooked] = "Signed up"
	}
	out := make([]stageJSON, len(funnelStages))
	for i, st := range funnelStages {
		out[i] = stageJSON{Stage: string(st), Label: labels[st], Count: counts[string(st)]}
	}
	return out, nil
}

// channels reports each channel that is turned on or carried a message
// since since.
func channels(ctx context.Context, svc app.Services, since, today time.Time) ([]channelJSON, error) {
	names, err := activeChannels(ctx, svc, since)
	if err != nil {
		return nil, err
	}
	out := []channelJSON{}
	for _, ch := range names {
		row := channelJSON{Channel: ch}
		err := svc.DB.QueryRowContext(ctx, `SELECT
				COUNT(DISTINCT CASE WHEN direction = 'out' AND status = 'sent' AND sent_at >= ? THEN lead_id END),
				COUNT(DISTINCT CASE WHEN direction = 'in' AND created_at >= ? THEN lead_id END),
				COUNT(DISTINCT CASE WHEN direction = 'in' AND classification = 'interested' AND created_at >= ? THEN lead_id END)
			FROM messages WHERE channel = ?`, store.Ms(since), store.Ms(since), store.Ms(since), ch).
			Scan(&row.Contacted, &row.Replied, &row.Positive)
		if err != nil {
			return nil, fmt.Errorf("counting %s outcomes: %w", ch, err)
		}
		state, err := svc.Guard.ChannelState(ctx, ch)
		if err != nil {
			return nil, err
		}
		row.Status, row.Reason = state.Status, state.Reason
		if row.Status != "ok" && row.Status != "stopped" {
			row.Status = "off"
		}
		// A failed send does not count against the cap; one with an unknown
		// outcome does, as in safety.
		if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM send_ledger
			WHERE channel = ? AND action = 'first_contact' AND intent_at >= ? AND failed_at IS NULL`,
			ch, store.Ms(today)).Scan(&row.FirstToday); err != nil {
			return nil, fmt.Errorf("counting today's %s sends: %w", ch, err)
		}
		if row.FirstCap, _, err = svc.Guard.EffectiveCap(ctx, ch, "first_contact"); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

func activeChannels(ctx context.Context, svc app.Services, since time.Time) ([]string, error) {
	rows, err := svc.DB.QueryContext(ctx, `SELECT channel FROM channel_state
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

// agentNeedsOf lists what is waiting on the owner in this agent, each
// linked to its screen. Links are relative to the agent's scope.
func agentNeedsOf(ctx context.Context, svc app.Services, v agentOverviewJSON) ([]agentNeedJSON, error) {
	out := []agentNeedJSON{}
	if v.Pending > 0 {
		out = append(out, agentNeedJSON{What: countOf(v.Pending, "draft", "drafts") + " to approve",
			Note: fmt.Sprintf("%d urgent", v.Urgent), Action: "Review", Href: "approvals"})
	}
	unread, err := svc.Notifier.UnreadCount(ctx)
	if err != nil {
		return nil, err
	}
	if unread > 0 {
		out = append(out, agentNeedJSON{What: countOf(unread, "unread alert", "unread alerts"),
			Note: "Hot leads, stopped channels and budget warnings", Action: "Open", Href: "inbox"})
	}
	for _, c := range v.Channels {
		if c.Status == "stopped" {
			out = append(out, agentNeedJSON{What: networkLabel(c.Channel) + " stopped", Note: c.Reason, Action: "Check", Href: "channels"})
		}
	}
	unresolved, err := svc.Guard.Unresolved(ctx)
	if err != nil {
		return nil, err
	}
	if n := len(unresolved); n > 0 {
		out = append(out, agentNeedJSON{What: countOf(n, "send", "sends") + " to check",
			Note: "It may or may not have gone out", Action: "Check", Href: "channels"})
	}
	if v.Suggestions > 0 {
		out = append(out, agentNeedJSON{What: countOf(v.Suggestions, "suggestion", "suggestions"),
			Note: "From the weekly review", Action: "Review", Href: "suggestions"})
	}
	return out, nil
}

// spend is model spend today, the daily budget and spend since since.
func spend(ctx context.Context, svc app.Services, today, since time.Time) (spendJSON, error) {
	var out spendJSON
	var err error
	if out.TodayMicros, err = llm.SpendSince(ctx, svc.DB, today); err != nil {
		return out, err
	}
	if out.PeriodMicros, err = llm.SpendSince(ctx, svc.DB, since); err != nil {
		return out, err
	}
	out.BudgetMicros, err = svc.Settings.DailyBudgetMicros(ctx)
	return out, err
}

// flights lists the leads whose sequences are running, most recently
// changed first, with each one's strip.
func flights(ctx context.Context, svc app.Services) ([]flightJSON, error) {
	rows, err := svc.DB.QueryContext(ctx, `SELECT l.id, l.name FROM enrollments e JOIN leads l ON l.id = e.lead_id
		WHERE e.status = 'active' ORDER BY e.updated_at DESC, e.id DESC LIMIT ?`, flightsShown)
	if err != nil {
		return nil, fmt.Errorf("listing sequences in flight: %w", err)
	}
	out := []flightJSON{}
	for rows.Next() {
		var f flightJSON
		if err := rows.Scan(&f.LeadID, &f.Name); err != nil {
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
		msgs, err := svc.Messages.ListByLead(ctx, out[i].LeadID)
		if err != nil {
			return nil, err
		}
		out[i].Steps = strip(msgs)
	}
	return out, nil
}

// strip places a lead's email steps and replies on days since its first
// step, up to stripDays.
func strip(msgs []message.Message) []markJSON {
	var start time.Time
	for _, m := range msgs {
		if t := messageTime(m); m.Direction == "out" && m.StepNo > 0 && (start.IsZero() || t.Before(start)) {
			start = t
		}
	}
	out := []markJSON{}
	if start.IsZero() {
		return out
	}
	for _, m := range msgs {
		kind := markKind(m)
		if kind == "" {
			continue
		}
		t := messageTime(m)
		label := fmt.Sprintf("Email %d %s %s", m.StepNo, kind, t.Format("2 Jan"))
		if kind == "reply" {
			label = "Reply " + t.Format("2 Jan")
		}
		day := min(max(int(t.Sub(start).Hours()/24), 0), stripDays)
		out = append(out, markJSON{Day: day, Kind: kind, Label: label})
	}
	slices.SortStableFunc(out, func(a, b markJSON) int { return a.Day - b.Day })
	return out
}

// markKind is how a message shows on the strip, or "" when it does not.
func markKind(m message.Message) string {
	switch {
	case m.Direction == "in":
		return "reply"
	case m.StepNo == 0:
		return ""
	case m.Status == "sent":
		return "sent"
	case m.Status == "cancelled" || m.Status == "rejected" || m.Status == "failed":
		return "cancelled"
	default:
		return "planned"
	}
}

// messageTime is when a message went out or arrived, or for one not sent
// yet, when it is planned to.
func messageTime(m message.Message) time.Time {
	switch {
	case !m.SentAt.IsZero():
		return m.SentAt
	case !m.ScheduledAt.IsZero():
		return m.ScheduledAt
	default:
		return m.CreatedAt
	}
}
