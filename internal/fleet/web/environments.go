package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

type environmentsView struct {
	Finding   finding
	Notice    string
	Strip     []kpi
	Rows      []envRow
	FreePlace int
	Full      bool
	FormName  string
	FormError string
}

type envRow struct {
	Slot        int
	Name        string
	Href        string
	ViewHref    string
	Shared      bool
	BotCount    string
	BotsText    string
	Running     bool
	State       string
	MemCPU      string
	Accounts    []envAccountSummary
	Turn        turnView
	NeedsSignIn bool
	MobileSub   string
}

type envTotals struct {
	running, live, readOnly, signedOut, stopped, turns int
	cpu, mem                                           int64
	turnNotes                                          []string
	firstStopped                                       string
}

func (s *server) environmentsPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.buildEnvironmentsView(r.Context(), p, envNotice(r.URL.Query()), "", "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, p, "environments", "environments", v)
}

func (s *server) createEnvironment(w http.ResponseWriter, r *http.Request) {
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" {
		s.renderEnvFormError(w, r, p, name, "Give the environment a name.")
		return
	}
	e, err := s.app.CreateEnvironment(r.Context(), name)
	switch {
	case err == nil:
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?done=env-created", e.Slot), http.StatusSeeOther)
	case e.Slot > 0:
		slog.ErrorContext(r.Context(), "starting new environment browser", "env", e.Slot, "err", err)
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=env-start", e.Slot), http.StatusSeeOther)
	case errors.Is(err, fleet.ErrInvalid):
		s.renderEnvFormError(w, r, p, name, "Choose a name that is not already used by another environment.")
	default:
		slog.ErrorContext(r.Context(), "creating an environment", "err", err)
		http.Redirect(w, r, "/environments?failed=env-create", http.StatusSeeOther)
	}
}

func (s *server) renderEnvFormError(w http.ResponseWriter, r *http.Request, p page, name, msg string) {
	v, err := s.buildEnvironmentsView(r.Context(), p, "", name, msg)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderStatus(w, r, http.StatusBadRequest, p, "environments", "environments", v)
}

func (s *server) buildEnvironmentsView(ctx context.Context, p page, notice, formName, formErr string) (environmentsView, error) {
	v := environmentsView{Notice: notice, FormName: formName, FormError: formErr, Full: len(p.envs) >= maxEnvironments}
	taken := map[int]bool{}
	var t envTotals
	midnight := time.Date(p.now.Year(), p.now.Month(), p.now.Day(), 0, 0, 0, 0, p.now.Location())
	for _, e := range p.envs {
		taken[e.Slot] = true
		sample, _, _, err := s.envResources(ctx, e, midnight)
		if err != nil {
			return environmentsView{}, err
		}
		row := envRowOf(e, p.rows, sample, p.now)
		v.Rows = append(v.Rows, row)
		t.record(e, row.Running, sample)
	}
	for slot := 1; slot <= maxEnvironments; slot++ {
		if !taken[slot] {
			v.FreePlace = slot
			break
		}
	}
	v.Finding = environmentsFinding(len(p.envs), t.running, t.mem, t.firstStopped)
	v.Strip = environmentsStrip(len(p.envs), t)
	return v, nil
}

func (t *envTotals) record(e fleetapp.EnvironmentState, running bool, sample *fleet.Sample) {
	if running {
		t.running++
		if sample != nil {
			t.cpu += int64(sample.CPUMilli)
			t.mem += sample.MemBytes
		}
	}
	for _, acc := range e.Accounts {
		switch acc.State {
		case "live":
			t.live++
		case "read_only":
			t.readOnly++
		case "signed_out":
			t.signedOut++
		case "stopped":
			t.stopped++
			if t.firstStopped == "" {
				t.firstStopped = fmt.Sprintf("%s is stopped on %s and waiting for you to sign in again.",
					networkLabel(acc.Network), e.Name)
			}
		}
	}
	if e.Held {
		t.turns++
		if e.Holder == 0 {
			t.turnNotes = append(t.turnNotes, "you're in "+e.Name)
		} else {
			t.turnNotes = append(t.turnNotes, fmt.Sprintf("Bot %d's turn", e.Holder))
		}
	}
}

func environmentsFinding(total, running int, totalMem int64, firstStopped string) finding {
	if total == 0 {
		return finding{Bold: "No environments set up yet.", Rest: "Create one below when you want a bot to use a browser channel."}
	}
	bold := fmt.Sprintf("%d of %d browsers set up; %d running and using %s of memory.", total, maxEnvironments, running, mb(totalMem))
	if running == 1 {
		bold = fmt.Sprintf("%d of %d browsers set up; 1 is running and using %s of memory.", total, maxEnvironments, mb(totalMem))
	}
	return finding{Bold: bold, Rest: firstStopped}
}

