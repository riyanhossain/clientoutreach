// Package searxng asks the install's own SearXNG service for web results,
// as verification's Searcher (architecture-r9 §6.5). One Client serves every
// agent, so its pace holds across them: one search at a time, at least two
// seconds apart, and nothing retried (R9-8).
package searxng

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

const (
	searchTimeout  = 10 * time.Second
	minGap         = 2 * time.Second // between the end of one search and the start of the next
	maxAnswerBytes = 1 << 20
	maxResults     = 10
)

var _ verify.Searcher = (*Client)(nil)

// Client searches through one SearXNG service.
type Client struct {
	base    string
	hc      *http.Client
	clock   clock.Clock
	timeout time.Duration
	// wait pauses for d, returning ctx's error once ctx has ended.
	wait func(ctx context.Context, d time.Duration) error
	turn chan struct{} // holds a token while a search runs
	last time.Time     // when the last search ended; read and written only while holding turn
}

// New returns a Client of the SearXNG service at baseURL, such as
// http://searxng:8080, which it asks through hc.
func New(baseURL string, hc *http.Client, c clock.Clock) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), hc: hc, clock: c, timeout: searchTimeout,
		wait: sleep, turn: make(chan struct{}, 1)}
}

// Search returns up to ten results for query: their titles, addresses and
// snippets. It waits for any other search to end, then until two seconds
// have passed since the last one. An error status, a timeout, or an answer
// that is not SearXNG's JSON is an error, and nothing is retried.
func (c *Client) Search(ctx context.Context, query string) ([]verify.Result, error) {
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.turn }()
	if !c.last.IsZero() {
		if err := c.wait(ctx, c.last.Add(minGap).Sub(c.clock.Now())); err != nil {
			return nil, err
		}
	}
	defer func() { c.last = c.clock.Now() }()
	return c.ask(ctx, query)
}

// answer is the part of SearXNG's JSON answer the client reads. Results is
// a pointer so an answer without the key is told apart from one with none.
type answer struct {
	Results *[]struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"results"`
}

func (c *Client) ask(ctx context.Context, query string) ([]verify.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	addr := c.base + "/search?" + url.Values{"q": {query}, "format": {"json"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, fmt.Errorf("searching: %w", err)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searching: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("searching: SearXNG answered %s", resp.Status)
	}
	var a answer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(&a); err != nil {
		return nil, fmt.Errorf("reading SearXNG's answer: %w", err)
	}
	if a.Results == nil {
		return nil, errors.New("reading SearXNG's answer: it holds no results")
	}
	var out []verify.Result
	for _, r := range *a.Results {
		// The address becomes a link on the lead's page.
		if u, err := url.Parse(r.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		out = append(out, verify.Result{Title: r.Title, URL: r.URL, Snippet: r.Content})
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
