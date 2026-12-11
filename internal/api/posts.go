package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

type postsWeekResponse struct {
	Week          string            `json:"week"`
	Paused        bool              `json:"paused"`
	Networks      []string          `json:"networks"`
	NetworkStates map[string]string `json:"network_states"`
	Posts         []postResponse    `json:"posts"`
}

type postLengthResponse struct {
	Network string `json:"network"`
	Count   int    `json:"count"`
	Limit   int    `json:"limit"`
	Over    bool   `json:"over"`
}

type postResponse struct {
	ID           int64                `json:"id"`
	WeekOf       string               `json:"week_of"`
	Body         string               `json:"body"`
	OriginalBody string               `json:"original_body,omitempty"`
	Status       string               `json:"status"`
	ScheduledAt  time.Time            `json:"scheduled_at"`
	DecidedAt    *time.Time           `json:"decided_at,omitempty"`
	Missing      []string             `json:"missing"`
	Problems     []string             `json:"problems"`
	Lengths      []postLengthResponse `json:"lengths"`
	WidthPercent int                  `json:"width_percent"`
	OverLimit    bool                 `json:"over_limit"`
	Reason       string               `json:"reason,omitempty"`
	Targets      []postTargetResponse `json:"targets"`
}

type postTargetResponse struct {
	ID          int64      `json:"id"`
	Network     string     `json:"network"`
	Status      string     `json:"status"`
	URL         string     `json:"url,omitempty"`
	Error       string     `json:"error,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (s *server) postsWeek(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	week := r.URL.Query().Get("week")
	if !validPostWeek(week) {
		badRequest(w, "invalid_week", "Choose a week that starts on a Monday.")
		return
	}
	if svc.Posts == nil {
		internalError(w, r, errors.New("posts service is not configured"))
		return
	}
	out, err := buildPostsWeek(r.Context(), svc, week)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func buildPostsWeek(ctx context.Context, svc app.Services, week string) (postsWeekResponse, error) {
	profile, err := svc.Settings.Profile(ctx)
	if err != nil {
		return postsWeekResponse{}, err
	}
	paused, err := svc.Settings.Paused(ctx)
	if err != nil {
		return postsWeekResponse{}, err
	}
	networks, err := svc.Settings.PublishNetworks(ctx)
	if err != nil {
		return postsWeekResponse{}, err
	}
	weekPosts, err := svc.Posts.Week(ctx, week)
	if err != nil {
		return postsWeekResponse{}, err
	}
	reasons, err := postDecisionReasons(ctx, svc, weekPosts)
	if err != nil {
		return postsWeekResponse{}, err
	}
	out := postsWeekResponse{
		Week: week, Paused: paused, Networks: append([]string{}, networks...), NetworkStates: map[string]string{},
		Posts: make([]postResponse, 0, len(weekPosts)),
	}
	for _, post := range weekPosts {
		item, err := buildPostResponse(ctx, svc, post, profile, reasons[post.ID], out.NetworkStates)
		if err != nil {
			return postsWeekResponse{}, err
		}
		out.Posts = append(out.Posts, item)
	}
	return out, nil
}

func buildPostResponse(ctx context.Context, svc app.Services, post posts.Post, profile settings.OwnerProfile,
	reason string, networkStates map[string]string) (postResponse, error) {
	_, targets, err := svc.Posts.Get(ctx, post.ID)
	if err != nil {
		return postResponse{}, err
	}
	lengths, widthPercent, overLimit := postLengths(post.Body, post.Networks)
	item := postResponse{
		ID: post.ID, WeekOf: post.WeekOf, Body: post.Body, OriginalBody: post.OriginalBody,
		Status: post.Status, ScheduledAt: post.ScheduledAt,
		Missing:  append([]string{}, post.Missing...),
		Problems: append([]string{}, posts.Validate(post.Body, post.Networks, profile)...),
		Lengths:  lengths, WidthPercent: widthPercent, OverLimit: overLimit, Reason: reason,
		Targets: make([]postTargetResponse, 0, len(targets)),
	}
	if !post.DecidedAt.IsZero() {
		at := post.DecidedAt
		item.DecidedAt = &at
	}
	for _, target := range targets {
		if _, found := networkStates[target.Network]; !found {
			status := "disabled"
			if svc.Guard != nil {
				state, err := svc.Guard.ChannelState(ctx, target.Network)
				if err != nil {
					return postResponse{}, err
				}
				status = state.Status
			}
			networkStates[target.Network] = status
		}
		targetItem := postTargetResponse{
			ID: target.ID, Network: target.Network, Status: target.Status,
			URL: safePostURL(target.URL), Error: target.Error, UpdatedAt: target.UpdatedAt,
		}
		if !target.PublishedAt.IsZero() {
			at := target.PublishedAt
			targetItem.PublishedAt = &at
		}
		item.Targets = append(item.Targets, targetItem)
	}
	return item, nil
}

var postHTTPURLRe = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'()\[\]{}]+`)

