package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// browserChannel is one network this agent acts on through its browser
// environment. Tones are a Pill's: "positive", "negative", "warning" or
// "neutral".
type browserChannel struct {
	Network       string          `json:"network"`
	Label         string          `json:"label"`
	HeadPill      string          `json:"head_pill"`
	HeadTone      string          `json:"head_tone"`
	ChannelPill   string          `json:"channel_pill"`
	ChannelTone   string          `json:"channel_tone"`
	Shared        bool            `json:"shared"`
	HasAccount    bool            `json:"has_account"`
	StateLabel    string          `json:"state_label"`
	StateTone     string          `json:"state_tone"`
	Summary       string          `json:"summary"`
	LastInboxRead string          `json:"last_inbox_read"`
	WaitingDrafts int             `json:"waiting_drafts"`
	CanTurnOn     bool            `json:"can_turn_on"`
	Actions       []browserAction `json:"actions"`
}

type browserAction struct {
	Label string `json:"label"`
	Note  string `json:"note"`
	Used  int    `json:"used"`
	Cap   int    `json:"cap"`
}

var browserActionsMeta = []struct{ action, label, note string }{
	{"comment", "Comments", "On matching posts after your approval"},
	{"connect", "Connection requests", "With a plain-text note naming the post or reply"},
	{"message", "Messages", "Only after an accepted request or a message to you"},
}

func browserFor(svc app.Services, name string) *browser.Channel {
	for _, bc := range svc.Browsers {
		if bc != nil && bc.Name() == name {
			return bc
		}
	}
	return nil
}

// publisherOnly reports whether network reaches this agent only through its
// publisher: the agent uses no browser environment, or its environment holds
// no account there. The publisher and the browser share the network's guard
// state, so Resume then goes through the publisher; a browser account that is
// there keeps its own refusal, and browser actions check their account anyway.
func publisherOnly(ctx context.Context, svc app.Services, network string) bool {
	accounts, err := svc.Fleet.Accounts(ctx)
	if errors.Is(err, fleetclient.ErrNoEnvironment) {
		return true
	}
	return err == nil && !slices.ContainsFunc(accounts, func(a fleetclient.Account) bool { return a.Network == network })
}

// browserResumeRefusal says why bc cannot be turned on: its account is not
// live. "" means it can.
func browserResumeRefusal(ctx context.Context, bc *browser.Channel) string {
	if h := bc.Health(ctx); h.Status != "ok" {
		return networkLabel(bc.Name()) + " was not turned on: " + browserRefusalText(bc.Name(), h)
	}
	return ""
}

func addBrowserChannels(ctx context.Context, svc app.Services, v *channelsView, oc ownerClock) error {
	byNet := map[string]fleetclient.Account{}
	if accounts, err := svc.Fleet.Accounts(ctx); err == nil {
		for _, a := range accounts {
			byNet[a.Network] = a
		}
	}
	var cursors map[string]time.Time
	// The cursors only date the last inbox read; a missing one shows nothing.
	_ = svc.Settings.Get(ctx, "browser_cursors", &cursors)
	for _, bc := range svc.Browsers {
		if bc == nil {
			continue
		}
		var acc *fleetclient.Account
		if a, ok := byNet[bc.Name()]; ok {
			acc = &a
		}
		bv, err := readBrowserChannel(ctx, svc, bc, acc, oc)
		if err != nil {
			return err
		}
		if c := cursors[bc.Name()]; !c.IsZero() {
			bv.LastInboxRead = oc.when(c)
		}
		v.BrowserChannels = append(v.BrowserChannels, bv)
	}
	return nil
}

func readBrowserChannel(ctx context.Context, svc app.Services, bc *browser.Channel, acc *fleetclient.Account,
	oc ownerClock) (browserChannel, error) {
	net := bc.Name()
	st, err := svc.Guard.ChannelState(ctx, net)
	if err != nil {
		return browserChannel{}, err
	}
	bv := describeBrowserState(net, st, bc.Health(ctx), acc)
	used, err := todaysBrowserSends(ctx, svc, net, oc)
	if err != nil {
		return browserChannel{}, err
	}
	for _, m := range browserActionsMeta {
		limit, _, err := svc.Guard.EffectiveCap(ctx, net, m.action)
		if err != nil {
			return browserChannel{}, err
		}
		bv.Actions = append(bv.Actions, browserAction{Label: m.label, Note: m.note, Used: used[m.action], Cap: limit})
	}
	bv.WaitingDrafts, err = waitingSocialDrafts(ctx, svc, net, oc)
	return bv, err
}

func describeBrowserState(net string, st safety.State, h channel.Health, acc *fleetclient.Account) browserChannel {
	label := networkLabel(net)
	bv := browserChannel{Network: net, Label: label, HeadTone: "neutral", ChannelTone: "neutral", StateTone: "neutral"}
	if acc != nil {
		bv.Shared = acc.Shared
	}
	const sharing = " Because the browser is shared with another agent, they take turns one action at a time and share the account's daily ramp"
	switch h.Status {
	case "ok":
		bv.HasAccount = true
		bv.HeadPill, bv.HeadTone = "Account: Live", "positive"
		bv.StateLabel, bv.StateTone = "Live", "positive"
		if st.Status == "ok" {
			bv.ChannelPill, bv.ChannelTone = "Working", "positive"
			bv.Summary = "Sending approved " + label + " actions within your caps and working hours."
			if bv.Shared {
				bv.Summary += sharing + "."
			}
			return bv
		}
		bv.ChannelPill = "Paused on this agent"
		bv.CanTurnOn = true
		bv.Summary = "The " + label + " account in this agent's browser is live, so you can switch this channel on."
		if bv.Shared {
			bv.Summary += sharing + ", on top of this agent's own caps below."
		}
	case "stopped":
		describeStoppedBrowser(&bv, label, h, acc)
	default:
		describeDisabledBrowser(&bv, label, h, acc)
	}
	return bv
}

