package sitecheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const maxLinks = 200

// Page is the parsed contents of one public HTML page: its address after
// redirects, HTTP status, visible text with collapsed whitespace, resolved
// links and published contact addresses.
type Page struct {
	FinalURL string
	Status   int
	Text     string
	Links    []string
	Emails   []string
}

// Read fetches the public HTML page at rawURL through the checker's client,
// honours robots.txt for "*", and returns its visible text, links and
// published contact addresses. Errors never carry page text.
func (c *Checker) Read(ctx context.Context, rawURL string) (Page, error) {
	u, hasScheme, ok := parseReadURL(rawURL)
	if !ok {
		return Page{}, errors.New("reading page: invalid address")
	}
	schemes := []string{u.Scheme}
	if !hasScheme {
		schemes = []string{"https", "http"}
	}
	var lastErr error
	for _, scheme := range schemes {
		u.Scheme = scheme
		if disallowed(c.robots(ctx, u), u.RequestURI()) {
			return Page{}, errors.New("reading page: disallowed by robots.txt")
		}
		if err := ctx.Err(); err != nil {
			return Page{}, fmt.Errorf("reading page: %w", err)
		}
		p, err := c.fetchPage(ctx, u.String())
		if err != nil {
			lastErr = err
			if errors.Is(err, errRefusedAddress) || ctx.Err() != nil {
				break
			}
			continue
		}
		return parsePage(p)
	}
	return Page{}, fmt.Errorf("reading page: %w", lastErr)
}

// parseReadURL parses raw as an http or https address, reporting whether the
// caller gave an explicit scheme.
func parseReadURL(raw string) (*url.URL, bool, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false, false
	}
	hasScheme := strings.Contains(raw, "://")
	target := raw
	if !hasScheme {
		target = "http://" + raw
	}
	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, false, false
	}
	// Reject schemeless inputs that look like another scheme ("mailto:a@b", "file:/etc/hosts").
	if !hasScheme && (u.User != nil || strings.HasSuffix(u.Host, ":")) {
		return nil, false, false
	}
	u.Fragment, u.RawFragment = "", ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, hasScheme, true
}

func (c *Checker) fetchPage(ctx context.Context, target string) (page, error) {
	resp, err := c.get(ctx, target)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode >= http.StatusBadRequest || (ct != "" && !isHTML(ct, nil)) {
		return page{url: resp.Request.URL, status: resp.StatusCode}, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return page{}, err
	}
	return page{
		url:    resp.Request.URL,
		status: resp.StatusCode,
		html:   isHTML(ct, body),
		body:   body,
	}, nil
}

func parsePage(p page) (Page, error) {
	if p.status >= http.StatusBadRequest {
		return Page{}, fmt.Errorf("reading page: status %d", p.status)
	}
	if !p.html {
		return Page{}, errors.New("reading page: not html")
	}
	doc, err := html.Parse(bytes.NewReader(p.body))
	if err != nil {
		return Page{}, errors.New("reading page: unreadable html")
	}
	return Page{
		FinalURL: p.url.String(),
		Status:   p.status,
		Text:     extractText(doc),
		Links:    extractLinks(doc, p.url),
		Emails:   keepPublished(addresses(doc), leads.NormalizeDomain(p.url.String())),
	}, nil
}

func skippedElement(a atom.Atom) bool {
	switch a {
	case atom.Script, atom.Style, atom.Noscript, atom.Template:
		return true
	}
	return false
}

// extractText returns visible text from doc with runs of whitespace collapsed
// to one space, omitting script, style, noscript and template subtrees.
func extractText(doc *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && skippedElement(n.DataAtom) {
			return
		}
		if n.Type == html.TextNode {
			for f := range strings.FieldsSeq(n.Data) {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(f)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return b.String()
}

// extractLinks returns up to maxLinks unique absolute http and https URLs from
// <a href> elements, resolved against base without fragments, in page order.
func extractLinks(doc *html.Node, base *url.URL) []string {
	links := []string{}
	seen := map[string]bool{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if len(links) == maxLinks {
			return
		}
		if n.Type == html.ElementNode {
			if skippedElement(n.DataAtom) {
				return
			}
			if n.DataAtom == atom.A {
				if link, ok := resolveLink(base, attr(n, "href")); ok && !seen[link] {
					seen[link] = true
					links = append(links, link)
				}
			}
		}
		for c := n.FirstChild; c != nil && len(links) < maxLinks; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return links
}

func resolveLink(base *url.URL, rawHref string) (string, bool) {
	href := strings.TrimSpace(rawHref)
	if href == "" || strings.HasPrefix(href, "#") {
		return "", false
	}
	u, err := base.Parse(href)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String(), true
}
