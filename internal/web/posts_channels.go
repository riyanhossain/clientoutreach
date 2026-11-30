package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

type socialNetworkRow struct {
	Network   string
	Label     string
	Pill      string
	PillClass string
	Note      string
	Health    string
	Sent, Cap int
	CanResume bool
	ActionLbl string
}

func (s *Server) resumeSocialNetwork(w http.ResponseWriter, r *http.Request, name string) {
	var pub channel.Publisher
	if s.d.Publishers != nil {
		pub = s.d.Publishers[name]
	}
	if pub == nil {
		s.renderChannels(w, r, &healthResult{Message: networkName(name) + " was not resumed: publishing is not set up."})
		return
	}
	if h := pub.Health(r.Context()); h.Status != "ok" {
		s.renderChannels(w, r, &healthResult{Message: networkName(name) + " was not resumed: " + publisherHealthText(name, h)})
		return
	}
	if err := s.d.Guard.ResumeChannel(r.Context(), name); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

func (s *Server) resolvePostSent(w http.ResponseWriter, r *http.Request, e safety.LedgerEntry) {
	if s.d.Posts == nil {
		s.fail(w, r, fmt.Errorf("posts service is not configured"))
		return
	}
	ctx := r.Context()
	if err := s.d.Guard.Confirm(ctx, e.ID, ""); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.d.Posts.MarkHandedOver(ctx, e.PostTargetID, ""); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

func (s *Server) resolvePostNotSent(w http.ResponseWriter, r *http.Request, e safety.LedgerEntry) {
	if s.d.Posts == nil {
		s.fail(w, r, fmt.Errorf("posts service is not configured"))
		return
	}
	ctx := r.Context()
	if err := s.d.Guard.Fail(ctx, e.ID, "the owner found it did not go out"); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.d.Posts.Requeue(ctx, e.PostTargetID); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/channels", http.StatusSeeOther)
}

func (s *Server) addSocialNetworks(ctx context.Context, v *channelsView, now time.Time) error {
	nets, err := s.d.Settings.PublishNetworks(ctx)
	if err != nil {
		return err
	}
	v.ShowSocial = len(nets) > 0 || s.d.PostizAPI != ""
	if len(nets) == 0 {
		return nil
	}
	sent, err := s.todaysPostsByNetwork(ctx, now)
	if err != nil {
		return err
	}
	for _, net := range nets {
		st, err := s.d.Guard.ChannelState(ctx, net)
		if err != nil {
			return err
		}
		capPerDay, _, err := s.d.Guard.EffectiveCap(ctx, net, "post")
		if err != nil {
			return err
		}
		h := channel.Health{Status: "disabled", Reason: "no Postiz key is set"}
		if s.d.Publishers != nil && s.d.Publishers[net] != nil {
			h = s.d.Publishers[net].Health(ctx)
		}
		v.Networks = append(v.Networks, buildSocialNetworkRow(net, st, h, sent[net], capPerDay, now))
		v.PostsToday += sent[net]
	}
	return nil
}

func (s *Server) todaysPostsByNetwork(ctx context.Context, now time.Time) (map[string]int, error) {
	start := dayStart(now)
	rows, err := s.d.DB.QueryContext(ctx, `SELECT channel, COUNT(*) FROM send_ledger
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

func buildSocialNetworkRow(net string, st safety.State, h channel.Health, sent, capPerDay int, now time.Time) socialNetworkRow {
	row := socialNetworkRow{
		Network: net, Label: networkName(net), Sent: sent, Cap: capPerDay, Health: publisherHealthText(net, h),
	}
	switch st.Status {
	case "ok":
		row.Pill, row.PillClass = "Working", "pos"
		if !st.LastSuccess.IsZero() {
			row.Note = "Last post handed over " + when(st.LastSuccess, now)
		} else {
			row.Note = "Ready; no posts handed over yet"
		}
		if h.Status != "ok" {
			row.Pill, row.PillClass = "Needs attention", "warn"
			row.Note = row.Health
		}
	case "stopped":
		row.Pill, row.PillClass = "Stopped", "neg"
		row.Note = stopReasonText(net, st.Reason)
		row.CanResume, row.ActionLbl = true, "Resume"
	default:
		row.Pill, row.PillClass = "Off", ""
		if h.Status == "ok" {
			row.Note = "Connected in the publisher. Turn on when ready to publish."
		} else {
			row.Note = row.Health
		}
		row.CanResume, row.ActionLbl = true, "Turn on"
	}
	return row
}

func (s *Server) unresolvedPostRow(ctx context.Context, e safety.LedgerEntry, now time.Time) (unresolvedRow, error) {
	var postID int64
	var network string
	if err := s.d.DB.QueryRowContext(ctx, `SELECT post_id, network FROM post_targets WHERE id = ?`, e.PostTargetID).
		Scan(&postID, &network); err != nil {
		return unresolvedRow{}, fmt.Errorf("reading post target %d: %w", e.PostTargetID, err)
	}
	var body string
	if s.d.Posts != nil {
		p, _, err := s.d.Posts.Get(ctx, postID)
		if err != nil {
			return unresolvedRow{}, err
		}
		body = p.Body
	} else if err := s.d.DB.QueryRowContext(ctx, `SELECT body FROM posts WHERE id = ?`, postID).Scan(&body); err != nil {
		return unresolvedRow{}, fmt.Errorf("reading post %d: %w", postID, err)
	}
	return unresolvedRow{
		ID: e.ID, IsPost: true, Network: networkName(network),
		Excerpt: postExcerpt(body, 90), At: when(e.IntentAt, now),
	}, nil
}
