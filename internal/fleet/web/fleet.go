package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

// fleetContainer is the fleet service's own container (architecture-fleet §3).
const fleetContainer = "fleet"

// needsOnFleet is how many "Needs you" items the Fleet screen lists; the
// rest are on /needs-you.
const needsOnFleet = 5

type fleetView struct {
	Finding               finding
	Updated               string
	AnyRunning, AnyPaused bool
	Strip                 []kpi
	BotCount              int
	TableRows             []fleetTableRow
	FreeText              string // empty when every place is taken
	Needs                 []needItem
	AllNeeds              int
	MemChart              lineChart
	StackNow              string
	Containers            []containerRow
	Total                 containerRow
}

// fleetTableRow is either a bot row or a shared browser environment row shown
// once below the bots that share it (PRD-v2 §13.2).
type fleetTableRow struct {
	IsSharedEnv bool
	Bot         botRow
	Shared      sharedEnvRow
}

type sharedEnvRow struct {
	Slot                 int
	Name, Href           string
	BotsLabel            string
	SocialTop, SocialSub string
	CPU, Mem             string
}

// finding is a screen's one sentence under its title: the bold part first.
type finding struct{ Bold, Rest string }

type kpi struct {
	Lead, Money        bool
	Label, Value, Note string
	Small              string // after the value, such as "of 75"
}

// containerRow is one line of the Containers table, or its total.
type containerRow struct {
	Name, Href, Badge, Runs   string
	CPU, Mem, Rx, Tx, UpSince string
}

func (s *server) fleetPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(p.rows) == 0 {
		http.Redirect(w, r, "/welcome", http.StatusSeeOther)
		return
	}
	v := fleetView{
		Finding:  findingOf(p.rows, p.envs),
		Updated:  p.now.Format("15:04"),
		BotCount: len(p.rows),
		Strip:    stripOf(p.rows, p.envs),
	}
	if free := maxBots - len(p.rows); free > 0 {
		v.FreeText = plural(free, "place is free.", "places are free.")
	}
	for _, row := range p.rows {
		v.AnyRunning = v.AnyRunning || row.State == "Running"
		v.AnyPaused = v.AnyPaused || row.Paused
	}
	needs := needsOf(p.rows, p.envs, p.now)
	v.AllNeeds = len(needs)
	v.Needs = needs[:min(len(needs), needsOnFleet)]
	envLatest, err := s.fillResources(r.Context(), &v, p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.TableRows = buildFleetTableRows(p.rows, p.envs, envLatest)
	s.render(w, r, p, "fleet", "fleet", v)
}

// buildFleetTableRows attributes each bot's exclusive environment into its own
// row and places each shared environment once after the last bot that uses it.
func buildFleetTableRows(rows []botRow, envs []fleetapp.EnvironmentState, envLatest map[int]*fleet.Sample) []fleetTableRow {
	envBySlot := map[int]fleetapp.EnvironmentState{}
	lastBotForEnv := map[int]int{}
	for _, e := range envs {
		envBySlot[e.Slot] = e
	}
	for _, r := range rows {
		if e, ok := envBySlot[r.EnvSlot]; ok && len(e.Bots) > 1 {
			lastBotForEnv[e.Slot] = r.Slot
		}
	}
	var out []fleetTableRow
	for _, r := range rows {
		if e, ok := envBySlot[r.EnvSlot]; ok && r.Figures {
			if r.SocialTop == "" && r.SocialSub == "" && envReadOnly(e) {
				r.SocialSub = "Reading only"
			}
			if len(e.Bots) > 1 {
				if r.Res != nil {
					r.MemNote = "+ shared"
				}
			} else if sample := envLatest[e.Slot]; sample != nil && r.Res != nil {
				r.CPU = cpu(r.Res.CPUMilli + sample.CPUMilli)
				r.Mem = mb(r.Res.MemBytes + sample.MemBytes)
				r.MemNote = fmt.Sprintf("%d + %d MB", (r.Res.MemBytes+1<<19)>>20, (sample.MemBytes+1<<19)>>20)
			}
		}
		out = append(out, fleetTableRow{Bot: r})
		if e, ok := envBySlot[r.EnvSlot]; ok && len(e.Bots) > 1 && lastBotForEnv[e.Slot] == r.Slot {
			out = append(out, fleetTableRow{IsSharedEnv: true, Shared: sharedRowOf(e, rows, envLatest[e.Slot])})
		}
	}
	return out
}

