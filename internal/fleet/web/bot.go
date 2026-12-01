package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

type botView struct {
	Row       botRow
	Finding   finding
	Strip     []kpi
	Mailbox   mailboxRow
	Budget    string
	LastError string
	Resources botResources
	Browser   botBrowser
}

type botResources struct {
	SharedNote string
	BotCPU     string
	BotMem     string
	BotNet     string
	HasEnv     bool
	EnvName    string
	EnvHref    string
	EnvShared  bool
	EnvSub     string
	EnvCPU     string
	EnvMem     string
	EnvNet     string
	TotalCPU   string
	TotalMem   string
}

type botBrowser struct {
	Options  []browserOption
	HasEnv   bool
	EnvName  string
	EnvHref  string
	Accounts []envAccountSummary
}

type browserOption struct {
	Value    string
	Title    string
	Note     string
	Selected bool
	Disabled bool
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
	i := slices.IndexFunc(p.rows, func(row botRow) bool { return row.Slot == slot })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	row := p.rows[i]
	midnight := time.Date(p.now.Year(), p.now.Month(), p.now.Day(), 0, 0, 0, 0, p.now.Location())
	botNet := dash
	if row.Res != nil {
		samples, err := s.app.Samples(r.Context(), row.Container, midnight)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		rx, tx := networkSince(samples, midnight)
		botNet = fmt.Sprintf("%s in, %s out", mb(rx), mb(tx))
	}
	var env *fleetapp.EnvironmentState
	var envSample *fleet.Sample
	envNet := dash
	if e, ok := findEnv(p.envs, row.EnvSlot); ok {
		env = &e
		var rx, tx int64
		envSample, rx, tx, err = s.envResources(r.Context(), e, midnight)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if envSample != nil {
			envNet = fmt.Sprintf("%s in, %s out", mb(rx), mb(tx))
		}
	}

	v := botView{
		Row:       row,
		Finding:   botFinding(row),
		Strip:     botStrip(row, env, envSample),
		Mailbox:   mailboxOf(row),
		Budget:    money(row.BudgetMicros),
		Resources: botResourcesOf(row, botNet, env, envSample, envNet, p.rows),
		Browser:   botBrowserOf(row, env, p.envs, p.rows),
	}
	if row.Figures && row.Sum.LastError != nil {
		v.LastError = fmt.Sprintf("%s: %s", clockTime(row.Sum.LastError.At, p.now), row.Sum.LastError.Text)
	}
	s.render(w, r, p, row.Href, "bot", v)
}

func (s *server) useEnvironment(w http.ResponseWriter, r *http.Request) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > maxBots {
		http.NotFound(w, r)
		return
	}
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	i := slices.IndexFunc(p.rows, func(row botRow) bool { return row.Slot == slot })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	bot := p.rows[i]
	choice := strings.TrimSpace(r.PostFormValue("environment"))
	switch choice {
	case "none", "0":
		s.done(w, r, "env-none", slot, s.app.UseEnvironment(r.Context(), slot, 0))
	case "own":
		if e, ok := findEnv(p.envs, bot.EnvSlot); ok && len(e.Bots) == 1 && e.Bots[0] == slot {
			s.done(w, r, "env-own", slot, nil)
			return
		}
		name := uniqueEnvName(bot.Name, slot, p.envs)
		env, err := s.app.CreateEnvironment(r.Context(), name)
		if err != nil && env.Slot == 0 {
			s.done(w, r, "env-own", slot, err)
			return
		}
		if useErr := s.app.UseEnvironment(r.Context(), slot, env.Slot); useErr != nil {
			s.done(w, r, "env-own", slot, useErr)
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "starting bot's own browser", "slot", slot, "env", env.Slot, "err", err)
			s.done(w, r, "env-start", slot, err)
			return
		}
		s.done(w, r, "env-own", slot, nil)
	default:
		envSlot, err := strconv.Atoi(choice)
		if err != nil || envSlot < 1 || envSlot > maxEnvironments {
			http.Error(w, "Choose a valid browser option.", http.StatusBadRequest)
			return
		}
		s.done(w, r, "env-shared", slot, s.app.UseEnvironment(r.Context(), slot, envSlot))
	}
}

func uniqueEnvName(botName string, slot int, envs []fleetapp.EnvironmentState) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(envs, func(e fleetapp.EnvironmentState) bool { return e.Name == name })
	}
	if !taken(botName) {
		return botName
	}
	if cand := botName + " browser"; !taken(cand) {
		return cand
	}
	return fmt.Sprintf("%s (%d)", botName, slot)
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

func botStrip(r botRow, env *fleetapp.EnvironmentState, envSample *fleet.Sample) []kpi {
	if !r.Figures {
		return []kpi{
			{Lead: true, Label: "Needs you", Value: dash},
			{Label: "Today's work", Value: dash},
			{Money: true, Label: "Cost today", Value: dash},
			{Label: "CPU and memory", Value: dash},
		}
	}
	n := r.Sum.NeedsYou
	needsNote := plural(n.Approvals, "sequence", "sequences") + " to approve"
	switch {
	case n.Approvals > 0 && n.Posts > 0:
		needsNote = plural(n.Approvals, "sequence", "sequences") + ", " + plural(n.Posts, "post", "posts") + " to approve"
	case n.Approvals == 0 && n.Posts > 0:
		needsNote = plural(n.Posts, "post", "posts") + " to approve"
	case n.Approvals == 0 && r.Sum.Strategy.Waiting > 0:
		needsNote = "strategy to approve"
	}
	workNote := formatSocialLine(r.F.Posts, r.F.Comments, r.F.Connects, r.F.Messages)
	if workNote == "" {
		workNote = "from its email channel"
	}
	usage := botUsageKPI(r, env, envSample)
	return []kpi{
		{Lead: true, Label: "Needs you", Value: fmt.Sprint(r.Needs), Note: needsNote},
		{Label: "Today's work", Value: fmt.Sprint(r.F.Sent), Small: fmt.Sprintf("of %d emails", r.F.Cap), Note: workNote},
		{Money: true, Label: "Cost today", Value: r.F.Cost, Small: "of " + r.F.Budget,
			Note: r.F.TokensIn + " tokens in, " + r.F.TokensOut + " out"},
		usage,
	}
}