func environmentsStrip(total int, t envTotals) []kpi {
	freeNote := "All 5 places in use"
	if free := maxEnvironments - total; free > 0 {
		freeNote = plural(free, "place free of 5", "places free of 5")
	}
	var other []string
	if t.readOnly > 0 {
		other = append(other, fmt.Sprintf("%d reading only", t.readOnly))
	}
	if t.signedOut > 0 {
		other = append(other, fmt.Sprintf("%d signed out", t.signedOut))
	}
	if t.stopped > 0 {
		other = append(other, fmt.Sprintf("%d stopped", t.stopped))
	}
	accNote := "No other accounts"
	if len(other) > 0 {
		accNote = strings.Join(other, ", ")
	} else if t.live == 0 {
		accNote = "No accounts added yet"
	}
	turnVal, turnNote := "All free", "No bot holds a turn right now"
	if t.turns > 0 {
		turnVal, turnNote = fmt.Sprintf("%d active", t.turns), strings.Join(t.turnNotes, " · ")
	}
	return []kpi{
		{Lead: true, Label: "Browsers running", Value: fmt.Sprint(t.running), Small: fmt.Sprintf("of %d", total), Note: freeNote},
		{Label: "Memory used now", Value: mb(t.mem), Note: cpu(int(t.cpu)) + " CPU across running browsers"},
		{Label: "Accounts", Value: fmt.Sprintf("%d live", t.live), Note: accNote},
		{Label: "Who is in a browser", Value: turnVal, Note: turnNote},
	}
}

func envRowOf(e fleetapp.EnvironmentState, rows []botRow, sample *fleet.Sample, now time.Time) envRow {
	running := e.Container == "running"
	r := envRow{
		Slot: e.Slot, Name: e.Name, Href: fmt.Sprintf("/environments/%d", e.Slot),
		ViewHref: fmt.Sprintf("/environments/%d/view", e.Slot), Shared: len(e.Bots) > 1,
		Running: running, State: "Stopped", MemCPU: "0 MB · stopped", Turn: turnOf(e, rows),
	}
	if running {
		r.State = "Running"
		if sample != nil {
			r.MemCPU = fmt.Sprintf("%s · %s CPU", mb(sample.MemBytes), cpu(sample.CPUMilli))
		} else {
			r.MemCPU = "Waiting for reading"
		}
	}
	switch len(e.Bots) {
	case 0:
		r.BotCount, r.BotsText = "Unused", "Not used by a bot yet"
	case 1:
		r.BotCount, r.BotsText = "1 bot", botNamesOf(e.Bots, rows)
	default:
		r.BotCount, r.BotsText = fmt.Sprintf("%d bots", len(e.Bots)), botNamesOf(e.Bots, rows)
	}
	comments, connects, messages, _ := envSocialTotals(e, rows)
	for _, acc := range e.Accounts {
		label, class := accountStateBadge(acc)
		if acc.State == "signed_out" || acc.State == "stopped" {
			r.NeedsSignIn = true
		}
		r.Accounts = append(r.Accounts, envAccountSummary{
			Network: acc.Network, Label: networkLabel(acc.Network), State: label, StateClass: class,
			Note: accountSummaryNote(acc, comments, connects, messages, now),
		})
	}
	mem := "0 MB"
	if running && sample != nil {
		mem = mb(sample.MemBytes)
	}
	r.MobileSub = fmt.Sprintf("%s · %s · %s · %s", r.State, mem, r.BotsText, r.Turn.Label)
	return r
}

func accountSummaryNote(acc fleet.Account, comments, connects, messages int, now time.Time) string {
	switch acc.State {
	case "live":
		cCap := fleet.AccountCap(acc.Network, "comment", acc.LiveAt, now)
		nCap := fleet.AccountCap(acc.Network, "connect", acc.LiveAt, now)
		mCap := fleet.AccountCap(acc.Network, "message", acc.LiveAt, now)
		days := rampDay(acc.LiveAt, now)
		ramp := "full caps"
		if days <= accountRampDays {
			ramp = fmt.Sprintf("ramp day %d of %d", days, accountRampDays)
		}
		return fmt.Sprintf("%d of %d comments, %d of %d requests, %d of %d messages today · %s",
			comments, cCap, connects, nCap, messages, mCap, ramp)
	case "read_only":
		if !acc.SignedInAt.IsZero() {
			return fmt.Sprintf("Sign-in checked %s · reading posts and inbox only", whenTime(acc.SignedInAt, now))
		}
		return "Reading posts and inbox only"
	case "signed_out":
		return fmt.Sprintf("Terms accepted %s · sign in to begin", whenTime(acc.TermsAcceptedAt, now))
	case "stopped":
		if !acc.StoppedAt.IsZero() {
			return fmt.Sprintf("Stopped %s · sign in through the browser view, then press \"I've signed in\"", whenTime(acc.StoppedAt, now))
		}
		return `Sign in through the browser view, then press "I've signed in"`
	}
	return ""
}
