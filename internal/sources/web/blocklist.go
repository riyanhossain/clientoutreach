package web

import (
	"net/url"
	"strings"
)

// blockedHosts lists shared platforms, social networks, review portals, maps,
// marketplaces, link aggregators and commercial business directories that
// HandleRead must never fetch and must drop from listing-page outbound links
// (CO-069 §1.2). Subdomains of any listed host are blocked as well.
var blockedHosts = map[string]bool{
	// Social and video networks.
	"facebook.com":  true,
	"fb.com":        true,
	"instagram.com": true,
	"linkedin.com":  true,
	"x.com":         true,
	"twitter.com":   true,
	"tiktok.com":    true,
	"youtube.com":   true,
	"youtu.be":      true,
	"pinterest.com": true,
	"reddit.com":    true,
	"nextdoor.com":  true,
	"vimeo.com":     true,
	"threads.net":   true,
	"wa.me":         true,

	// Commercial directories, review sites and marketplaces.
	"yelp.com":              true,
	"yelp.co.uk":            true,
	"yelp.ca":               true,
	"yelp.com.au":           true,
	"tripadvisor.com":       true,
	"tripadvisor.co.uk":     true,
	"yellowpages.com":       true,
	"yellowpages.ca":        true,
	"yellowpages.com.au":    true,
	"yp.com":                true,
	"superpages.com":        true,
	"manta.com":             true,
	"bbb.org":               true,
	"angi.com":              true,
	"angieslist.com":        true,
	"thumbtack.com":         true,
	"houzz.com":             true,
	"homeadvisor.com":       true,
	"clutch.co":             true,
	"goodfirms.co":          true,
	"sortlist.com":          true,
	"designrush.com":        true,
	"trustpilot.com":        true,
	"g2.com":                true,
	"capterra.com":          true,
	"bark.com":              true,
	"yell.com":              true,
	"checkatrade.com":       true,
	"foursquare.com":        true,
	"mapquest.com":          true,
	"chamberofcommerce.com": true,
	"dnb.com":               true,
	"zoominfo.com":          true,
	"apollo.io":             true,
	"crunchbase.com":        true,
	"kompass.com":           true,
	"glassdoor.com":         true,
	"indeed.com":            true,

	// Maps, search and app stores.
	"google.com":    true,
	"google.co.uk":  true,
	"google.ca":     true,
	"google.com.au": true,
	"g.page":        true,
	"goo.gl":        true,
	"apple.com":     true,
	"bing.com":      true,
	"amazon.com":    true,
	"amazon.co.uk":  true,
	"etsy.com":      true,
	"ebay.com":      true,
	"ebay.co.uk":    true,

	// Portfolio, hosted-builder and link-aggregator hosts.
	"linktr.ee":        true,
	"behance.net":      true,
	"dribbble.com":     true,
	"medium.com":       true,
	"github.com":       true,
	"business.site":    true,
	"wixsite.com":      true,
	"wordpress.com":    true,
	"blogspot.com":     true,
	"squarespace.com":  true,
	"godaddysites.com": true,
	"weebly.com":       true,
	"wix.com":          true,
}

// isBlockedURL reports whether rawURL's host is a blocked platform or
// directory (or a subdomain of one).
func isBlockedURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return isBlockedHost(u.Hostname())
}

// isBlockedHost reports whether host or any parent domain of host is on
// blockedHosts.
func isBlockedHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for h != "" {
		if blockedHosts[h] {
			return true
		}
		_, rest, ok := strings.Cut(h, ".")
		if !ok {
			break
		}
		h = rest
	}
	return false
}