func botUsageKPI(r botRow, env *fleetapp.EnvironmentState, envSample *fleet.Sample) kpi {
	usage := kpi{Label: "CPU and memory", Value: dash, Note: "its own container"}
	if r.Res == nil {
		return usage
	}
	if env != nil && envSample != nil {
		usage.Value = cpu(r.Res.CPUMilli + envSample.CPUMilli)
		usage.Small = mb(r.Res.MemBytes + envSample.MemBytes)
		kind := "browser"
		if len(env.Bots) > 1 {
			kind = "shared browser"
		}
		usage.Note = fmt.Sprintf("%s bot + %s %s", mb(r.Res.MemBytes), mb(envSample.MemBytes), kind)
		return usage
	}
	usage.Value, usage.Small = cpu(r.Res.CPUMilli), mb(r.Res.MemBytes)
	if env != nil {
		if env.Container != "running" {
			usage.Note = "its own container · browser stopped"
		} else {
			usage.Note = "its own container · browser reading pending"
		}
	}
	return usage
}

func botResourcesOf(r botRow, botNet string, env *fleetapp.EnvironmentState, envSample *fleet.Sample, envNet string, rows []botRow) botResources {
	res := botResources{
		BotCPU: r.CPU, BotMem: r.Mem, BotNet: botNet,
		TotalCPU: r.CPU, TotalMem: r.Mem,
	}
	if env == nil {
		return res
	}
	res.HasEnv = true
	res.EnvName = env.Name
	res.EnvHref = fmt.Sprintf("/environments/%d", env.Slot)
	res.EnvShared = len(env.Bots) > 1
	res.EnvCPU, res.EnvMem, res.EnvNet = dash, dash, envNet
	if res.EnvShared {
		res.SharedNote = "Shared browser counted once on Fleet"
		others := make([]int, 0, len(env.Bots))
		for _, sl := range env.Bots {
			if sl != r.Slot {
				others = append(others, sl)
			}
		}
		res.EnvSub = "Shared with " + botNamesOf(others, rows)
	} else {
		res.EnvSub = "Dedicated to this bot"
	}
	if envSample != nil {
		res.EnvCPU, res.EnvMem = cpu(envSample.CPUMilli), mb(envSample.MemBytes)
		if r.Res != nil {
			res.TotalCPU = cpu(r.Res.CPUMilli + envSample.CPUMilli)
			res.TotalMem = mb(r.Res.MemBytes + envSample.MemBytes)
		}
	} else if env.Container != "running" {
		res.EnvMem = "0 MB"
	}
	return res
}

func botBrowserOf(r botRow, cur *fleetapp.EnvironmentState, envs []fleetapp.EnvironmentState, rows []botRow) botBrowser {
	b := botBrowser{}
	ownExclusive := cur != nil && len(cur.Bots) == 1 && cur.Bots[0] == r.Slot
	ownOpt := browserOption{
		Value:    "own",
		Title:    "Its own",
		Note:     fmt.Sprintf("Creates a separate browser named after %s, with its own sign-ins and daily caps.", r.Name),
		Selected: ownExclusive,
		Disabled: !ownExclusive && len(envs) >= maxEnvironments,
	}
	if ownExclusive {
		ownOpt.Title = fmt.Sprintf("Its own (%s)", cur.Name)
		ownOpt.Note = "Dedicated browser for this bot, with its own sign-ins and daily caps."
	} else if ownOpt.Disabled {
		ownOpt.Note = "All 5 browser places are in use. Share an existing browser or archive an unused one."
	}
	b.Options = append(b.Options, ownOpt)

	for _, e := range envs {
		if ownExclusive && e.Slot == cur.Slot {
			continue
		}
		b.Options = append(b.Options, envBrowserOption(r, e, rows))
	}
	b.Options = append(b.Options, browserOption{
		Value:    "none",
		Title:    "None",
		Note:     "No browser channel. Email and social publishing keep working.",
		Selected: r.EnvSlot == 0,
	})

	if cur != nil {
		b.HasEnv = true
		b.EnvName = cur.Name
		b.EnvHref = fmt.Sprintf("/environments/%d", cur.Slot)
		for _, acc := range cur.Accounts {
			label, class := accountStateBadge(acc)
			b.Accounts = append(b.Accounts, envAccountSummary{
				Network: acc.Network, Label: networkLabel(acc.Network), State: label, StateClass: class,
			})
		}
	}
	return b
}

func envBrowserOption(r botRow, e fleetapp.EnvironmentState, rows []botRow) browserOption {
	var others []int
	for _, sl := range e.Bots {
		if sl != r.Slot {
			others = append(others, sl)
		}
	}
	title, note := e.Name, fmt.Sprintf("Uses %s.", e.Name)
	if len(others) > 0 {
		title = fmt.Sprintf("Bot %d's (%s)", others[0], e.Name)
		note = fmt.Sprintf("Shares %s with %s. They take turns one action at a time and share its daily caps.",
			e.Name, botNamesOf(others, rows))
	}
	return browserOption{Value: strconv.Itoa(e.Slot), Title: title, Note: note, Selected: r.EnvSlot == e.Slot}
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
