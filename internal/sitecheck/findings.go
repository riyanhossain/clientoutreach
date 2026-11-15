package sitecheck

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	slowMs            = 4000
	maxAssets         = 10
	maxParallelAssets = 3
	maxNamedAssets    = 3
	maxPathBytes      = 60 // of an asset path named in a detail
	outdatedYears     = 3
	noticeWindowBytes = 40 // after "©" or "Copyright", where its years are read
)

var (
	noticeRe = regexp.MustCompile(`(?i)©|copyright`)
	yearRe   = regexp.MustCompile(`\b(?:19|20)\d\d\b`)
	// jqueryOneRe matches a jQuery 1.x file or CDN path ("jquery-1.12.4.js",
	// "jquery/1.12.4/", "jquery@1.12") and WordPress's "jquery.js?ver=1.12.4",
	// but not plugins such as "jquery-ui-1.12".
	jqueryOneRe = regexp.MustCompile(`(?i)\bjquery(?:[-@/]|(?:\.min)?\.js\?ver=)1\.\d`)
)

// findings returns what the home page shows, in the order of the codes.
func (c *Checker) findings(ctx context.Context, doc *html.Node, p page) []Finding {
	fs := []Finding{}
	add := func(code, detail string) { fs = append(fs, Finding{Code: code, Detail: detail}) }

	switch {
	case p.url.Scheme != "https":
		add(NoHTTPS, "the site does not load over https")
	case !c.redirectsToHTTPS(ctx, p.url):
		add(NoHTTPS, "http does not redirect to https")
	}
	if !hasViewport(doc) {
		add(NotMobile, "no viewport meta tag")
	}
	if p.loadMs > slowMs {
		add(Slow, fmt.Sprintf("the page took %d ms to load", p.loadMs))
	}
	if broken := c.brokenAssets(ctx, assetURLs(doc, p.url)); len(broken) > 0 {
		add(BrokenAssets, strings.Join(broken, ", "))
	}
	if year, ok := copyrightYear(doc); ok && c.clock.Now().Year()-year >= outdatedYears {
		add(OutdatedYear, fmt.Sprintf("copyright notice ends in %d", year))
	}
	if signs := outdatedSigns(doc); len(signs) > 0 {
		add(OutdatedPlatform, "uses "+strings.Join(signs, ", "))
	}
	return fs
}

// redirectsToHTTPS reports whether the http form of page ends up on https.
// An http form that does not answer at all is not counted against the site.
func (c *Checker) redirectsToHTTPS(ctx context.Context, page *url.URL) bool {
	plain := *page
	plain.Scheme = "http"
	resp, err := c.get(ctx, plain.String())
	if err != nil {
		return true
	}
	resp.Body.Close()
	return resp.Request.URL.Scheme == "https"
}

func hasViewport(doc *html.Node) bool {
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == atom.Meta && strings.EqualFold(attr(n, "name"), "viewport") {
			return true
		}
	}
	return false
}

// assetURLs returns the first maxAssets distinct images, scripts and
// stylesheets on the page's own origin.
func assetURLs(doc *html.Node, page *url.URL) []*url.URL {
	var assets []*url.URL
	seen := map[string]bool{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		var ref string
		switch n.DataAtom {
		case atom.Img, atom.Script:
			ref = attr(n, "src")
		case atom.Link:
			if slices.ContainsFunc(strings.Fields(attr(n, "rel")), func(r string) bool { return strings.EqualFold(r, "stylesheet") }) {
				ref = attr(n, "href")
			}
		}
		u, err := page.Parse(ref)
		if ref == "" || err != nil || !sameOrigin(u, page) || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		if assets = append(assets, u); len(assets) == maxAssets {
			break
		}
	}
	return assets
}

// brokenAssets fetches assets a few at a time and names, in page order, up
// to maxNamedAssets that answer 400 or above.
func (c *Checker) brokenAssets(ctx context.Context, assets []*url.URL) []string {
	statuses := make([]int, len(assets))
	slots := make(chan struct{}, maxParallelAssets)
	var wg sync.WaitGroup
	for i, u := range assets {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			statuses[i] = c.status(ctx, u.String())
		})
	}
	wg.Wait()

	var broken []string
	for i, s := range statuses {
		if s >= 400 {
			broken = append(broken, assetPath(assets[i])+" returns "+strconv.Itoa(s))
		}
	}
	if extra := len(broken) - maxNamedAssets; extra > 0 {
		broken = append(broken[:maxNamedAssets], fmt.Sprintf("%d more", extra))
	}
	return broken
}

// assetPath is u's path as stored in a finding: escaped, so it is plain
// ASCII, and short.
func assetPath(u *url.URL) string {
	p := u.EscapedPath()
	if len(p) > maxPathBytes {
		p = p[:maxPathBytes] + "…"
	}
	return p
}

// copyrightYear returns the latest year in any "©" or "Copyright" notice.
func copyrightYear(doc *html.Node) (int, bool) {
	text := visibleText(doc)
	latest := 0
	for _, m := range noticeRe.FindAllStringIndex(text, -1) {
		window := text[m[1]:min(m[1]+noticeWindowBytes, len(text))]
		for _, y := range yearRe.FindAllString(window, -1) {
			year, _ := strconv.Atoi(y)
			latest = max(latest, year)
		}
	}
	return latest, latest > 0
}

// outdatedSigns names the dated technology the page uses.
func outdatedSigns(doc *html.Node) []string {
	var signs []string
	note := func(s string) {
		if !slices.Contains(signs, s) {
			signs = append(signs, s)
		}
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.DataAtom {
		case atom.Frameset, atom.Marquee, atom.Font:
			note("<" + n.Data + ">")
		case atom.Object, atom.Embed:
			if isFlash(n) {
				note("Flash")
			}
		case atom.Script:
			if jqueryOneRe.MatchString(attr(n, "src")) {
				note("jQuery 1.x")
			}
		}
	}
	return signs
}

func isFlash(n *html.Node) bool {
	swf := func(ref string) bool {
		ref, _, _ = strings.Cut(strings.ToLower(ref), "?")
		return strings.HasSuffix(ref, ".swf")
	}
	return strings.Contains(strings.ToLower(attr(n, "type")), "shockwave-flash") ||
		swf(attr(n, "src")) || swf(attr(n, "data"))
}

// visibleText joins the text under n, leaving out scripts and styles.
func visibleText(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode && (d.Parent == nil || (d.Parent.DataAtom != atom.Script && d.Parent.DataAtom != atom.Style)) {
			b.WriteString(d.Data)
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// attr returns n's attribute key; the parser lower-cases attribute names.
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// sameOrigin reports whether u is a web address on page's host. The scheme
// may differ: a site's http and https forms are one site.
func sameOrigin(u, page *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, page.Host)
}
