package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	uptimeDays     = 14
	uptimeBarWidth = 250
)

type systemResponse struct {
	RunningSince string        `json:"running_since"`
	OldestQueued string        `json:"oldest_queued"`
	Counts       []jobCount    `json:"counts"`
	Schedules    []scheduleRow `json:"schedules"`
	Failures     []failureRow  `json:"failures"`
	Days         []uptimeDay   `json:"days"`
	Gaps         []uptimeGap   `json:"gaps"`
}

type jobCount struct {
	Label string `json:"label"`
	Value int    `json:"value"`
	Note  string `json:"note"`
}

type scheduleRow struct {
	Job     string `json:"job"`
	Every   string `json:"every"`
	LastRan string `json:"last_ran"`
	Next    string `json:"next"`
}

type failureRow struct {
	When  string `json:"when"`
	Job   string `json:"job"`
	Error string `json:"error"`
}

type uptimeDay struct {
	Label string      `json:"label"`
	Today bool        `json:"today"`
	Spans []uptimeBar `json:"spans"`
}

type uptimeBar struct {
	X string `json:"x"`
	W string `json:"width"`
}

type uptimeGap struct {
	Period string `json:"period"`
	Length string `json:"length"`
}

type uptimeSpan struct {
	start    time.Time
	lastSeen time.Time
}

func (s *server) system(w http.ResponseWriter, r *http.Request, a *app.App, svc app.Services) {
	now, err := screenNow(r, svc)
	if err != nil {
		internalError(w, r, err)
		return
	}
	stats, err := svc.Jobs.Stats(r.Context())
	if err != nil {
		internalError(w, r, fmt.Errorf("reading job stats: %w", err))
		return
	}
	first := dayStart(now).AddDate(0, 0, 1-uptimeDays)
	spans, err := listUptimeSpans(r, svc, first)
	if err != nil {
		internalError(w, r, err)
		return
	}
	response := systemResponse{
		Counts: jobCounts(stats), Schedules: []scheduleRow{}, Failures: []failureRow{},
		Days: uptimeChart(spans, first, now), Gaps: uptimeGaps(spans, now),
	}
	if len(spans) > 0 {
		response.RunningSince = formatWhen(spans[len(spans)-1].start, now)
	}
	if stats.OldestQueued > 0 {
		response.OldestQueued = formatDuration(stats.OldestQueued)
	}
	for _, sc := range stats.Schedules {
		row := scheduleRow{Job: jobName(sc.Kind), Every: formatEvery(sc.Every),
			LastRan: "Never", Next: formatWhen(sc.NextRunAt, now)}
		if !sc.LastRunAt.IsZero() {
			row.LastRan = formatWhen(sc.LastRunAt, now)
		}
		response.Schedules = append(response.Schedules, row)
	}
	for _, failure := range stats.RecentFailures {
		response.Failures = append(response.Failures,
			failureRow{When: formatWhen(failure.At, now), Job: jobName(failure.Kind), Error: failure.Error})
	}
	writeJSON(w, http.StatusOK, response)
}

