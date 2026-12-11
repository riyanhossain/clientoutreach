package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// socialNetworkRow is one network this agent publishes posts to.
type socialNetworkRow struct {
	Network     string `json:"network"`
	Label       string `json:"label"`
	Pill        string `json:"pill"`
	Tone        string `json:"tone"`
	Note        string `json:"note"`
	Sent        int    `json:"sent"`
	Cap         int    `json:"cap"`
	CanResume   bool   `json:"can_resume"`
	ActionLabel string `json:"action_label"`
}

// publisherRefusal says why the social network name cannot be resumed: no
// publisher, or its account there is not ready. "" means it can.
func publisherRefusal(ctx context.Context, svc app.Services, name string) string {
	pub := svc.Publishers[name]
	if pub == nil {
		return networkLabel(name) + " was not resumed: publishing is not set up."
	}
	if h := pub.Health(ctx); h.Status != "ok" {
		return networkLabel(name) + " was not resumed: " + publisherProblem(name, h)
	}
	return ""
}

func addSocialNetworks(ctx context.Context, svc app.Services, v *channelsView, oc ownerClock) error {
	nets, err := svc.Settings.PublishNetworks(ctx)
	if err != nil {
		return err
	}
	v.ShowSocial = len(nets) > 0 || svc.PostizAPI != ""
	if len(nets) == 0 {
		return nil
	}
	sent, err := todaysPostsByNetwork(ctx, svc, oc)
	if err != nil {
		return err
	}
	for _, net := range nets {
		st, err := svc.Guard.ChannelState(ctx, net)
		if err != nil {
			return err
		}
		capPerDay, _, err := svc.Guard.EffectiveCap(ctx, net, "post")
		if err != nil {
			return err
		}
		h := channel.Health{Status: "disabled", Reason: "no Postiz key is set"}
		if pub := svc.Publishers[net]; pub != nil {
			h = pub.Health(ctx)
		}
		v.Networks = append(v.Networks, socialRow(net, st, h, sent[net], capPerDay, oc))
		v.PostsToday += sent[net]
	}
	return nil
}

func todaysPostsByNetwork(ctx context.Context, svc app.Services, oc ownerClock) (map[string]int, error) {
	start := oc.dayStart()
	rows, err := svc.DB.QueryContext(ctx, `SELECT channel, COUNT(*) FROM send_ledger
		WHERE action = 'post' AND intent_at >= ? AND intent_at < ? AND failed_at IS NULL GROUP BY channel`,
		store.Ms(start), store.Ms(start.AddDate(0, 0, 1)))
	if err != nil {
		return nil, fmt.Errorf("counting today's posts: %w", err)
	}
	defer rows.Close()
	sent := map[string]int{}
	for rows.Next() {
		var net string
		var n int
		if err := rows.Scan(&net, &n); err != nil {
			return nil, fmt.Errorf("counting today's posts: %w", err)
		}
		sent[net] = n
	}
	return sent, rows.Err()
}

func socialRow(net string, st safety.State, h channel.Health, sent, capPerDay int, oc ownerClock) socialNetworkRow {
	row := socialNetworkRow{Network: net, Label: networkLabel(net), Sent: sent, Cap: capPerDay, Tone: "neutral"}
	health := publisherProblem(net, h)
	switch st.Status {
	case "ok":
		row.Pill, row.Tone = "Working", "positive"
		row.Note = "Ready; no posts handed over yet"
		if !st.LastSuccess.IsZero() {
			row.Note = "Last post handed over " + oc.when(st.LastSuccess)
		}
		if h.Status != "ok" {
			row.Pill, row.Tone, row.Note = "Needs attention", "warning", health
		}
	case "stopped":
		row.Pill, row.Tone = "Stopped", "negative"
		row.Note = postStopText(net, st.Reason)
		row.CanResume, row.ActionLabel = true, "Resume"
	default:
		row.Pill, row.Note = "Off", health
		if h.Status == "ok" {
			row.Note = "Connected in the publisher. Turn on when ready to publish."
		}
		row.CanResume, row.ActionLabel = true, "Turn on"
	}
	return row
}

// postStopText turns a network's stop reason into plain words, never
// showing an internal code.
func postStopText(network, reason string) string {
	name := networkLabel(network)
	switch reason {
	case "reconnect_needed":
		return "Account needs signing in again. Sign in to " + name + " again in the publisher, then press Resume."
	case "publish_refused":
		return "The publisher refused a post. Check the " + name + " account in the publisher, then press Resume."
	case "publish_failed":
		return "A post failed on " + name + ". Check the reason on Posts, then press Resume."
	case "":
		return name + " is stopped."
	default:
		return reason
	}
}

// publisherProblem turns a publisher's Health into plain words, never naming
// an internal service.
func publisherProblem(network string, h channel.Health) string {
	name := networkLabel(network)
	r := strings.ToLower(h.Reason)
	switch {
	case h.Status == "ok":
		return ""
	case strings.Contains(r, "no postiz key"):
		return "No publisher key is set. Add it under Publishing on the Connections screen."
	case strings.Contains(r, "disabled"):
		return "The " + name + " account is disabled in the publisher. Sign in again there."
	case strings.Contains(r, "more than one"):
		return "More than one " + name + " account is connected in the publisher. Keep only one there."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		return "No " + name + " account is connected in the publisher."
	case h.Reason == "":
		return "The publisher is not ready for " + name + "."
	default:
		return "The publisher could not be reached. Check that publishing is on, on the Publishing screen."
	}
}
