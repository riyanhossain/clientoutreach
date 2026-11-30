package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const recentPostWeeks = 8

type postsView struct {
	Notice          string
	SubtitleBold    string
	SubtitleRest    string
	WaitingCount    int
	UpcomingCount   int
	PastCount       int
	WaitingWeeks    []postWeekGroup
	Upcoming        []postCard
	UpcomingWeekLbl string
	Past            []postCard
	HasNetworks     bool
}

type postWeekGroup struct {
	WeekOf       string // YYYY-MM-DD Monday
	WeekLabel    string // "Mon 7 Dec"
	ReadyCount   int
	BlockedCount int
	Posts        []postCard
}

type postCard struct {
	ID         int64
	When       string
	Status     string // "draft", "approved", "rejected", "cancelled"
	Badge      string
	BadgeClass string
	Edited     bool
	Editing    bool
	Locked     bool // true once any target left waiting
	Ready      bool
	Body       string
	Problems   []string
	Missing    []string
	Reason     string // rejection or cancellation note
	WidthPct   int
	OverLimit  bool
	Lengths    []networkLength
	Targets    []postTargetView
}

type networkLength struct {
	Label string
	Count int
	Limit int
	Over  bool
}

type postTargetView struct {
	Network   string
	Label     string
	Status    string
	Pill      string
	PillClass string
	Note      string
	URL       string // empty unless valid http or https
	URLLabel  string
	Error     string
	At        string
}

func (s *Server) postsPage(w http.ResponseWriter, r *http.Request) {
	editID, _ := strconv.ParseInt(r.URL.Query().Get("edit"), 10, 64)
	s.renderPosts(w, r, editID, "")
}

func (s *Server) renderPosts(w http.ResponseWriter, r *http.Request, editID int64, notice string) {
	v, err := s.buildPostsView(r.Context(), editID, notice)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "posts/posts", v)
}

func (s *Server) buildPostsView(ctx context.Context, editID int64, notice string) (postsView, error) {
	now, err := s.now(ctx)
	if err != nil {
		return postsView{}, err
	}
	profile, err := s.d.Settings.Profile(ctx)
	if err != nil {
		return postsView{}, err
	}
	paused, err := s.d.Settings.Paused(ctx)
	if err != nil {
		return postsView{}, err
	}
	networks, err := s.d.Settings.PublishNetworks(ctx)
	if err != nil {
		return postsView{}, err
	}
	v := postsView{Notice: notice, HasNetworks: len(networks) > 0}
	if s.d.Posts == nil {
		fillPostsSubtitle(&v)
		return v, nil
	}
	netStates, err := s.socialChannelStates(ctx)
	if err != nil {
		return postsView{}, err
	}
	if err := s.fillWaitingPosts(ctx, &v, profile, now, editID); err != nil {
		return postsView{}, err
	}
	if err := s.fillDecidedPosts(ctx, &v, netStates, paused, now, editID); err != nil {
		return postsView{}, err
	}
	fillPostsSubtitle(&v)
	return v, nil
}

func (s *Server) socialChannelStates(ctx context.Context) (map[string]safety.State, error) {
	states := map[string]safety.State{}
	if s.d.Guard == nil {
		return states, nil
	}
	for _, n := range settings.SocialNetworks() {
		st, err := s.d.Guard.ChannelState(ctx, n)
		if err != nil {
			return nil, err
		}
		states[n] = st
	}
	return states, nil
}

func (s *Server) fillWaitingPosts(ctx context.Context, v *postsView, profile settings.OwnerProfile, now time.Time, editID int64) error {
	pending, err := s.d.Posts.Pending(ctx)
	if err != nil {
		return err
	}
	v.WaitingCount = len(pending)
	for _, p := range pending {
		_, targets, err := s.d.Posts.Get(ctx, p.ID)
		if err != nil {
			return err
		}
		card := buildDraftCard(p, targets, profile, now, editID == p.ID)
		if n := len(v.WaitingWeeks); n == 0 || v.WaitingWeeks[n-1].WeekOf != p.WeekOf {
			v.WaitingWeeks = append(v.WaitingWeeks, postWeekGroup{
				WeekOf:    p.WeekOf,
				WeekLabel: formatWeekLabel(p.WeekOf),
			})
		}
		g := &v.WaitingWeeks[len(v.WaitingWeeks)-1]
		g.Posts = append(g.Posts, card)
		if card.Ready {
			g.ReadyCount++
		} else {
			g.BlockedCount++
		}
	}
	return nil
}

