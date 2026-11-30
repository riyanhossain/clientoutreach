package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

type botView struct {
	Row       botRow
	Finding   finding
	Strip     []kpi
	Mailbox   mailboxRow
	Budget    string
	LastError string
	NetToday  string
}

// mailboxRow is the bot's single email channel, until the sending pool exists.
type mailboxRow struct{ State, StateClass, Sent string }

func (s *server) botPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	slot, _ := strconv.Atoi(r.PathValue("slot"))
	i := -1
	for j, row := range p.rows {
		if row.Slot == slot {
			i = j
		}
	}
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	row := p.rows[i]
	v := botView{Row: row, Finding: botFinding(row), Strip: botStrip(row), Mailbox: mailboxOf(row),
		Budget: money(row.BudgetMicros), NetToday: dash}
	if row.Figures && row.Sum.LastError != nil {
		v.LastError = fmt.Sprintf("%s: %s", clockTime(row.Sum.LastError.At, p.now), row.Sum.LastError.Text)
	}
	if row.Res != nil {
		midnight := time.Date(p.now.Year(), p.now.Month(), p.now.Day(), 0, 0, 0, 0, p.now.Location())
		samples, err := s.app.Samples(r.Context(), row.Container, midnight)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		rx, tx := networkSince(samples, midnight)
		v.NetToday = fmt.Sprintf("%s in, %s out", mb(rx), mb(tx))
	}
	s.render(w, r, p, row.Href, "bot", v)
}

func botFinding(r botRow) finding {
	f := finding{Bold: r.State + "."}
	switch {
	case r.State == "Running":
		f.Bold = "Running since " + r.StartedAt + "."
	case r.Problem != "":
		f.Bold = "It " + r.Problem + "."
	}
	if !r.Figures {
		return f
	}
	if r.State == "Planning" {
		f.Rest = "No approved strategy yet; nothing runs until you approve one."
	} else {
		f.Rest = fmt.Sprintf("%d leads are ready and %d emails can go tomorrow", r.F.Ready, r.F.CapTomorrow)
		if r.Short {
			f.Rest += ", so it will run short."
		} else {
			f.Rest += "."
		}
	}
	if r.Stale {
		f.Rest += " Last heard " + r.LastHeard + "."
	}
	return f
}

func botStrip(r botRow) []kpi {
	if !r.Figures {
		return []kpi{{Lead: true, Label: "Needs you", Value: dash}, {Label: "Emails sent today", Value: dash},
			{Label: "Posts today", Value: dash}, {Money: true, Label: "Cost today", Value: dash},
			{Label: "CPU and memory", Value: dash}}
	}
	n := r.Sum.NeedsYou
	usage := kpi{Label: "CPU and memory", Value: dash, Note: "its own container"}
	if r.Res != nil {
		usage.Value, usage.Small = cpu(r.Res.CPUMilli), mb(r.Res.MemBytes)
	}
	needsNote := plural(n.Approvals, "sequence", "sequences") + " to approve"
	switch {
	case n.Approvals > 0 && n.Posts > 0:
		needsNote = plural(n.Approvals, "sequence", "sequences") + ", " + plural(n.Posts, "post", "posts") + " to approve"
	case n.Approvals == 0 && n.Posts > 0:
		needsNote = plural(n.Posts, "post", "posts") + " to approve"
	case n.Approvals == 0 && r.Sum.Strategy.Waiting > 0:
		needsNote = "strategy to approve"
	}
	postsNote := "handed over today"
	if n.Posts > 0 {
		postsNote = plural(n.Posts, "post", "posts") + " to approve"
	}
	return []kpi{
		{Lead: true, Label: "Needs you", Value: fmt.Sprint(r.Needs), Note: needsNote},
		{Label: "Emails sent today", Value: fmt.Sprint(r.F.Sent), Small: fmt.Sprintf("of %d", r.F.Cap), Note: "from its email channel"},
		{Label: "Posts today", Value: fmt.Sprint(r.F.Posts), Note: postsNote},
		{Money: true, Label: "Cost today", Value: r.F.Cost, Small: "of " + r.F.Budget,
			Note: r.F.TokensIn + " tokens in, " + r.F.TokensOut + " out"},
		usage,
	}
}

func mailboxOf(r botRow) mailboxRow {
	if !r.Figures {
		return mailboxRow{State: dash, Sent: dash}
	}
	m := mailboxRow{Sent: fmt.Sprintf("%d of %d", r.F.Sent, r.F.Cap)}
	switch sn := r.Sum.Senders; {
	case sn.Paused > 0:
		m.State, m.StateClass = "Paused", "neg"
	case sn.Ramping > 0:
		m.State = "Ramping"
	case sn.Healthy > 0:
		m.State, m.StateClass = "Healthy", "pos"
	default:
		m.State = "Not connected"
	}
	return m
}
