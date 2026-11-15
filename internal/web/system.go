package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// uptimeDays is how far back the System screen shows when the bot ran.
const uptimeDays = 14

// uptimeBarWidth is the width, in SVG units, of one day's bar.
const uptimeBarWidth = 250

type systemView struct {
	RunningSince string // empty before the first uptime span
	OldestQueued string // empty when no due job is waiting
	Counts       []jobCount
	Schedules    []scheduleRow
	Failures     []failureRow
	Days         []uptimeDay
	Gaps         []uptimeGap
}

type jobCount struct {
	Label string
	Value int
	Note  string
}

type scheduleRow struct{ Job, Every, LastRan, Next string }

type failureRow struct{ When, Job, Error string }

type uptimeDay struct {
	Label string
	Today bool
	Spans []uptimeBar
}

type uptimeBar struct{ X, W string }

type uptimeGap struct{ Period, Length string }

type span struct{ start, lastSeen time.Time }

func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	v, err := s.systemView(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "system", v)
}

func (s *Server) systemView(ctx context.Context) (systemView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return systemView{}, err
	}
	st, err := s.d.Jobs.Stats(ctx)
	if err != nil {
		return systemView{}, fmt.Errorf("reading job stats: %w", err)
	}
	first := dayStart(now).AddDate(0, 0, 1-uptimeDays)
	spans, err := s.listSpans(ctx, first)
	if err != nil {
		return systemView{}, err
	}

	v := systemView{Counts: jobCounts(st), Days: uptimeChart(spans, first, now), Gaps: uptimeGaps(spans, now)}
	if len(spans) > 0 {
		v.RunningSince = when(spans[len(spans)-1].start, now)
	}
	if st.OldestQueued > 0 {
		v.OldestQueued = duration(st.OldestQueued)
	}
	for _, sc := range st.Schedules {
		row := scheduleRow{Job: jobName(sc.Kind), Every: every(sc.Every), LastRan: "Never", Next: when(sc.NextRunAt, now)}
		if !sc.LastRunAt.IsZero() {
			row.LastRan = when(sc.LastRunAt, now)
		}
		v.Schedules = append(v.Schedules, row)
	}
	for _, f := range st.RecentFailures {
		v.Failures = append(v.Failures, failureRow{When: when(f.At, now), Job: jobName(f.Kind), Error: f.Error})
	}
	return v, nil
}

// jobCounts lists every job status of architecture §4 in queue order.
func jobCounts(st jobs.Stats) []jobCount {
	waiting := "nothing overdue"
	if st.OldestQueued > 0 {
		waiting = "oldest queued " + duration(st.OldestQueued) + " ago"
	}
	return []jobCount{
		{Label: "Waiting to run", Value: st.ByStatus["queued"], Note: waiting},
		{Label: "Running now", Value: st.ByStatus["running"]},
		{Label: "Finished", Value: st.ByStatus["done"], Note: "jobs done"},
		{Label: "Failed", Value: st.ByStatus["failed"]},
		{Label: "Given up", Value: st.ByStatus["dead"], Note: "every retry failed"},
	}
}

// listSpans returns the uptime spans that were still running at or after
// since, oldest first.
func (s *Server) listSpans(ctx context.Context, since time.Time) ([]span, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT started_at, last_seen_at FROM uptime_spans
		WHERE last_seen_at >= ? ORDER BY started_at`, store.Ms(since))
	if err != nil {
		return nil, fmt.Errorf("listing uptime spans: %w", err)
	}
	defer rows.Close()
	var spans []span
	for rows.Next() {
		var start, lastSeen int64
		if err := rows.Scan(&start, &lastSeen); err != nil {
			return nil, fmt.Errorf("listing uptime spans: %w", err)
		}
		spans = append(spans, span{start: store.FromMs(start), lastSeen: store.FromMs(lastSeen)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing uptime spans: %w", err)
	}
	return spans, nil
}

// uptimeChart draws one bar per day from first to today, with each span
// clipped to the day it covers.
func uptimeChart(spans []span, first, now time.Time) []uptimeDay {
	var days []uptimeDay
	for i := range uptimeDays {
		from, to := first.AddDate(0, 0, i), first.AddDate(0, 0, i+1)
		d := uptimeDay{Label: from.Format("Mon 2"), Today: sameDay(from, now)}
		if d.Today {
			d.Label = "Today"
		}
		length := to.Sub(from).Seconds() // 23 or 25 hours on a clock change
		for _, sp := range spans {
			a, b := sp.start, sp.lastSeen
			if a.Before(from) {
				a = from
			}
			if b.After(to) {
				b = to
			}
			if a.Before(b) {
				x, w := a.Sub(from).Seconds()/length, b.Sub(a).Seconds()/length
				d.Spans = append(d.Spans, uptimeBar{
					X: fmt.Sprintf("%.1f", x*uptimeBarWidth),
					W: fmt.Sprintf("%.1f", w*uptimeBarWidth),
				})
			}
		}
		days = append(days, d)
	}
	return days
}

// uptimeGaps lists the periods between consecutive spans when the bot was
// not running.
func uptimeGaps(spans []span, now time.Time) []uptimeGap {
	var gaps []uptimeGap
	for i := 1; i < len(spans); i++ {
		from, to := spans[i-1].lastSeen.In(now.Location()), spans[i].start.In(now.Location())
		if !from.Before(to) {
			continue
		}
		end := to.Format("15:04")
		if !sameDay(from, to) {
			end = to.Format("2 Jan 15:04")
		}
		gaps = append(gaps, uptimeGap{Period: from.Format("2 Jan 15:04") + " to " + end, Length: duration(to.Sub(from))})
	}
	return gaps
}

// duration is d for the owner, rounded down: "40 s", "12 min", "4 h 5 min",
// "3 days".
func duration(d time.Duration) string {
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

// every is a schedule's interval for the owner.
func every(d time.Duration) string {
	day := 24 * time.Hour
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

// jobName is the owner's name for a job kind of architecture §5.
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
	default:
		return kind
	}
}
