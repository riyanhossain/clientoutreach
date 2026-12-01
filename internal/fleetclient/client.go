package fleetclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// requestTimeout bounds fast metadata and safety calls. browserTimeout bounds
// Act and Read, which drive a real browser tab under a two-minute lease
// (architecture-fleet §16.4).
const (
	requestTimeout = 5 * time.Second
	browserTimeout = 2 * time.Minute
)

// ErrUnreachable wraps every failure to get an answer from the fleet: a
// transport error, a timeout, a 5xx or an unreadable answer. A bot that gets
// it does not send.
var ErrUnreachable = errors.New("the fleet cannot be reached")

// ErrUnauthorized is a 401: the fleet refused this instance's token.
var ErrUnauthorized = errors.New("the fleet refused the token")

// ErrRateLimited is a 429: the fleet's one search pace is not due yet.
var ErrRateLimited = errors.New("the fleet's search pace is not due yet")

// ErrNoEnvironment is a 404 on a browser call: this bot uses no environment.
var ErrNoEnvironment = errors.New("this bot uses no environment")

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

// Lease asks the fleet for a turn in this bot's browser environment. A 409
// decodes into *Refusal and a 404 returns ErrNoEnvironment.
func (c *Client) Lease(ctx context.Context) (Lease, error) {
	var l Lease
	err := c.do(ctx, http.MethodPost, "/api/v1/browser/lease", requestTimeout, Lease{Slot: c.slot}, &l, true)
	return l, err
}

// Release ends lease id on this bot's browser environment.
func (c *Client) Release(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/browser/release", requestTimeout, Lease{Slot: c.slot, ID: id}, nil, true)
}

// Act runs a under its lease. A 409 decodes into *Refusal and means nothing
// was sent; any other error leaves the outcome unknown.
func (c *Client) Act(ctx context.Context, a Act) (ActResult, error) {
	a.Slot = c.slot
	var res ActResult
	err := c.do(ctx, http.MethodPost, "/api/v1/browser/act", browserTimeout, a, &res, true)
	return res, err
}

// Read reads r under its lease. A 409 decodes into *Refusal and a 404 returns
// ErrNoEnvironment.
func (c *Client) Read(ctx context.Context, r Read) ([]ReadItem, error) {
	r.Slot = c.slot
	var items []ReadItem
	err := c.do(ctx, http.MethodPost, "/api/v1/browser/read", browserTimeout, r, &items, true)
	return items, err
}

// Accounts lists the browser accounts in this bot's environment.
func (c *Client) Accounts(ctx context.Context) ([]Account, error) {
	var accounts []Account
	err := c.do(ctx, http.MethodGet, "/api/v1/browser/accounts", requestTimeout, nil, &accounts, true)
	return accounts, err
}

// post sends body as JSON to path and decodes the answer into answer, unless
// answer is nil.
func (c *Client) post(ctx context.Context, path string, body, answer any) error {
	return c.do(ctx, http.MethodPost, path, requestTimeout, body, answer, false)
}

func (c *Client) do(ctx context.Context, method, path string, timeout time.Duration, body, answer any, browser bool) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("fleet %s: encoding the request: %w", path, err)
		}
		payload = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, payload)
	if err != nil {
		return fmt.Errorf("fleet %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("fleet %s: %w: %w", path, ErrUnreachable, err)
	}
	defer resp.Body.Close()

	if err := checkStatus(path, resp, browser); err != nil {
		return err
	}
	if answer == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(answer); err != nil {
		return fmt.Errorf("fleet %s: %w: reading the answer: %w", path, ErrUnreachable, err)
	}
	return nil
}

func checkStatus(path string, resp *http.Response, browser bool) error {
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("fleet %s: %w", path, ErrUnauthorized)
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("fleet %s: %w", path, ErrRateLimited)
	case browser && resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("fleet %s: %w", path, ErrNoEnvironment)
	case browser && resp.StatusCode == http.StatusConflict:
		var ref Refusal
		if err := json.NewDecoder(resp.Body).Decode(&ref); err != nil || ref.Reason == "" {
			return fmt.Errorf("fleet %s: %w: reading the refusal", path, ErrUnreachable)
		}
		return fmt.Errorf("fleet %s: %w", path, &ref)
	case resp.StatusCode >= 500:
		return fmt.Errorf("fleet %s: %w: %s", path, ErrUnreachable, resp.Status)
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("fleet %s: refused: %s", path, resp.Status)
	}
	return nil
}