func (s *Server) fillDecidedPosts(ctx context.Context, v *postsView, netStates map[string]safety.State, paused bool, now time.Time, editID int64) error {
	weeks, err := s.decidedWeeks(ctx)
	if err != nil {
		return err
	}
	reasons, err := s.postReasons(ctx)
	if err != nil {
		return err
	}
	var upcomingWeeks []string
	for _, w := range weeks {
		list, err := s.d.Posts.Week(ctx, w)
		if err != nil {
			return err
		}
		for _, p := range list {
			if p.Status == "draft" {
				continue
			}
			_, targets, err := s.d.Posts.Get(ctx, p.ID)
			if err != nil {
				return err
			}
			if p.Status == "approved" && hasActiveTarget(targets) {
				v.Upcoming = append(v.Upcoming, buildUpcomingCard(p, targets, netStates, paused, now, editID == p.ID))
				if !slices.Contains(upcomingWeeks, p.WeekOf) {
					upcomingWeeks = append(upcomingWeeks, p.WeekOf)
				}
			} else {
				v.Past = append(v.Past, buildPastCard(p, targets, reasons[p.ID], now))
			}
		}
	}
	slices.Reverse(v.Past)
	v.UpcomingCount = len(v.Upcoming)
	v.PastCount = len(v.Past)
	if len(upcomingWeeks) == 1 {
		v.UpcomingWeekLbl = "Week of " + formatWeekLabel(upcomingWeeks[0])
	} else if len(upcomingWeeks) > 1 {
		v.UpcomingWeekLbl = fmt.Sprintf("%d weeks", len(upcomingWeeks))
	}
	return nil
}