func sharedRowOf(e fleetapp.EnvironmentState, rows []botRow, sample *fleet.Sample) sharedEnvRow {
	comments, connects, messages, _ := envSocialTotals(e, rows)
	top, sub := formatSocialCell(0, comments, connects, messages, false)
	sr := sharedEnvRow{
		Slot:      e.Slot,
		Name:      e.Name,
		Href:      fmt.Sprintf("/environments/%d", e.Slot),
		BotsLabel: botSlotsLabel(e.Bots) + " · counted once",
		SocialTop: top,
		SocialSub: sub,
		CPU:       dash,
		Mem:       dash,
	}
	if sample != nil && e.Container == "running" {
		sr.CPU, sr.Mem = cpu(sample.CPUMilli), mb(sample.MemBytes)
	}
	return sr
}

// findingOf is the fleet's one finding, by priority: a stopped bot, a stopped
// account in a used environment, a bot short of leads, otherwise the count
// waiting on the owner.
func findingOf(rows []botRow, envs []fleetapp.EnvironmentState) finding {
	var down []string
	for _, r := range rows {
		if r.Problem != "" {
			down = append(down, r.Name)
		}
	}
	switch {
	case len(down) == 1:
		for _, r := range rows {
			if r.Problem != "" {
				return finding{Bold: r.Name + " " + r.Problem + ".", Rest: "Open it to start it again."}
			}
		}
	case len(down) > 1:
		return finding{Bold: fmt.Sprintf("%d bots are stopped or not answering.", len(down)), Rest: strings.Join(down, ", ") + "."}
	}
	for _, e := range envs {
		if len(e.Bots) == 0 {
			continue
		}
		for _, acc := range e.Accounts {
			if acc.State == "stopped" {
				return finding{
					Bold: fmt.Sprintf("%s is stopped on %s.", networkLabel(acc.Network), e.Name),
					Rest: "Open it to sign in again.",
				}
			}
		}
	}
	for _, r := range rows {
		if r.Figures && r.Short {
			return finding{Bold: r.Name + " is short of leads.",
				Rest: fmt.Sprintf("It has %d ready and room to send %d tomorrow.", r.F.Ready, r.F.CapTomorrow)}
		}
	}
	needs, waiting := 0, 0
	for _, r := range rows {
		needs += r.Needs
		if r.Needs > 0 {
			waiting++
		}
	}
	if needs == 0 {
		return finding{Bold: "Nothing is waiting on you."}
	}
	return finding{Bold: fmt.Sprintf("%s waiting on you across %s.",
		plural(needs, "item is", "items are"), plural(waiting, "bot", "bots"))}
}

// stripOf is the five-figure strip, summed from the rows that show figures.
func stripOf(rows []botRow, envs []fleetapp.EnvironmentState) []kpi {
	var shown, waiting, sending, needs, sent, capacity, posts, comments, connects, messages, replies, positive int
	var cost, budget, in, out int64
	for _, r := range rows {
		if !r.Figures {
			continue
		}
		s := r.Sum
		shown++
		needs += r.Needs
		sent, capacity, posts = sent+s.Today.EmailsSent, capacity+s.Today.EmailCapacity, posts+s.Today.Posts
		comments, connects, messages = comments+s.SocialToday.Comments, connects+s.SocialToday.Connects, messages+s.SocialToday.Messages
		replies, positive = replies+s.Today.Replies, positive+s.Today.Positive
		cost, budget = cost+s.CostTodayMicros, budget+s.BudgetMicros
		in, out = in+s.TokensToday.In, out+s.TokensToday.Out
		if r.Needs > 0 {
			waiting++
		}
		if s.Today.EmailCapacity > 0 {
			sending++
		}
	}
	stoppedAcc := stoppedUsedAccounts(envs)
	if shown == 0 {
		return []kpi{{Lead: true, Label: "Waiting on you", Value: dash, Note: "no bot is reporting"},
			{Label: "Emails sent today", Value: dash}, {Label: "Replies today", Value: dash},
			{Money: true, Label: "Model spend today", Value: dash}, {Label: "Tokens today", Value: dash}}
	}
	waitingNote := "across " + plural(waiting, "bot", "bots")
	if stoppedAcc > 0 {
		if waiting > 0 {
			waitingNote += " and " + plural(stoppedAcc, "stopped account", "stopped accounts")
		} else {
			waitingNote = plural(stoppedAcc, "stopped account", "stopped accounts")
		}
	}
	workNote := plural(sending, "bot", "bots") + " sending · " + plural(posts, "post", "posts") + " today"
	if comments+connects+messages > 0 {
		workNote = formatSocialLine(posts, comments, connects, messages)
	}
	return []kpi{
		{Lead: true, Label: "Waiting on you", Value: fmt.Sprint(needs + stoppedAcc), Note: waitingNote},
		{Label: "Emails sent today", Value: fmt.Sprint(sent), Small: fmt.Sprintf("of %d", capacity), Note: workNote},
		{Label: "Replies today", Value: fmt.Sprint(replies), Note: fmt.Sprintf("%d positive", positive)},
		{Money: true, Label: "Model spend today", Value: money(cost), Small: "of " + money(budget), Note: "all budgets together"},
		{Label: "Tokens today", Value: tokens(in + out), Note: tokens(in) + " in, " + tokens(out) + " out"},
	}
}

