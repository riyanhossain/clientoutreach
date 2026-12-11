package sitecheck

import (
	"bytes"
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const maxEmails = 5

var (
	emailRe      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	contactWords = []string{"contact", "about", "impressum", "kontakt"}
	imageExts    = []string{".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".avif", ".bmp", ".ico"}
)

// emails returns up to maxEmails addresses published on the home page and
// on the first page it links to that looks like a contact page. An address
// is the site's own at leadDomain or at the domain home was redirected to.
func (c *Checker) emails(ctx context.Context, doc *html.Node, home *url.URL, robots, leadDomain string) []string {
	found := addresses(doc)
	if link, ok := contactLink(doc, home); ok && !disallowed(robots, link.RequestURI()) {
		p, err := c.fetch(ctx, link.String())
		if err == nil && p.status < 400 && p.html {
			if contact, err := html.Parse(bytes.NewReader(p.body)); err == nil {
				found = append(found, addresses(contact)...)
			}
		}
	}
	return keepPublished(found, leadDomain, leads.NormalizeDomain(home.String()))
}

// addresses returns the mailto: targets and the addresses written in the
// text of doc, in page order: links first, then text.
func addresses(doc *html.Node) []string {
	var found []string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.DataAtom != atom.A {
			continue
		}
		href := strings.TrimSpace(attr(n, "href"))
		if len(href) < len("mailto:") || !strings.EqualFold(href[:len("mailto:")], "mailto:") {
			continue
		}
		to, _, _ := strings.Cut(href[len("mailto:"):], "?")
		if to, err := url.PathUnescape(to); err == nil {
			found = append(found, strings.Split(to, ",")...)
		}
	}
	return append(found, emailRe.FindAllString(visibleText(doc), -1)...)
}

// contactLink returns the first link to another page on home's site whose
// text or address mentions contact, about, impressum or kontakt.
func contactLink(doc *html.Node, home *url.URL) (*url.URL, bool) {
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.DataAtom != atom.A {
			continue
		}
		href := attr(n, "href")
		u, err := home.Parse(href)
		if href == "" || err != nil || !sameOrigin(u, home) {
			continue
		}
		u.Fragment = ""
		if u.String() != home.String() && (mentionsContact(href) || mentionsContact(visibleText(n))) {
			return u, true
		}
	}
	return nil, false
}

func mentionsContact(s string) bool {
	s = strings.ToLower(s)
	for _, w := range contactWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// keepPublished normalises found and keeps, once each and at most
// maxEmails, the addresses at one of the site's own domains or at a
// free-mail provider. Addresses no person reads, template placeholders and
// image names that look like addresses ("logo@2x.png") are dropped first, so
// they never take a place.
func keepPublished(found []string, siteDomains ...string) []string {
	kept := []string{}
	for _, a := range found {
		a = leads.NormalizeEmail(a)
		_, domain, _ := strings.Cut(a, "@")
		switch {
		case a == "", leads.IsUnattended(a), isPlaceholder(domain), isImageName(a), slices.Contains(kept, a):
			continue
		case slices.Contains(siteDomains, domain) || leads.IsFreeMail(domain):
			kept = append(kept, a)
		}
		if len(kept) == maxEmails {
			break
		}
	}
	return kept
}

func isPlaceholder(domain string) bool {
	switch domain {
	case "example.com", "domain.com", "email.com":
		return true
	}
	return false
}

func isImageName(a string) bool {
	for _, ext := range imageExts {
		if strings.HasSuffix(a, ext) {
			return true
		}
	}
	return false
}
