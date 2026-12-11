// Package sitecheck looks at a business's public website for concrete
// problems and collects the contact addresses the business publishes there.
// Sites are untrusted: every fetch is bounded in time and size, nothing on a
// page is run, and only findings and addresses are kept.
package sitecheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// Finding is one problem seen on a site. Code is one of the constants below;
// Detail says what was seen, in a few words.
type Finding struct{ Code, Detail string }

// Finding codes, from architecture §6.3.
const (
	Unreachable      = "unreachable"
	NoHTTPS          = "no_https"
	NotMobile        = "not_mobile"
	Slow             = "slow"
	BrokenAssets     = "broken_assets"
	OutdatedYear     = "outdated_year"
	OutdatedPlatform = "outdated_platform"
)

// Result is what one check saw. FinalURL is the page after redirects, Status
// its HTTP status (0 when no response came) and LoadMs how long receiving it
// took. An unreachable site has that single finding and no emails.
type Result struct {
	FinalURL string
	Status   int
	LoadMs   int
	Findings []Finding
	Emails   []string
}

// Checker checks sites through its HTTP client, which should come from
// NewSafeClient.
type Checker struct {
	hc    *http.Client
	clock clock.Clock
}

// New returns a Checker that fetches through hc.
func New(hc *http.Client) *Checker { return &Checker{hc: hc, clock: clock.Real{}} }

// page is a fetched response.
type page struct {
	url    *url.URL // after redirects
	status int
	html   bool
	body   []byte
	loadMs int
}

// Check fetches the site at rawURL, over https first and then http, and
// reports its findings and published addresses. A problem with the site is a
// finding, never an error; the error is for a cancelled ctx.
func (c *Checker) Check(ctx context.Context, rawURL string) (Result, error) {
	r := c.check(ctx, rawURL)
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("checking site: %w", err)
	}
	return r, nil
}

func (c *Checker) check(ctx context.Context, rawURL string) Result {
	site, ok := siteURL(rawURL)
	if !ok {
		return unreachable("", 0, "invalid address")
	}
	var lastErr error
	for _, scheme := range []string{"https", "http"} {
		site.Scheme = scheme
		robots := c.robots(ctx, site)
		if disallowed(robots, site.RequestURI()) {
			return unreachable(site.String(), 0, "robots")
		}
		p, err := c.fetch(ctx, site.String())
		if err != nil {
			lastErr = err
			continue
		}
		return c.examine(ctx, p, robots, leads.NormalizeDomain(rawURL))
	}
	return unreachable(site.String(), 0, reason(lastErr))
}

// examine turns a fetched home page into a Result. leadDomain is the domain
// the lead's website was at before any redirect.
func (c *Checker) examine(ctx context.Context, p page, robots, leadDomain string) Result {
	if p.status >= 400 {
		return unreachable(p.url.String(), p.status, fmt.Sprintf("status %d", p.status))
	}
	if !p.html {
		return unreachable(p.url.String(), p.status, "not html")
	}
	doc, err := html.Parse(bytes.NewReader(p.body))
	if err != nil {
		return unreachable(p.url.String(), p.status, "unreadable html")
	}
	return Result{
		FinalURL: p.url.String(),
		Status:   p.status,
		LoadMs:   p.loadMs,
		Findings: c.findings(ctx, doc, p),
		Emails:   c.emails(ctx, doc, p.url, robots, leadDomain),
	}
}

func unreachable(finalURL string, status int, detail string) Result {
	return Result{
		FinalURL: finalURL,
		Status:   status,
		Findings: []Finding{{Code: Unreachable, Detail: detail}},
		Emails:   []string{},
	}
}

// siteURL parses a lead's website, which is often written without a scheme.
func siteURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, false
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, true
}

func (c *Checker) get(ctx context.Context, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	return c.hc.Do(req)
}

// fetch reads the page at target, timing it from request to last byte.
func (c *Checker) fetch(ctx context.Context, target string) (page, error) {
	start := c.clock.Now()
	resp, err := c.get(ctx, target)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return page{}, err
	}
	return page{
		url:    resp.Request.URL,
		status: resp.StatusCode,
		html:   isHTML(resp.Header.Get("Content-Type"), body),
		body:   body,
		loadMs: int(c.clock.Now().Sub(start).Milliseconds()),
	}, nil
}

// status returns the status target answers with, or 0 when it does not
// answer. The body is not read.
func (c *Checker) status(ctx context.Context, target string) int {
	resp, err := c.get(ctx, target)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

func isHTML(contentType string, body []byte) bool {
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	mt, _, _ := mime.ParseMediaType(contentType)
	return mt == "text/html" || mt == "application/xhtml+xml"
}

// reason names why a fetch failed, for the unreachable finding.
func reason(err error) string {
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.Is(err, errRefusedAddress):
		return "refused address"
	case errors.As(err, &dnsErr):
		return "dns lookup failed"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timed out"
	default:
		return "connection failed"
	}
}

// robots returns the robots.txt served for site's scheme and host, or "" when
// there is none to obey.
func (c *Checker) robots(ctx context.Context, site *url.URL) string {
	p, err := c.fetch(ctx, site.Scheme+"://"+site.Host+"/robots.txt")
	if err != nil || p.status != http.StatusOK {
		return ""
	}
	return string(p.body)
}

// disallowed reports whether robots forbids path to every crawler ("*"). As
// in RFC 9309, the longest matching rule decides and Allow wins a tie.
//
// Wildcards are not expanded; rules using them are read conservatively, so
// the checker may skip a site it was allowed to fetch but never fetches one
// it was not. A Disallow containing "*" or ending in "$" matches on its
// literal part before the first "*", without the "$", and keeps its full
// length for the longest-match comparison. An Allow containing "*" or "$" is
// ignored, so a wildcard never grants permission.
func disallowed(robots, path string) bool {
	var inStar, inRules bool
	best, allow := -1, true
	for line := range strings.Lines(robots) {
		line, _, _ = strings.Cut(line, "#")
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch key {
		case "user-agent":
			if inRules { // a user-agent line after rules starts a new group
				inStar, inRules = false, false
			}
			inStar = inStar || value == "*"
		case "allow", "disallow":
			inRules = true
			if !inStar || value == "" || (key == "allow" && strings.ContainsAny(value, "*$")) {
				continue
			}
			literal, _, _ := strings.Cut(value, "*")
			if !strings.HasPrefix(path, strings.TrimSuffix(literal, "$")) {
				continue
			}
			if len(value) > best || (len(value) == best && key == "allow") {
				best, allow = len(value), key == "allow"
			}
		}
	}
	return !allow
}