// fillResources draws the stack's memory over 24 hours and the Containers
// table: the fleet's own container, each bot, and each active environment once.
func (s *server) fillResources(ctx context.Context, v *fleetView, p page) (map[int]*fleet.Sample, error) {
	midnight := time.Date(p.now.Year(), p.now.Month(), p.now.Day(), 0, 0, 0, 0, p.now.Location())
	var mems [][]float64
	var total struct{ cpu, mem, rx, tx int64 }
	add := func(row containerRow, samples []fleet.Sample, latest *fleet.Sample) {
		mems = append(mems, series(samples, dayWindow(), p.now, memOf))
		if latest != nil {
			row.CPU, row.Mem = cpu(latest.CPUMilli), mb(latest.MemBytes)
			total.cpu, total.mem = total.cpu+int64(latest.CPUMilli), total.mem+latest.MemBytes
			rx, tx := networkSince(samples, midnight)
			row.Rx, row.Tx = mb(rx), mb(tx)
			total.rx, total.tx = total.rx+rx, total.tx+tx
		}
		v.Containers = append(v.Containers, row)
	}

	samples, err := s.app.Samples(ctx, fleetContainer, dayWindow().since(p.now))
	if err != nil {
		return nil, err
	}
	var latest *fleet.Sample
	if len(samples) > 0 {
		latest = &samples[len(samples)-1]
	}
	add(containerRow{Name: "Fleet service", Runs: "Main screen, shared lists and browser turns",
		CPU: dash, Mem: dash, Rx: dash, Tx: dash, UpSince: "—"}, samples, latest)
	for _, r := range p.rows {
		samples, err := s.app.Samples(ctx, r.Container, dayWindow().since(p.now))
		if err != nil {
			return nil, err
		}
		add(containerRow{Name: r.Name, Runs: fmt.Sprintf("Bot %d", r.Slot),
			CPU: dash, Mem: dash, Rx: dash, Tx: dash, UpSince: r.StartedAt}, samples, r.Res)
	}
	envLatest := map[int]*fleet.Sample{}
	for _, e := range p.envs {
		samples, err := s.app.Samples(ctx, e.Environment.Container, dayWindow().since(p.now))
		if err != nil {
			return nil, err
		}
		row, envSample := envContainerRow(e, p.rows, samples)
		if envSample != nil {
			envLatest[e.Slot] = envSample
		}
		if e.Container == "running" {
			add(row, samples, envSample)
		} else {
			v.Containers = append(v.Containers, row)
		}
	}
	v.Total = containerRow{Name: "Whole stack", CPU: cpu(int(total.cpu)), Mem: mb(total.mem), Rx: mb(total.rx), Tx: mb(total.tx)}
	v.StackNow = fmt.Sprintf("%s now, %s CPU", v.Total.Mem, v.Total.CPU)
	v.MemChart = drawLine("Memory used by all containers over 24 hours", sum(mems, dayWindow().Buckets), dayWindow(), p.now, memUnit)
	return envLatest, nil
}

func envContainerRow(e fleetapp.EnvironmentState, rows []botRow, samples []fleet.Sample) (containerRow, *fleet.Sample) {
	var envSample *fleet.Sample
	if e.Container == "running" && len(samples) > 0 {
		sm := samples[len(samples)-1]
		envSample = &sm
	}
	badge := ""
	if e.Container != "running" {
		badge = "Stopped"
	} else if len(e.Bots) > 1 {
		badge = "Shared"
	}
	runs := "Browser environment · Not used by a bot"
	if len(e.Bots) > 0 {
		runs = "Browser environment · " + botNamesOf(e.Bots, rows)
	}
	return containerRow{
		Name: e.Name, Href: fmt.Sprintf("/environments/%d", e.Slot), Badge: badge, Runs: runs,
		CPU: dash, Mem: dash, Rx: dash, Tx: dash, UpSince: "—",
	}, envSample
}

// networkSince is what a container received and sent since since. Docker's
// counters run from the container's start, so a restart since then counts
// from zero.
func networkSince(samples []fleet.Sample, since time.Time) (rx, tx int64) {
	var first *fleet.Sample
	for i := range samples {
		if !samples[i].At.Before(since) {
			first = &samples[i]
			break
		}
	}
	if first == nil {
		return 0, 0
	}
	last := samples[len(samples)-1]
	rx, tx = last.RxBytes-first.RxBytes, last.TxBytes-first.TxBytes
	if rx < 0 || tx < 0 {
		rx, tx = last.RxBytes, last.TxBytes
	}
	return rx, tx
}