func listUptimeSpans(r *http.Request, svc app.Services, since time.Time) ([]uptimeSpan, error) {
	rows, err := svc.DB.QueryContext(r.Context(), `SELECT started_at, last_seen_at FROM uptime_spans
		WHERE last_seen_at >= ? ORDER BY started_at`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("listing uptime spans: %w", err)
	}
	defer rows.Close()
	var spans []uptimeSpan
	for rows.Next() {
		var start, lastSeen int64
		if err := rows.Scan(&start, &lastSeen); err != nil {
			return nil, fmt.Errorf("listing uptime spans: %w", err)
		}
		spans = append(spans, uptimeSpan{start: store.FromMs(start), lastSeen: store.FromMs(lastSeen)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing uptime spans: %w", err)
	}
	return spans, nil
}

func jobCounts(stats jobs.Stats) []jobCount {
	waiting := "nothing overdue"
	if stats.OldestQueued > 0 {
		waiting = "oldest queued " + formatDuration(stats.OldestQueued) + " ago"
	}
	return []jobCount{
		{Label: "Waiting to run", Value: stats.ByStatus["queued"], Note: waiting},
		{Label: "Running now", Value: stats.ByStatus["running"]},
		{Label: "Finished", Value: stats.ByStatus["done"], Note: "jobs done"},
		{Label: "Failed", Value: stats.ByStatus["failed"]},
		{Label: "Given up", Value: stats.ByStatus["dead"], Note: "every retry failed"},
	}
}

func uptimeChart(spans []uptimeSpan, first, now time.Time) []uptimeDay {
	days := make([]uptimeDay, 0, uptimeDays)
	for i := range uptimeDays {
		from, to := first.AddDate(0, 0, i), first.AddDate(0, 0, i+1)
		day := uptimeDay{Label: from.Format("Mon 2"), Today: sameDay(from, now), Spans: []uptimeBar{}}
		if day.Today {
			day.Label = "Today"
		}
		length := to.Sub(from).Seconds()
		for _, span := range spans {
			start, end := span.start, span.lastSeen
			if start.Before(from) {
				start = from
			}
			if end.After(to) {
				end = to
			}
			if start.Before(end) {
				x := start.Sub(from).Seconds() / length * uptimeBarWidth
				width := end.Sub(start).Seconds() / length * uptimeBarWidth
				day.Spans = append(day.Spans, uptimeBar{X: fmt.Sprintf("%.1f", x), W: fmt.Sprintf("%.1f", width)})
			}
		}
		days = append(days, day)
	}
	return days
}

func uptimeGaps(spans []uptimeSpan, now time.Time) []uptimeGap {
	gaps := make([]uptimeGap, 0)
	for i := 1; i < len(spans); i++ {
		from, to := spans[i-1].lastSeen.In(now.Location()), spans[i].start.In(now.Location())
		if !from.Before(to) {
			continue
		}
		end := to.Format("15:04")
		if !sameDay(from, to) {
			end = to.Format("2 Jan 15:04")
		}
		gaps = append(gaps, uptimeGap{
			Period: from.Format("2 Jan 15:04") + " to " + end,
			Length: formatDuration(to.Sub(from)),
		})
	}
	return gaps
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		if m := int(d.Minutes()) % 60; m > 0 {
			return fmt.Sprintf("%d h %d min", int(d.Hours()), m)
		}
		return fmt.Sprintf("%d h", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}

func formatEvery(d time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case d == time.Minute:
		return "Every minute"
	case d == time.Hour:
		return "Every hour"
	case d == day:
		return "Every day"
	case d%day == 0:
		return fmt.Sprintf("Every %d days", d/day)
	case d%time.Hour == 0:
		return fmt.Sprintf("Every %d hours", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("Every %d minutes", d/time.Minute)
	default:
		return "Every " + d.String()
	}
}

func formatWhen(t, now time.Time) string {
	t = t.In(now.Location())
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, 1)):
		return "Tomorrow " + t.Format("15:04")
	default:
		return t.Format("Mon 2 Jan 15:04")
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func jobName(kind string) string {
	switch kind {
	case "system.heartbeat":
		return "Heartbeat"
	case "campaign.source":
		return "Hunt for new leads"
	case "source.osm.fetch":
		return "Fetch businesses from the map"
	case "sitecheck.run":
		return "Check a site"
	case "lead.score":
		return "Score a lead"
	case "campaign.enroll":
		return "Enrol qualified leads"
	case "draft.sequence":
		return "Draft a sequence"
	case "sequence.tick":
		return "Send approved emails"
	case "message.send":
		return "Send an email"
	case "inbox.poll":
		return "Read the mailbox"
	case "inbox.classify":
		return "Sort a reply"
	case "inbox.followup":
		return `Follow up after "not now"`
	case "alerts.email":
		return "Email alerts to you"
	default:
		return kind
	}
}
