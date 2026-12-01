package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// BrowserFleet reads the browser accounts of this bot's environment from the
// fleet, satisfied by *fleetclient.Client.
type BrowserFleet interface {
	Accounts(ctx context.Context) ([]fleetclient.Account, error)
}

type browserChannelView struct {
	Network        string
	Label          string
	HeadPill       string
	HeadPillClass  string
	ChannelPill    string
	ChannelPillCls string
	Shared         bool
	HasAccount     bool
	StateLabel     string
	StatePillClass string
	Summary        string
	LastInboxRead  string
	WaitingDrafts  int
	CanTurnOn      bool
	Actions        []browserActionRow
}

type browserActionRow struct {
	Label    string
	Note     string
	Used     int
	Cap      int
	WidthPct int
}

var browserActionsMeta = []struct{ action, label, note string }{
	{"comment", "Comments", "On matching posts after your approval"},
	{"connect", "Connection requests", "With a plain-text note naming the post or reply"},
	{"message", "Messages", "Only after an accepted request or a message to you"},
}

func (s *Server) browserChannel(name string) *browser.Channel {
	for _, bc := range s.d.Browsers {
		if bc != nil && bc.Name() == name {
			return bc
		}
	}
	return nil
}

func (s *Server) resumeBrowserChannel(w http.ResponseWriter, r *http.Request, bc *browser.Channel) {
	ctx := r.Context()
	name := bc.Name()
	h := bc.Health(ctx)
	if h.Status != "ok" {
		s.renderChannels(w, r, &healthResult{
			Message: networkName(name) + " was not turned on: " + browserRefusalText(name, h),
		})
		return
	}
	if err := s.d.Guard.ResumeChannel(ctx, name); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

func (s *Server) addBrowserChannels(ctx context.Context, v *channelsView, now time.Time) error {
	if len(s.d.Browsers) == 0 {
		return nil
	}
	byNet := map[string]fleetclient.Account{}
	if s.d.Fleet != nil {
		if accounts, err := s.d.Fleet.Accounts(ctx); err == nil {
			for _, a := range accounts {
				byNet[a.Network] = a
			}
		}
	}
	var cursors map[string]time.Time
	_ = s.d.Settings.Get(ctx, "browser_cursors", &cursors)
	for _, bc := range s.d.Browsers {
		if bc == nil {
			continue
		}
		var acc *fleetclient.Account
		if a, ok := byNet[bc.Name()]; ok {
			acc = &a
		}
		bv, err := s.buildBrowserChannelView(ctx, bc, acc, cursors[bc.Name()], now)
		if err != nil {
			return err
		}
		v.BrowserChannels = append(v.BrowserChannels, bv)
	}
	return nil
}

func (s *Server) buildBrowserChannelView(ctx context.Context, bc *browser.Channel,
	acc *fleetclient.Account, lastCursor, now time.Time) (browserChannelView, error) {
	net := bc.Name()
	st, err := s.d.Guard.ChannelState(ctx, net)
	if err != nil {
		return browserChannelView{}, err
	}
	h := bc.Health(ctx)
	bv := describeBrowserState(net, st, h, acc)
	if !lastCursor.IsZero() {
		bv.LastInboxRead = when(lastCursor, now)
	}
	used, err := s.todaysBrowserSends(ctx, net, now)
	if err != nil {
		return browserChannelView{}, err
	}
	for _, m := range browserActionsMeta {
		lim, _, err := s.d.Guard.EffectiveCap(ctx, net, m.action)
		if err != nil {
			return browserChannelView{}, err
		}
		pct := 0
		if lim > 0 {
			pct = min(used[m.action]*100/lim, 100)
		}
		bv.Actions = append(bv.Actions, browserActionRow{
			Label: m.label, Note: m.note, Used: used[m.action], Cap: lim, WidthPct: pct,
		})
	}
	bv.WaitingDrafts, err = s.waitingSocialDrafts(ctx, net, now)
	return bv, err
}

func describeBrowserState(net string, st safety.State, h channel.Health, acc *fleetclient.Account) browserChannelView {
	label := networkName(net)
	bv := browserChannelView{Network: net, Label: label}
	if acc != nil {
		bv.Shared = acc.Shared
	}
	switch h.Status {
	case "ok":
		bv.HasAccount = true
		bv.HeadPill, bv.HeadPillClass = "Account: Live", "pos"
		bv.StateLabel, bv.StatePillClass = "Live", "pos"
		if st.Status == "ok" {
			bv.ChannelPill, bv.ChannelPillCls = "Working", "pos"
			bv.Summary = "Sending approved " + label + " actions within your caps and working hours."
			if bv.Shared {
				bv.Summary += " Because the browser is shared with another bot, they take turns one action at a time and share the account's daily ramp on the fleet."
			}
			return bv
		}
		bv.ChannelPill = "Paused on this bot"
		bv.CanTurnOn = true
		bv.Summary = "The " + label + " account in this bot's browser is live, so you can switch this channel on."
		if bv.Shared {
			bv.Summary += " Because the browser is shared with another bot, they take turns one action at a time and share the account's daily ramp on the fleet, on top of this bot's own caps below."
		}
	case "stopped":
		describeStoppedBrowser(&bv, label, h, acc)
	default:
		describeDisabledBrowser(&bv, label, h, acc)
	}
	return bv
}

func describeStoppedBrowser(bv *browserChannelView, label string, h channel.Health, acc *fleetclient.Account) {
	r := strings.ToLower(h.Reason)
	reason := ""
	if acc != nil {
		reason = acc.Reason
	}
	bv.HeadPillClass, bv.StatePillClass = "neg", "neg"
	if strings.Contains(r, "fleet cannot be reached") {
		bv.HeadPill, bv.StateLabel = "Fleet unreachable", "Fleet unreachable"
		bv.Summary = "The fleet service cannot be reached right now, so no browser actions can run."
		return
	}
	if strings.Contains(r, "refused this bot's token") {
		bv.HeadPill, bv.StateLabel = "Stopped", "Stopped"
		bv.Summary = "The fleet service refused this bot's connection."
		return
	}
	bv.HasAccount = true
	switch {
	case reason == "login" || strings.Contains(r, "signed out; sign in again"):
		bv.StateLabel = "Stopped: asked to sign in again"
		bv.Summary = label + " asked to sign in again. Sign in through the browser view on the fleet screen, then run the sign-in check."
	case reason == "verification" || strings.Contains(r, "verification"):
		bv.StateLabel = "Stopped: asked for a verification step"
		bv.Summary = label + " asked for a verification check. Outreach stopped at once; complete it in the browser view on the fleet screen, then run the sign-in check."
	case reason == "warning" || strings.Contains(r, "warning"):
		bv.StateLabel = "Stopped: showed an unusual-activity warning"
		bv.Summary = label + " showed an unusual-activity warning. Outreach stopped the account at once; check it in the browser view on the fleet screen."
	case reason == "page_changed" || strings.Contains(r, "page changed"):
		bv.StateLabel = "Stopped: page layout was not recognised"
		bv.Summary = label + " changed a page layout so Outreach could not recognise it safely, and stopped at once."
	default:
		bv.StateLabel = "Stopped"
		bv.Summary = label + " is stopped on the fleet screen."
	}
	bv.HeadPill = bv.StateLabel
}

func describeDisabledBrowser(bv *browserChannelView, label string, h channel.Health, acc *fleetclient.Account) {
	r := strings.ToLower(h.Reason)
	state := ""
	if acc != nil {
		state = acc.State
	}
	switch {
	case strings.Contains(r, "no browser environment"):
		bv.HeadPill, bv.StateLabel = "No browser", "No browser"
		bv.Summary = "This bot uses no browser environment yet. Give it a browser on the fleet screen."
	case state == "read_only" || strings.Contains(r, "read-only"):
		bv.HasAccount = true
		bv.HeadPill, bv.HeadPillClass = "Reading only", "data"
		bv.StateLabel, bv.StatePillClass = "Reading only", "data"
		bv.Summary = "Searches posts and reads replies only. Press Go live on the fleet screen when you are ready for actions."
	case state == "signed_out" || strings.Contains(r, "signed out"):
		bv.HasAccount = true
		bv.HeadPill, bv.StateLabel = "Signed out", "Signed out"
		bv.Summary = "Neither reading nor sending runs yet. Sign in through the browser view on the fleet screen and run the sign-in check."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		bv.HeadPill, bv.StateLabel = "Not set up", "Not set up"
		bv.Summary = "No " + label + " account is set up in this bot's browser yet. Add it on the fleet screen."
	default:
		bv.HeadPill, bv.StateLabel = "Off", "Off"
		bv.Summary = label + " is not live yet on the fleet screen."
	}
}

func browserRefusalText(network string, h channel.Health) string {
	r := strings.ToLower(h.Reason)
	switch {
	case strings.Contains(r, "no browser environment"):
		return "this bot uses no browser environment yet."
	case strings.Contains(r, "read-only"):
		return "the account is reading only; press Go live on the fleet screen first."
	case strings.Contains(r, "signed out; sign in again"):
		return "the account asked to sign in again; sign in on the fleet screen first."
	case strings.Contains(r, "signed out"):
		return "the account is signed out; sign in on the fleet screen first."
	case strings.Contains(r, "verification"):
		return "the account stopped on a verification step; check it on the fleet screen first."
	case strings.Contains(r, "warning"):
		return "the account stopped after an unusual-activity warning."
	case strings.Contains(r, "page changed"):
		return "the account stopped because a page layout was not recognised."
	case strings.Contains(r, "fleet cannot be reached"):
		return "the fleet cannot be reached right now."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		return "no " + networkName(network) + " account is set up yet."
	default:
		return "the account is not live yet."
	}
}

func (s *Server) todaysBrowserSends(ctx context.Context, network string, now time.Time) (map[string]int, error) {
	start := dayStart(now)
	rows, err := s.d.DB.QueryContext(ctx, `SELECT action, COUNT(*) FROM send_ledger
		WHERE channel = ? AND post_target_id IS NULL AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL
		GROUP BY action`, network, store.Ms(start), store.Ms(start.AddDate(0, 0, 1)))
	if err != nil {
		return nil, fmt.Errorf("counting today's %s sends: %w", network, err)
	}
	defer rows.Close()
	used := map[string]int{}
	for rows.Next() {
		var action string
		var n int
		if err := rows.Scan(&action, &n); err != nil {
			return nil, fmt.Errorf("counting today's %s sends: %w", network, err)
		}
		used[action] = n
	}
	return used, rows.Err()
}

func (s *Server) waitingSocialDrafts(ctx context.Context, network string, now time.Time) (int, error) {
	var n int
	err := s.d.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT ai.id) FROM approval_items ai
		JOIN approval_messages am ON am.item_id = ai.id
		JOIN messages m ON m.id = am.message_id
		WHERE ai.kind = 'social' AND m.channel = ?
		  AND (ai.status = 'pending' OR (ai.status = 'snoozed' AND ai.snoozed_until <= ?))`,
		network, store.Ms(now)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting waiting %s drafts: %w", network, err)
	}
	return n, nil
}
