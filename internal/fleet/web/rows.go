package web

import (
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const (
	maxBots = 5
	// staleAfter is the age past which a bot's figures are shown grey: the
	// poller reads every 30 seconds, so this is four missed reads.
	staleAfter = 2 * time.Minute
	dash       = "–"
)

// botRow is one bot as every fleet screen shows it.
type botRow struct {
	Slot                      int
	Name, Goal, Brief         string
	Href, Dashboard, Strategy string
	Container                 string
	EnvSlot                   int
	State, StateClass         string // "Running", "Planning", "Paused", "Stopped", "Not answering", "Starting"
	Problem                   string // "is stopped" or "is not answering"; empty when it answers
	Up, Paused                bool   // the container runs; the bot's sending is paused
	Figures                   bool   // there are figures to show: it is up and was heard
	Stale                     bool
	LastHeard, StartedAt      string
	Needs                     int
	Short                     bool
	Sum                       fleetclient.Summary
	F                         figures
	Res                       *fleet.Sample // nil unless up and measured
	CPU, Mem, MemNote         string        // from Res (+ exclusive env), or a dash
	SocialTop, SocialSub      string
	BudgetMicros              int64
	// HasModel and HasSender are the connections its last summary named.
	HasModel, HasSender bool
	// Finish is where "Finish setting up" leads: the first run's step for the
	// connection it lacks. Empty once both are made, or before it is heard from.
	Finish string
}

// figures are a row's numbers, formatted as the screens show them.
type figures struct {
	Sent, Cap, SentPct           int
	Posts                        int
	Comments, Connects, Messages int
	Ready, CapTomorrow, Replies  int
	Cost, Budget                 string
	CostPct                      int
	Tokens, TokensIn, TokensOut  string
}

func rowOf(sl fleetapp.Slot, now time.Time) botRow {
	b := sl.Bot
	r := botRow{
		Slot: b.Slot, Name: b.Name, Goal: goalLabel(b.Goal), Brief: b.Brief,
		Href: fmt.Sprintf("/bots/%d", b.Slot), Dashboard: fmt.Sprintf("http://127.0.0.1:%d/", b.Port),
		Strategy:  fmt.Sprintf("http://127.0.0.1:%d/strategy", b.Port),
		Container: b.Container, EnvSlot: b.EnvSlot, Up: sl.ContainerState == "running", BudgetMicros: b.BudgetMicros, StartedAt: "—",
		CPU: dash, Mem: dash,
	}
	switch {
	case !r.Up:
		r.State, r.StateClass, r.Problem = "Stopped", "neg", "is stopped"
	case sl.Unreachable:
		r.State, r.StateClass, r.Problem = "Not answering", "neg", "is not answering"
	case sl.Summary == nil:
		r.State = "Starting"
	case sl.Summary.State == "paused":
		r.State, r.Paused = "Paused", true
	case !sl.Summary.Strategy.Approved:
		r.State, r.StateClass = "Planning", "data"
	default:
		r.State, r.StateClass = "Running", "pos"
	}
	if sl.Summary != nil {
		r.HasModel, r.HasSender = sl.Summary.Setup.Model, sl.Summary.Setup.Sender
		r.Finish = finishHref(b.Slot, r.HasModel, r.HasSender)
	}
	if r.Problem != "" || sl.Summary == nil {
		return r
	}
	s := *sl.Summary
	r.Figures, r.Sum, r.Res = true, s, sl.Resources
	if r.Res != nil {
		r.CPU, r.Mem = cpu(r.Res.CPUMilli), mb(r.Res.MemBytes)
	}
	r.Stale = sl.SummaryAge > staleAfter
	r.LastHeard = clockTime(now.Add(-sl.SummaryAge), now)
	if !s.StartedAt.IsZero() {
		r.StartedAt = clockTime(s.StartedAt, now)
	}
	r.Needs = s.NeedsYou.Approvals + s.NeedsYou.Replies + s.NeedsYou.UnresolvedSends + s.NeedsYou.Alerts + s.NeedsYou.Posts
	if s.Strategy.Waiting > 0 {
		r.Needs++
	}
	r.Short = s.LeadSupply.QualifiedWaiting < s.LeadSupply.CapacityTomorrow
	r.F = figures{
		Sent: s.Today.EmailsSent, Cap: s.Today.EmailCapacity, SentPct: percent(int64(s.Today.EmailsSent), int64(s.Today.EmailCapacity)),
		Posts:    s.Today.Posts,
		Comments: s.SocialToday.Comments, Connects: s.SocialToday.Connects, Messages: s.SocialToday.Messages,
		Ready: s.LeadSupply.QualifiedWaiting, CapTomorrow: s.LeadSupply.CapacityTomorrow, Replies: s.Today.Replies,
		Cost: money(s.CostTodayMicros), Budget: money(s.BudgetMicros), CostPct: percent(s.CostTodayMicros, s.BudgetMicros),
		Tokens:   tokens(s.TokensToday.In + s.TokensToday.Out),
		TokensIn: tokens(s.TokensToday.In), TokensOut: tokens(s.TokensToday.Out),
	}
	r.SocialTop, r.SocialSub = formatSocialCell(r.F.Posts, r.F.Comments, r.F.Connects, r.F.Messages, false)
	return r
}

// formatSocialCell formats posts and browser social actions for a two-line
// table cell, matching design/out/fleet.html.
func formatSocialCell(posts, comments, connects, messages int, readOnly bool) (top, sub string) {
	var parts []string
	if posts > 0 {
		parts = append(parts, plural(posts, "post", "posts"))
	}
	if comments > 0 {
		parts = append(parts, plural(comments, "comment", "comments"))
	}
	if connects > 0 {
		parts = append(parts, plural(connects, "req", "reqs"))
	}
	if messages > 0 {
		parts = append(parts, plural(messages, "msg", "msgs"))
	}
	if len(parts) == 0 {
		if readOnly {
			return "", "Reading only"
		}
		return "", ""
	}
	return parts[0], strings.Join(parts[1:], ", ")
}

// formatSocialLine formats posts and browser social actions in plain words for
// a KPI note line.
func formatSocialLine(posts, comments, connects, messages int) string {
	var parts []string
	if posts > 0 {
		parts = append(parts, plural(posts, "post", "posts"))
	}
	if comments > 0 {
		parts = append(parts, plural(comments, "comment", "comments"))
	}
	if connects > 0 {
		parts = append(parts, plural(connects, "request", "requests"))
	}
	if messages > 0 {
		parts = append(parts, plural(messages, "message", "messages"))
	}
	return strings.Join(parts, ", ")
}

func goalLabel(g fleetclient.Goal) string {
	switch g {
	case "book_calls":
		return "Book calls"
	case "get_signups":
		return "Get signups"
	case "grow_audience":
		return "Grow audience"
	}
	return string(g)
}

// percent is a of b for a progress track, at most 100.
func percent(a, b int64) int {
	if b <= 0 {
		return 0
	}
	return int(min(a*100/b, 100))
}

// money is millionths of a dollar as dollars and cents, rounded to the cent.
func money(micros int64) string {
	cents := (micros + 5_000) / 10_000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

// tokens is a token count as the design writes it: 412k, 1.23M.
func tokens(n int64) string {
	switch {
	case n < 1_000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", (n+500)/1_000)
	default:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	}
}

// cpu is tenths of a percent as a percentage.
func cpu(milli int) string { return fmt.Sprintf("%.1f%%", float64(milli)/10) }

// mb is bytes in whole mebibytes, written MB as on the design.
func mb(bytes int64) string { return fmt.Sprintf("%d MB", (bytes+1<<19)>>20) }

// clockTime is t in now's timezone: the time alone today, else with its date.
func clockTime(t, now time.Time) string {
	t = t.In(now.Location())
	if y, m, d := t.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return t.Format("15:04")
	}
	return t.Format("2 Jan 15:04")
}

// plural is n with the singular or plural noun.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
