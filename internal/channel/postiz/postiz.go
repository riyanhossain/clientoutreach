// Package postiz publishes posts through Postiz's public API, one channel
// per network (architecture-fleet §15). It knows Postiz, not the bot's rules:
// the guard decides whether a post may go out. Postiz's answers are untrusted
// and every call is bounded in time and size.
package postiz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

// keyName is the secret holding this bot's Postiz workspace key.
const keyName secrets.Name = "postiz_key"

// Outcome looks for a post published within this window of now: a post
// still pending after 24 hours counts as failed, so 48 hours is enough.
const (
	outcomeLookBack  = 48 * time.Hour
	outcomeLookAhead = time.Hour
)

// Channel publishes to one network through Postiz.
type Channel struct {
	baseURL, network string
	sec              *secrets.Store
	hc               *http.Client
	clock            clock.Clock
}

var _ channel.Publisher = (*Channel)(nil)

// New returns the channel for network at baseURL, Postiz's public API
// (OUTREACH_POSTIZ_API). It reads the key from sec on every call.
func New(baseURL string, sec *secrets.Store, network string, hc *http.Client, c clock.Clock) *Channel {
	return &Channel{baseURL: baseURL, network: network, sec: sec, hc: hc, clock: c}
}

// Name is the network.
func (c *Channel) Name() string { return c.network }

// Health is disabled without a key or without one account for the network,
// stopped when Postiz shows that account disabled or cannot be asked, and ok
// otherwise.
func (c *Channel) Health(ctx context.Context) channel.Health {
	_, acc, reason, err := c.account(ctx)
	switch {
	case err != nil:
		return channel.Health{Status: "stopped", Reason: err.Error()}
	case reason != "":
		return channel.Health{Status: "disabled", Reason: reason}
	case acc.Disabled:
		return channel.Health{Status: "stopped", Reason: fmt.Sprintf("the %s account is disabled in Postiz", c.network)}
	}
	return channel.Health{Status: "ok", LastSuccess: c.clock.Now()}
}

// Publish creates a post of type "now" on the network's account and returns
// Postiz's id for it. Anything that stops it before the post is created, and
// a 4xx answer to the create call, the rate limit included, wraps
// channel.ErrNotSent. A timeout, a reset or a 5xx means the outcome is
// unknown.
func (c *Channel) Publish(ctx context.Context, p channel.Post) (string, error) {
	key, acc, reason, err := c.account(ctx)
	if err != nil {
		return "", fmt.Errorf("publishing to %s: %w: %w", c.network, err, channel.ErrNotSent)
	}
	if reason != "" {
		return "", fmt.Errorf("publishing to %s: %s: %w", c.network, reason, channel.ErrNotSent)
	}
	if acc.Disabled {
		return "", fmt.Errorf("publishing to %s: the account is disabled in Postiz: %w", c.network, channel.ErrNotSent)
	}
	req := map[string]any{
		"type": "now", "date": c.clock.Now().UTC().Format(time.RFC3339), "shortLink": false, "tags": []any{},
		"posts": []any{map[string]any{
			"integration": map[string]string{"id": acc.ID},
			"value":       []any{map[string]any{"content": p.Body, "image": []any{}}},
			"settings":    map[string]string{"__type": c.network},
		}},
	}
	var created []struct {
		PostID      string `json:"postId"`
		Integration string `json:"integration"`
	}
	err = call(ctx, c.hc, http.MethodPost, c.baseURL+"/posts", key, req, &created)
	var st errStatus
	if errors.As(err, &st) && st.code >= 400 && st.code <= 499 {
		return "", fmt.Errorf("publishing to %s: postiz refused the post with %d: %w", c.network, st.code, channel.ErrNotSent)
	}
	if err != nil {
		return "", fmt.Errorf("publishing to %s: %w", c.network, err)
	}
	if len(created) != 1 || created[0].Integration != acc.ID || !bounded(created[0].PostID, maxIDBytes) {
		return "", fmt.Errorf("publishing to %s: postiz answer names no single post", c.network)
	}
	return created[0].PostID, nil
}

// Outcome reads the post's state from Postiz. A post Postiz does not list in
// the window is still pending.
func (c *Channel) Outcome(ctx context.Context, externalID string) (channel.PostOutcome, error) {
	key, ok := c.sec.Get(keyName)
	if !ok {
		return channel.PostOutcome{}, fmt.Errorf("reading %s post: no Postiz key is set", c.network)
	}
	now := c.clock.Now().UTC()
	q := url.Values{
		"startDate": {now.Add(-outcomeLookBack).Format(time.RFC3339)},
		"endDate":   {now.Add(outcomeLookAhead).Format(time.RFC3339)},
	}
	var answer struct {
		Posts []struct {
			ID          string    `json:"id"`
			State       string    `json:"state"`
			ReleaseURL  string    `json:"releaseURL"`
			Error       *string   `json:"error"`
			PublishDate time.Time `json:"publishDate"`
		} `json:"posts"`
	}
	if err := call(ctx, c.hc, http.MethodGet, c.baseURL+"/posts?"+q.Encode(), key, nil, &answer); err != nil {
		return channel.PostOutcome{}, fmt.Errorf("reading %s post: %w", c.network, err)
	}
	for _, p := range answer.Posts {
		if p.ID != externalID {
			continue
		}
		switch p.State {
		case "QUEUE", "DRAFT":
			return channel.PostOutcome{Status: "pending"}, nil
		case "PUBLISHED":
			link := p.ReleaseURL
			if len(link) > maxURLBytes {
				link = ""
			}
			return channel.PostOutcome{Status: "published", URL: link, At: p.PublishDate}, nil
		case "ERROR":
			reason := "Postiz gave no reason"
			if p.Error != nil && *p.Error != "" {
				reason = clip(*p.Error, maxErrorBytes)
			}
			return channel.PostOutcome{Status: "failed", Error: reason}, nil
		default:
			return channel.PostOutcome{}, fmt.Errorf("reading %s post: unknown state", c.network)
		}
	}
	return channel.PostOutcome{Status: "pending"}, nil
}

// account returns the key and the one account for the network. reason is set
// when there is no key or not exactly one account; err when Postiz could not
// be asked.
func (c *Channel) account(ctx context.Context) (key string, acc Account, reason string, err error) {
	key, ok := c.sec.Get(keyName)
	if !ok {
		return "", Account{}, "no Postiz key is set", nil
	}
	all, err := Accounts(ctx, c.baseURL, key, c.hc)
	if err != nil {
		return "", Account{}, "", err
	}
	var found []Account
	for _, a := range all {
		if a.Network == c.network {
			found = append(found, a)
		}
	}
	switch len(found) {
	case 0:
		return "", Account{}, fmt.Sprintf("no %s account is connected in Postiz", c.network), nil
	case 1:
		return key, found[0], "", nil
	default:
		return "", Account{}, fmt.Sprintf("more than one %s account is connected in Postiz", c.network), nil
	}
}
