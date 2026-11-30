package fleetclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// requestTimeout bounds every call. A bot holds its send while it waits, and
// treats a fleet that has not answered by then as unreachable.
const requestTimeout = 5 * time.Second

// ErrUnreachable wraps every failure to get an answer from the fleet: a
// transport error, a timeout, a 5xx or an unreadable answer. A bot that gets
// it does not send.
var ErrUnreachable = errors.New("the fleet cannot be reached")

// ErrUnauthorized is a 401: the fleet refused this instance's token.
var ErrUnauthorized = errors.New("the fleet refused the token")

// ErrRateLimited is a 429: the fleet's one search pace is not due yet.
var ErrRateLimited = errors.New("the fleet's search pace is not due yet")

// Client calls the fleet's internal API for one bot. It never retries; its
// callers decide when to try again.
type Client struct {
	baseURL, token string
	slot           int
	hc             *http.Client
}

// New returns a client for the bot in slot, calling the fleet at baseURL (for
// example "http://fleet:7870") with this bot's own bearer token through hc.
func New(baseURL, token string, slot int, hc *http.Client) *Client {
	return &Client{baseURL: baseURL, token: token, slot: slot, hc: hc}
}

// Check asks whether this bot may write to r.To.
func (c *Client) Check(ctx context.Context, r CheckRequest) (CheckResult, error) {
	r.Slot = c.slot
	var res CheckResult
	err := c.post(ctx, "/api/v1/check", r, &res)
	return res, err
}

// Suppress adds s to the shared do-not-contact list.
func (c *Client) Suppress(ctx context.Context, s Suppression) error {
	s.Slot = c.slot
	return c.post(ctx, "/api/v1/suppressions", s, nil)
}

// Claim records that this bot wrote to, or heard back from, cl.Email.
func (c *Client) Claim(ctx context.Context, cl Claim) (CheckResult, error) {
	cl.Slot = c.slot
	var res CheckResult
	err := c.post(ctx, "/api/v1/contacts", cl, &res)
	return res, err
}

// PauseServer reports that the owner's mail server at p.ServerIPv4 was
// refused or blocklisted, so the fleet holds every bot's sends from it.
func (c *Client) PauseServer(ctx context.Context, p ServerPause) error {
	p.Slot = c.slot
	return c.post(ctx, "/api/v1/server-pauses", p, nil)
}

// ResumeServer reports that the owner resumed the mail server at
// p.ServerIPv4 on this bot, which lifts the fleet's pause for every bot.
func (c *Client) ResumeServer(ctx context.Context, p ServerPause) error {
	p.Slot = c.slot
	return c.post(ctx, "/api/v1/server-resumes", p, nil)
}

// Search asks the fleet to search the web for r.Query.
func (c *Client) Search(ctx context.Context, r SearchRequest) (SearchResult, error) {
	r.Slot = c.slot
	var res SearchResult
	err := c.post(ctx, "/api/v1/search", r, &res)
	return res, err
}

// post sends body as JSON to path and decodes the answer into answer, unless
// answer is nil.
func (c *Client) post(ctx context.Context, path string, body, answer any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("fleet %s: encoding the request: %w", path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("fleet %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("fleet %s: %w: %w", path, ErrUnreachable, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("fleet %s: %w", path, ErrUnauthorized)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("fleet %s: %w", path, ErrRateLimited)
	case resp.StatusCode >= 500:
		return fmt.Errorf("fleet %s: %w: %s", path, ErrUnreachable, resp.Status)
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("fleet %s: refused: %s", path, resp.Status)
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(answer); err != nil {
		return fmt.Errorf("fleet %s: %w: reading the answer: %w", path, ErrUnreachable, err)
	}
	return nil
}
