package web

import (
	"context"
	"errors"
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

type environmentView struct {
	Slot            int
	Name            string
	ViewHref        string
	Running         bool
	Finding         finding
	Notice          string
	TermsError      string
	Strip           []kpi
	Accounts        []accountCard
	AddNetworks     []networkOption
	SelectedNetwork string
	InUse           bool
	BotsCount       int
	BotsText        string
}

type accountCard struct {
	Network, Label              string
	StateLabel, StateClass      string
	SharedBy                    string
	ShowGoLive                  bool
	IsLive, IsReadOnly          bool
	IsSignedOut, IsStopped      bool
	TermsAcceptedAt, SignedInAt string
	LiveAt, StoppedAt           string
	Turn                        turnView
	StopSummary, StopDetail     string
	Actions                     []rampRow
	ReadLimitsNote              string
}

type rampRow struct {
	Label, Breakdown string
	Used, Cap, Pct   int
	RampNote         string
}

type networkOption struct {
	Name, Label string
}

func (s *server) environmentPage(w http.ResponseWriter, r *http.Request) {
	p, e, ok := s.loadEnv(w, r)
	if !ok {
		return
	}
	v, err := s.buildEnvironmentView(r.Context(), p, e, envNotice(r.URL.Query()), "", "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, p, "environments", "environment", v)
}

func (s *server) archiveEnvironment(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlotParam(w, r)
	if !ok {
		return
	}
	err := s.app.ArchiveEnvironment(r.Context(), slot)
	switch {
	case err == nil:
		http.Redirect(w, r, "/environments?done=archived", http.StatusSeeOther)
	case errors.Is(err, fleet.ErrInUse):
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=archive-in-use", slot), http.StatusSeeOther)
	default:
		slog.ErrorContext(r.Context(), "archiving environment", "env", slot, "err", err)
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=archive", slot), http.StatusSeeOther)
	}
}

func (s *server) addAccount(w http.ResponseWriter, r *http.Request) {
	p, e, ok := s.loadEnv(w, r)
	if !ok {
		return
	}
	network := strings.TrimSpace(r.PostFormValue("network"))
	accepted := r.PostFormValue("accept_terms") == "yes"
	if !accepted {
		v, err := s.buildEnvironmentView(r.Context(), p, e, "",
			"Tick the box accepting the network's terms before adding it.", network)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.renderStatus(w, r, http.StatusBadRequest, p, "environments", "environment", v)
		return
	}
	if err := s.app.AddAccount(r.Context(), e.Slot, network, true); err != nil {
		slog.ErrorContext(r.Context(), "adding account to environment", "env", e.Slot, "network", network, "err", err)
		if errors.Is(err, fleet.ErrInvalid) {
			v, berr := s.buildEnvironmentView(r.Context(), p, e, "",
				"Choose a supported network and accept its terms before adding it.", network)
			if berr != nil {
				s.fail(w, r, berr)
				return
			}
			s.renderStatus(w, r, http.StatusBadRequest, p, "environments", "environment", v)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=account-add", e.Slot), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/environments/%d?done=account-added", e.Slot), http.StatusSeeOther)
}

func (s *server) checkSignIn(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlotParam(w, r)
	if !ok {
		return
	}
	network := r.PathValue("network")
	signedIn, err := s.app.CheckSignIn(r.Context(), slot, network)
	if err != nil {
		slog.ErrorContext(r.Context(), "checking account sign-in", "env", slot, "network", network, "err", err)
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=check", slot), http.StatusSeeOther)
		return
	}
	if !signedIn {
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?done=not-signed-in", slot), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/environments/%d?done=signed-in", slot), http.StatusSeeOther)
}

func (s *server) goLive(w http.ResponseWriter, r *http.Request) {
	slot, ok := envSlotParam(w, r)
	if !ok {
		return
	}
	network := r.PathValue("network")
	if err := s.app.GoLive(r.Context(), slot, network); err != nil {
		slog.ErrorContext(r.Context(), "moving account live", "env", slot, "network", network, "err", err)
		http.Redirect(w, r, fmt.Sprintf("/environments/%d?failed=live", slot), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/environments/%d?done=live", slot), http.StatusSeeOther)
}

func (s *server) loadEnv(w http.ResponseWriter, r *http.Request) (page, fleetapp.EnvironmentState, bool) {
	slot, ok := envSlotParam(w, r)
	if !ok {
		return page{}, fleetapp.EnvironmentState{}, false
	}
	p, err := s.load(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return page{}, fleetapp.EnvironmentState{}, false
	}
	e, found := findEnv(p.envs, slot)
	if !found {
		http.NotFound(w, r)
		return page{}, fleetapp.EnvironmentState{}, false
	}
	return p, e, true
}

func envSlotParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || slot < 1 || slot > maxEnvironments {
		http.NotFound(w, r)
		return 0, false
	}
	return slot, true
}

func (s *server) buildEnvironmentView(ctx context.Context, p page, e fleetapp.EnvironmentState, notice, termsErr, selectedNet string) (environmentView, error) {
	midnight := time.Date(p.now.Year(), p.now.Month(), p.now.Day(), 0, 0, 0, 0, p.now.Location())
	sample, rx, tx, err := s.envResources(ctx, e, midnight)
	if err != nil {
		return environmentView{}, err
	}
	turn := turnOf(e, p.rows)
	comments, connects, messages, perAction := envSocialTotals(e, p.rows)
	v := environmentView{
		Slot:            e.Slot,
		Name:            e.Name,
		ViewHref:        fmt.Sprintf("/environments/%d/view", e.Slot),
		Running:         e.Container == "running",
		Notice:          notice,
		TermsError:      termsErr,
		SelectedNetwork: selectedNet,
		InUse:           len(e.Bots) > 0,
		BotsCount:       len(e.Bots),
		BotsText:        botNamesOf(e.Bots, p.rows),
	}
	if v.BotsText == "" {
		v.BotsText = "Not used by a bot yet"
	}
	v.Finding = environmentFinding(e, turn, p.now)
	v.Strip = environmentStrip(e, v.BotsText, turn, sample, rx, tx, comments+connects+messages)

	added := map[string]bool{}
	for _, acc := range e.Accounts {
		added[acc.Network] = true
		v.Accounts = append(v.Accounts, accountCardOf(e, acc, turn, comments, connects, messages, perAction, p.now))
	}
	for _, nw := range s.app.Networks() {
		if !added[nw] {
			v.AddNetworks = append(v.AddNetworks, networkOption{Name: nw, Label: networkLabel(nw)})
		}
	}
	if v.SelectedNetwork == "" && len(v.AddNetworks) > 0 {
		v.SelectedNetwork = v.AddNetworks[0].Name
	}
	return v, nil
}

func environmentFinding(e fleetapp.EnvironmentState, turn turnView, now time.Time) finding {
	bold := "Stopped."
	if e.Container == "running" {
		switch len(e.Bots) {
		case 0:
			bold = "Running and not used by a bot yet."
		case 1:
			bold = "Running for 1 bot."
		default:
			bold = fmt.Sprintf("Running and shared by %d bots.", len(e.Bots))
		}
	}
	var rest []string
	for _, acc := range e.Accounts {
		switch acc.State {
		case "stopped":
			rest = append(rest, fmt.Sprintf("%s is stopped (%s) and waiting for you to sign in again.",
				networkLabel(acc.Network), stopReasonShort(acc.StopReason)))
		case "live":
			days := rampDay(acc.LiveAt, now)
			if days <= accountRampDays {
				rest = append(rest, fmt.Sprintf("%s is live on ramp day %d of %d.", networkLabel(acc.Network), days, accountRampDays))
			} else {
				rest = append(rest, fmt.Sprintf("%s is live at full caps.", networkLabel(acc.Network)))
			}
		case "read_only":
			rest = append(rest, fmt.Sprintf("%s is in Reading only.", networkLabel(acc.Network)))
		case "signed_out":
			rest = append(rest, fmt.Sprintf("%s is signed out.", networkLabel(acc.Network)))
		}
	}
	if e.Held {
		rest = append(rest, turn.Label+".")
	}
	return finding{Bold: bold, Rest: strings.Join(rest, " ")}
}

func environmentStrip(e fleetapp.EnvironmentState, botsText string, turn turnView, sample *fleet.Sample, rx, tx int64, totalActions int) []kpi {
	browserVal := "Stopped"
	if e.Container == "running" {
		browserVal = "Running"
	}
	memVal, memSmall, memNote := "0 MB", "", "Browser is stopped"
	if e.Container == "running" {
		if sample != nil {
			memVal, memSmall = mb(sample.MemBytes), cpu(sample.CPUMilli)
			memNote = fmt.Sprintf("%s in, %s out today", mb(rx), mb(tx))
		} else {
			memVal, memNote = dash, "Waiting for reading"
		}
	}
	botsLabel := "Bots using it"
	if len(e.Bots) > 1 {
		botsLabel = "Bots sharing it"
	}
	readNote := "Daily read limits: up to 10 searches, 48 inbox checks"
	if len(e.Accounts) > 0 {
		nw := e.Accounts[0].Network
		readNote = fmt.Sprintf("Daily read limits: up to %d searches, %d inbox checks",
			fleet.ReadLimit(nw, "search"), fleet.ReadLimit(nw, "inbox"))
	}
	actionsSmall := "actions"
	if totalActions == 1 {
		actionsSmall = "action"
	}
	return []kpi{
		{Lead: true, Label: "Browser", Value: browserVal, Note: turn.Label},
		{Label: "Memory and CPU", Value: memVal, Small: memSmall, Note: memNote},
		{Label: botsLabel, Value: fmt.Sprint(len(e.Bots)), Note: botsText},
		{Label: "Actions today", Value: fmt.Sprint(totalActions), Small: actionsSmall, Note: readNote},
	}
}

func accountCardOf(e fleetapp.EnvironmentState, acc fleet.Account, turn turnView, comments, connects, messages int, perAction map[string][]string, now time.Time) accountCard {
	stateLabel, stateClass := accountStateBadge(acc)
	card := accountCard{
		Network:         acc.Network,
		Label:           networkLabel(acc.Network),
		StateLabel:      stateLabel,
		StateClass:      stateClass,
		ShowGoLive:      acc.State == "read_only",
		IsLive:          acc.State == "live",
		IsReadOnly:      acc.State == "read_only",
		IsSignedOut:     acc.State == "signed_out",
		IsStopped:       acc.State == "stopped",
		TermsAcceptedAt: whenTime(acc.TermsAcceptedAt, now),
		SignedInAt:      whenTime(acc.SignedInAt, now),
		LiveAt:          whenTime(acc.LiveAt, now),
		StoppedAt:       whenTime(acc.StoppedAt, now),
		Turn:            turn,
	}
	if len(e.Bots) > 1 {
		card.SharedBy = fmt.Sprintf("Shared by %d bots", len(e.Bots))
	}
	if acc.State == "stopped" {
		if !acc.StoppedAt.IsZero() {
			card.StopSummary = fmt.Sprintf("What happened: %s %s at %s.", card.Label, stopReasonShort(acc.StopReason), clockTime(acc.StoppedAt, now))
		} else {
			card.StopSummary = fmt.Sprintf("What happened: %s %s.", card.Label, stopReasonShort(acc.StopReason))
		}
		card.StopDetail = stopReasonDetail(acc.Network, acc.StopReason)
	}
	if acc.State == "live" {
		card.Actions = rampRowsOf(acc, comments, connects, messages, perAction, now)
	}
	searchLim := fleet.ReadLimit(acc.Network, "search")
	inboxLim := fleet.ReadLimit(acc.Network, "inbox")
	if searchLim > 0 || inboxLim > 0 {
		card.ReadLimitsNote = fmt.Sprintf(
			"Daily read limits: up to %d post searches and %d inbox checks. From the inbox, each bot receives only people it holds in the contact register; your personal conversations stay unread by bots.",
			searchLim, inboxLim)
	}
	return card
}

func rampRowsOf(acc fleet.Account, comments, connects, messages int, perAction map[string][]string, now time.Time) []rampRow {
	days := rampDay(acc.LiveAt, now)
	fullDate := acc.LiveAt.Add(accountRampDays * 24 * time.Hour).In(now.Location()).Format("2 Jan")
	specs := []struct {
		action, label string
		used          int
	}{
		{"comment", "Comments", comments},
		{"connect", "Connection requests", connects},
		{"message", "Messages", messages},
	}
	rows := make([]rampRow, 0, len(specs))
	for _, sp := range specs {
		capToday := fleet.AccountCap(acc.Network, sp.action, acc.LiveAt, now)
		fullCap := fleet.AccountCap(acc.Network, sp.action, time.Time{}, time.Time{}.Add(accountRampDays*24*time.Hour))
		note := fmt.Sprintf("Full cap · %d a day", fullCap)
		if days <= accountRampDays {
			note = fmt.Sprintf("Ramp day %d of %d · starts at 2, reaches %d a day on %s", days, accountRampDays, fullCap, fullDate)
		}
		rows = append(rows, rampRow{
			Label:     sp.label,
			Breakdown: strings.Join(perAction[sp.action], ", "),
			Used:      sp.used,
			Cap:       capToday,
			Pct:       percent(int64(sp.used), int64(capToday)),
			RampNote:  note,
		})
	}
	return rows
}

func envReadOnly(e fleetapp.EnvironmentState) bool {
	return slices.ContainsFunc(e.Accounts, func(a fleet.Account) bool { return a.State == "read_only" })
}