func postLengths(body string, networks []string) ([]postLengthResponse, int, bool) {
	lengths := make([]postLengthResponse, 0, len(networks))
	shortestLimit, shortestCount, overLimit := 0, 0, false
	for _, network := range networks {
		limit := posts.Limit(network)
		if limit == 0 {
			continue
		}
		count := postCharacterCount(body, network)
		over := count > limit
		lengths = append(lengths, postLengthResponse{Network: network, Count: count, Limit: limit, Over: over})
		overLimit = overLimit || over
		if shortestLimit == 0 || limit < shortestLimit {
			shortestLimit, shortestCount = limit, count
		}
	}
	if shortestLimit == 0 {
		return lengths, 0, overLimit
	}
	return lengths, min(shortestCount*100/shortestLimit, 100), overLimit
}

func postCharacterCount(body, network string) int {
	switch network {
	case "linkedin":
		return utf8.RuneCountInString(body)
	case "mastodon":
		placeholder := strings.Repeat("x", 23)
		normalized := postHTTPURLRe.ReplaceAllStringFunc(body, func(raw string) string {
			trimmed := strings.TrimRight(raw, ".,;:!?")
			return placeholder + raw[len(trimmed):]
		})
		return uniseg.GraphemeClusterCount(normalized)
	default:
		return uniseg.GraphemeClusterCount(body)
	}
}

func (s *server) approvePostWeek(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	week := r.PathValue("week")
	if !validPostWeek(week) {
		badRequest(w, "invalid_week", "Choose a week that starts on a Monday.")
		return
	}
	if svc.Posts == nil {
		internalError(w, r, errors.New("posts service is not configured"))
		return
	}
	approved, err := svc.Posts.ApproveWeek(r.Context(), week)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Approved int `json:"approved"`
	}{Approved: approved})
}

func (s *server) editPost(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := postID(w, r)
	if !ok {
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if svc.Posts == nil {
		internalError(w, r, errors.New("posts service is not configured"))
		return
	}
	body.Body = strings.ReplaceAll(body.Body, "\r\n", "\n")
	if err := svc.Posts.Edit(r.Context(), id, body.Body); err != nil {
		postChangeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func (s *server) rejectPost(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := postID(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
		badRequest(w, "bad_json", err.Error())
		return
	}
	if svc.Posts == nil {
		internalError(w, r, errors.New("posts service is not configured"))
		return
	}
	if err := svc.Posts.Reject(r.Context(), id, strings.TrimSpace(body.Reason)); err != nil {
		postChangeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func (s *server) cancelPost(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := postID(w, r)
	if !ok {
		return
	}
	if svc.Posts == nil {
		internalError(w, r, errors.New("posts service is not configured"))
		return
	}
	if err := svc.Posts.Cancel(r.Context(), id); err != nil {
		postChangeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func postID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil || id < 1 {
		badRequest(w, "invalid_post", "Choose a valid post.")
		return 0, false
	}
	return id, true
}

func postChangeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_post", "There is no post with this ID.")
	case strings.Contains(err.Error(), "can no longer change"), strings.Contains(err.Error(), "only a draft can be approved"):
		conflict(w, "post_cannot_change", "This post can no longer be changed.")
	default:
		internalError(w, r, err)
	}
}

func validPostWeek(week string) bool {
	d, err := time.Parse(time.DateOnly, week)
	return err == nil && d.Weekday() == time.Monday
}

func safePostURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (!strings.EqualFold(u.Scheme, "https") && !strings.EqualFold(u.Scheme, "http")) {
		return ""
	}
	return raw
}

func postDecisionReasons(ctx context.Context, svc app.Services, postsForWeek []posts.Post) (map[int64]string, error) {
	reasons := make(map[int64]string)
	if len(postsForWeek) == 0 || svc.Log == nil {
		return reasons, nil
	}
	inWeek := make(map[int64]struct{}, len(postsForWeek))
	for _, post := range postsForWeek {
		inWeek[post.ID] = struct{}{}
	}
	latestID := make(map[int64]int64)
	for offset := 0; ; offset += 1000 {
		entries, err := svc.Log.List(ctx, actionlog.Filter{
			Types: []string{actionlog.PostRejected, actionlog.PostCancelled}, Limit: 1000, Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			rawID, ok := entry.Detail["post_id"].(float64)
			if !ok {
				continue
			}
			id := int64(rawID)
			if _, ok := inWeek[id]; ok && entry.ID > latestID[id] {
				reasons[id], latestID[id] = entry.Reason, entry.ID
			}
		}
		if len(entries) < 1000 {
			break
		}
	}
	return reasons, nil
}
