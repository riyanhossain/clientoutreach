package web

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

const (
	maxEnvironments = 5
	accountRampDays = 14
)

type envAccountSummary struct {
	Network, Label    string
	State, StateClass string
	Note              string
}

type turnView struct {
	Label, Class, Note string
}

// envResources reads an environment container's samples since midnight and
// returns its latest reading (when running) and today's network totals.
func (s *server) envResources(ctx context.Context, e fleetapp.EnvironmentState, midnight time.Time) (*fleet.Sample, int64, int64, error) {
	if e.Container != "running" {
		return nil, 0, 0, nil
	}
	samples, err := s.app.Samples(ctx, e.Environment.Container, midnight)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(samples) == 0 {
		return nil, 0, 0, nil
	}
	last := samples[len(samples)-1]
	rx, tx := networkSince(samples, midnight)
	return &last, rx, tx, nil
}

func networkLabel(name string) string {
	switch name {
	case "linkedin":
		return "LinkedIn"
	}
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func stopReasonShort(reason string) string {
	switch reason {
	case "login":
		return "asked to sign in again"
	case "verification":
		return "asked for a verification step"
	case "warning":
		return "showed an unusual-activity warning"
	case "page_changed":
		return "page layout was not recognised"
	}
	return "needs attention"
}

func stopReasonDetail(network, reason string) string {
	name := networkLabel(network)
	switch reason {
	case "login":
		return name + " showed a sign-in page instead of the signed-in feed because the session expired or was signed out elsewhere. Outreach stopped this account at once for every bot using it, without retrying."
	case "verification":
		return name + " asked for a verification code, puzzle or security check. Outreach never tries to solve or bypass one; it stopped this account at once for every bot using it."
	case "warning":
		return name + " showed a notice warning about automated or unusual activity on the account. Outreach stopped this account at once for every bot using it. Read the notice in the browser view before deciding whether to use this account again."
	case "page_changed":
		return name + " changed a page so Outreach could not recognise where to read or click safely. Outreach stopped this account at once for every bot using it."
	}
	return "Outreach stopped this account at once for every bot using it."
}

func accountStateBadge(a fleet.Account) (label, class string) {
	switch a.State {
	case "live":
		return "Live", "pos"
	case "read_only":
		return "Reading only", "data"
	case "stopped":
		return "Stopped: " + stopReasonShort(a.StopReason), "neg"
	default:
		return "Signed out", ""
	}
}

func turnOf(e fleetapp.EnvironmentState, rows []botRow) turnView {
	if e.Held {
		if e.Holder == 0 {
			return turnView{Label: "You're in the view", Class: "warn", Note: "Bots wait while you have the browser view open"}
		}
		name := fmt.Sprintf("Bot %d", e.Holder)
		for _, r := range rows {
			if r.Slot == e.Holder {
				name = r.Name
				break
			}
		}
		return turnView{Label: fmt.Sprintf("Bot %d's turn", e.Holder), Class: "data", Note: name + " · up to 2 min per turn"}
	}
	if e.Container != "running" {
		return turnView{Label: "Free", Note: "Browser is stopped"}
	}
	return turnView{Label: "Free", Note: "No bot holds a turn"}
}

func botNamesOf(slots []int, rows []botRow) string {
	names := make([]string, 0, len(slots))
	for _, sl := range slots {
		name := fmt.Sprintf("Bot %d", sl)
		for _, r := range rows {
			if r.Slot == sl {
				name = r.Name
				break
			}
		}
		names = append(names, name)
	}
	return joinList(names)
}

func botSlotsLabel(slots []int) string {
	if len(slots) == 1 {
		return fmt.Sprintf("Bot %d", slots[0])
	}
	parts := make([]string, len(slots))
	for i, sl := range slots {
		parts[i] = fmt.Sprint(sl)
	}
	return "Bots " + joinList(parts)
}

func joinList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
	}
}

func envSocialTotals(e fleetapp.EnvironmentState, rows []botRow) (comments, connects, messages int, perAction map[string][]string) {
	perAction = map[string][]string{}
	for _, r := range rows {
		if !r.Figures || !slices.Contains(e.Bots, r.Slot) {
			continue
		}
		s := r.Sum.SocialToday
		comments += s.Comments
		connects += s.Connects
		messages += s.Messages
		if s.Comments > 0 {
			perAction["comment"] = append(perAction["comment"], fmt.Sprintf("%s: %d", r.Name, s.Comments))
		}
		if s.Connects > 0 {
			perAction["connect"] = append(perAction["connect"], fmt.Sprintf("%s: %d", r.Name, s.Connects))
		}
		if s.Messages > 0 {
			perAction["message"] = append(perAction["message"], fmt.Sprintf("%s: %d", r.Name, s.Messages))
		}
	}
	return comments, connects, messages, perAction
}

func rampDay(liveAt, now time.Time) int {
	if liveAt.IsZero() {
		return 1
	}
	days := int(now.Sub(liveAt) / (24 * time.Hour))
	if days < 0 {
		return 1
	}
	return days + 1
}

func whenTime(t, now time.Time) string {
	if t.IsZero() {
		return dash
	}
	t = t.In(now.Location())
	if y, m, d := t.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return "today, " + t.Format("15:04")
	}
	return t.Format("Mon 2 Jan, 15:04")
}

func stoppedUsedAccounts(envs []fleetapp.EnvironmentState) int {
	n := 0
	for _, e := range envs {
		if len(e.Bots) == 0 {
			continue
		}
		for _, acc := range e.Accounts {
			if acc.State == "stopped" {
				n++
			}
		}
	}
	return n
}

func findEnv(envs []fleetapp.EnvironmentState, slot int) (fleetapp.EnvironmentState, bool) {
	for _, e := range envs {
		if e.Slot == slot {
			return e, true
		}
	}
	return fleetapp.EnvironmentState{}, false
}

func envNotice(q url.Values) string {
	if q.Has("failed") {
		switch q.Get("failed") {
		case "env-create":
			return "Creating the environment did not work. The details are in the log."
		case "env-start":
			return "The environment was saved, but its browser did not start. The details are in the log."
		case "archive-in-use":
			return "This environment is still used by an active bot. Switch it to another browser or None first."
		case "archive":
			return "Archiving this environment did not work. The details are in the log."
		case "account-add":
			return "Adding the network did not work. The details are in the log."
		case "check":
			return "Checking sign-in did not work. The details are in the log."
		case "live":
			return "Going live did not work. The account must be in Reading only first. The details are in the log."
		}
		return ""
	}
	switch q.Get("done") {
	case "env-created":
		return "Environment created and browser starting. Add a network below to begin."
	case "archived":
		return "The environment is archived and its browser is stopped."
	case "account-added":
		return "Network added in Signed out state. Open Sign in, sign in yourself, then press \"I've signed in\"."
	case "signed-in":
		return "Sign-in confirmed. The account is now in Reading only."
	case "not-signed-in":
		return "The account does not look signed in yet. Open Sign in, wait for the home feed, press Done, then try again."
	case "live":
		return "The account is now live. The 14-day ramp starts at 2 actions a day."
	}
	return ""
}