func describeStoppedBrowser(bv *browserChannel, label string, h channel.Health, acc *fleetclient.Account) {
	r := strings.ToLower(h.Reason)
	reason := ""
	if acc != nil {
		reason = acc.Reason
	}
	bv.HeadTone, bv.StateTone = "negative", "negative"
	if strings.Contains(r, "fleet cannot answer") {
		bv.HeadPill, bv.StateLabel = "Browser service unreachable", "Browser service unreachable"
		bv.Summary = "The browser service cannot answer right now, so no browser actions can run."
		return
	}
	bv.HasAccount = true
	switch {
	case reason == "login" || strings.Contains(r, "signed out; sign in again"):
		bv.StateLabel = "Stopped: asked to sign in again"
		bv.Summary = label + " asked to sign in again. Sign in through the browser's remote view on the Browsers screen, then run the sign-in check."
	case reason == "verification" || strings.Contains(r, "verification"):
		bv.StateLabel = "Stopped: asked for a verification step"
		bv.Summary = label + " asked for a verification check. Outreach stopped at once; complete it in the browser's remote view on the Browsers screen, then run the sign-in check."
	case reason == "warning" || strings.Contains(r, "warning"):
		bv.StateLabel = "Stopped: showed an unusual-activity warning"
		bv.Summary = label + " showed an unusual-activity warning. Outreach stopped the account at once; check it in the browser's remote view on the Browsers screen."
	case reason == "page_changed" || strings.Contains(r, "page changed"):
		bv.StateLabel = "Stopped: page layout was not recognised"
		bv.Summary = label + " changed a page layout so Outreach could not recognise it safely, and stopped at once."
	default:
		bv.StateLabel = "Stopped"
		bv.Summary = label + " is stopped on the Browsers screen."
	}
	bv.HeadPill = bv.StateLabel
}

func describeDisabledBrowser(bv *browserChannel, label string, h channel.Health, acc *fleetclient.Account) {
	r := strings.ToLower(h.Reason)
	state := ""
	if acc != nil {
		state = acc.State
	}
	switch {
	case strings.Contains(r, "no browser environment"):
		bv.HeadPill, bv.StateLabel = "No browser", "No browser"
		bv.Summary = "This agent uses no browser yet. Give it one on the Browsers screen."
	case state == "read_only" || strings.Contains(r, "read-only"):
		bv.HasAccount = true
		bv.HeadPill, bv.StateLabel = "Reading only", "Reading only"
		bv.Summary = "Searches posts and reads replies only. Press Go live on the Browsers screen when you are ready for actions."
	case state == "signed_out" || strings.Contains(r, "signed out"):
		bv.HasAccount = true
		bv.HeadPill, bv.StateLabel = "Signed out", "Signed out"
		bv.Summary = "Neither reading nor sending runs yet. Sign in through the browser's remote view on the Browsers screen and run the sign-in check."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		bv.HeadPill, bv.StateLabel = "Not set up", "Not set up"
		bv.Summary = "No " + label + " account is set up in this agent's browser yet. Add it on the Browsers screen."
	default:
		bv.HeadPill, bv.StateLabel = "Off", "Off"
		bv.Summary = label + " is not live yet on the Browsers screen."
	}
}

func browserRefusalText(network string, h channel.Health) string {
	r := strings.ToLower(h.Reason)
	switch {
	case strings.Contains(r, "no browser environment"):
		return "this agent uses no browser yet."
	case strings.Contains(r, "read-only"):
		return "the account is reading only; press Go live on the Browsers screen first."
	case strings.Contains(r, "signed out; sign in again"):
		return "the account asked to sign in again; sign in on the Browsers screen first."
	case strings.Contains(r, "signed out"):
		return "the account is signed out; sign in on the Browsers screen first."
	case strings.Contains(r, "verification"):
		return "the account stopped on a verification step; check it on the Browsers screen first."
	case strings.Contains(r, "warning"):
		return "the account stopped after an unusual-activity warning."
	case strings.Contains(r, "page changed"):
		return "the account stopped because a page layout was not recognised."
	case strings.Contains(r, "fleet cannot answer"):
		return "the browser service cannot answer right now."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		return "no " + networkLabel(network) + " account is set up yet."
	default:
		return "the account is not live yet."
	}
}

func todaysBrowserSends(ctx context.Context, svc app.Services, network string, oc ownerClock) (map[string]int, error) {
	start := oc.dayStart()
	rows, err := svc.DB.QueryContext(ctx, `SELECT action, COUNT(*) FROM send_ledger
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

func waitingSocialDrafts(ctx context.Context, svc app.Services, network string, oc ownerClock) (int, error) {
	var n int
	err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT ai.id) FROM approval_items ai
		JOIN approval_messages am ON am.item_id = ai.id
		JOIN messages m ON m.id = am.message_id
		WHERE ai.kind = 'social' AND m.channel = ?
		  AND (ai.status = 'pending' OR (ai.status = 'snoozed' AND ai.snoozed_until <= ?))`,
		network, store.Ms(oc.now)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting waiting %s drafts: %w", network, err)
	}
	return n, nil
}