func (s *Server) decidedWeeks(ctx context.Context) ([]string, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT DISTINCT week_of FROM posts
		WHERE status != 'draft' ORDER BY week_of DESC LIMIT ?`, recentPostWeeks)
	if err != nil {
		return nil, fmt.Errorf("listing post weeks: %w", err)
	}
	defer rows.Close()
	var weeks []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, fmt.Errorf("scanning post week: %w", err)
		}
		weeks = append(weeks, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading post weeks: %w", err)
	}
	slices.Reverse(weeks)
	return weeks, nil
}

func (s *Server) postReasons(ctx context.Context) (map[int64]string, error) {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT reason, detail_json FROM actions
		WHERE type IN ('post.rejected', 'post.cancelled') ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("reading post decision reasons: %w", err)
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var reason, detailJSON string
		if err := rows.Scan(&reason, &detailJSON); err != nil {
			return nil, fmt.Errorf("scanning post decision reason: %w", err)
		}
		var d struct {
			PostID int64 `json:"post_id"`
		}
		if json.Unmarshal([]byte(detailJSON), &d) == nil && d.PostID != 0 {
			out[d.PostID] = reason
		}
	}
	return out, rows.Err()
}

func fillPostsSubtitle(v *postsView) {
	if v.WaitingCount == 0 {
		if !v.HasNetworks {
			v.SubtitleBold = "No social networks are chosen yet."
			v.SubtitleRest = "Choose your networks on Publishing settings so the bot can draft weekly posts."
			return
		}
		v.SubtitleBold = "No posts waiting for you."
		v.SubtitleRest = "Weekly batches appear here before anything goes out."
		return
	}
	ready, blocked := 0, 0
	for _, g := range v.WaitingWeeks {
		ready += g.ReadyCount
		blocked += g.BlockedCount
	}
	verb := "are"
	if v.WaitingCount == 1 {
		verb = "is"
	}
	if len(v.WaitingWeeks) == 1 {
		v.SubtitleBold = fmt.Sprintf("%s for the week of %s %s waiting for you.",
			count(v.WaitingCount, "post", "posts"), v.WaitingWeeks[0].WeekLabel, verb)
	} else {
		v.SubtitleBold = fmt.Sprintf("%s across %d weeks %s waiting for you.",
			count(v.WaitingCount, "post", "posts"), len(v.WaitingWeeks), verb)
	}
	readyPhrase := fmt.Sprintf("%d are ready to approve", ready)
	if ready == 1 {
		readyPhrase = "1 is ready to approve"
	}
	blockedPhrase := fmt.Sprintf("%d need an edit or rejection first", blocked)
	if blocked == 1 {
		blockedPhrase = "1 needs an edit or rejection first"
	}
	switch {
	case blocked == 0:
		v.SubtitleRest = readyPhrase + "."
	case ready == 0:
		v.SubtitleRest = blockedPhrase + "."
	default:
		v.SubtitleRest = readyPhrase + "; " + blockedPhrase + "."
	}
}

func buildDraftCard(p posts.Post, targets []posts.Target, profile settings.OwnerProfile, now time.Time, editing bool) postCard {
	problems := posts.Validate(p.Body, p.Networks, profile)
	ready := len(problems) == 0 && len(p.Missing) == 0
	badge, cls := "Ready to approve", "pos"
	switch {
	case len(problems) > 0:
		badge, cls = "Needs fixing", "neg"
	case len(p.Missing) > 0:
		badge, cls = "Missing fact", "warn"
	}
	missing := make([]string, len(p.Missing))
	for i, m := range p.Missing {
		missing[i] = ensureSentence(m)
	}
	card := postCard{
		ID: p.ID, When: formatPostWhen(p.ScheduledAt, now), Status: p.Status,
		Badge: badge, BadgeClass: cls, Edited: p.OriginalBody != "",
		Editing: editing, Ready: ready, Body: p.Body, Problems: problems, Missing: missing,
	}
	fillLengthBar(&card, p.Body, p.Networks)
	for _, tg := range targets {
		lbl, pcls := targetStatusPill(tg.Status)
		card.Targets = append(card.Targets, postTargetView{
			Network: tg.Network, Label: networkName(tg.Network), Status: tg.Status, Pill: lbl, PillClass: pcls,
		})
	}
	return card
}

func buildUpcomingCard(p posts.Post, targets []posts.Target, netStates map[string]safety.State, paused bool, now time.Time, editing bool) postCard {
	locked := anyTargetLeftWaiting(targets)
	card := postCard{
		ID: p.ID, When: formatPostWhen(p.ScheduledAt, now), Status: p.Status,
		Badge: "Approved", BadgeClass: "pos", Edited: p.OriginalBody != "",
		Editing: editing && !locked, Locked: locked, Body: p.Body,
	}
	fillLengthBar(&card, p.Body, p.Networks)
	for _, tg := range targets {
		lbl, pcls := targetStatusPill(tg.Status)
		card.Targets = append(card.Targets, postTargetView{
			Network: tg.Network, Label: networkName(tg.Network), Status: tg.Status,
			Pill: lbl, PillClass: pcls, Note: upcomingTargetNote(tg, p, netStates[tg.Network], paused, now),
		})
	}
	return card
}

func buildPastCard(p posts.Post, targets []posts.Target, reason string, now time.Time) postCard {
	badge, cls := postStatusPill(p.Status)
	card := postCard{
		ID: p.ID, When: formatPostWhen(p.ScheduledAt, now), Status: p.Status,
		Badge: badge, BadgeClass: cls, Body: p.Body, Reason: pastPostReason(p, reason, now),
	}
	for _, tg := range targets {
		lbl, pcls := targetStatusPill(tg.Status)
		tv := postTargetView{
			Network: tg.Network, Label: networkName(tg.Network), Status: tg.Status,
			Pill: lbl, PillClass: pcls, Error: tg.Error,
		}
		if tg.Status == "published" {
			if safe := safePublishedURL(tg.URL); safe != "" {
				tv.URL = safe
				tv.URLLabel = shortURL(safe)
			}
			if !tg.PublishedAt.IsZero() {
				tv.At = when(tg.PublishedAt, now)
			}
		}
		card.Targets = append(card.Targets, tv)
	}
	return card
}
