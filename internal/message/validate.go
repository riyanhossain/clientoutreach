package message

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const (
	// maxBodyChars keeps a body short enough to read on a phone.
	maxBodyChars = 2000

	// A money amount is a number next to a currency symbol or code, either
	// side, optionally in thousands ("$4k").
	currency = `(?:[$€£]|(?:usd|eur|gbp|aud|cad|nzd)\b)`
	amount   = `(\d[\d,]*(?:\.\d+)?)(k\b)?`
)

var (
	// urlRe finds links with a scheme or a leading "www.". Bare domains are
	// not matched: technology names such as "Node.js" look the same.
	urlRe   = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"'()\[\]{}]+`)
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// angleRe finds anything shaped like <x …>; isHTML sorts tags from
	// placeholders such as <insert name>.
	angleRe     = regexp.MustCompile(`<[/!]?[A-Za-z][^<>\n]*>`)
	tagNameRe   = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	bracketRe   = regexp.MustCompile(`\[[^\[\]\n]*\]|\{\{?[^{}\n]*\}?\}`)
	moneyBefore = regexp.MustCompile(`(?i)(?:[$€£]|\b(?:usd|eur|gbp|aud|cad|nzd)\b)\s?` + amount)
	moneyAfter  = regexp.MustCompile(`(?i)\b` + amount + `\s?` + currency)
)

// Validate lists what stops body from being sent; an empty list means it may
// be sent. body is the drafted text before Footer is appended. It is
// deterministic and makes no model or network call.
func Validate(body string, p settings.OwnerProfile, leadWebsite string) []string {
	if strings.TrimSpace(body) == "" {
		return []string{"body is empty"}
	}
	var problems []string
	add := func(problem string) {
		if !slices.Contains(problems, problem) {
			problems = append(problems, problem)
		}
	}
	if utf8.RuneCountInString(body) > maxBodyChars {
		add("body is over 2,000 characters")
	}
	checkMarkup(body, add)
	checkLinks(body, p, leadWebsite, add)
	if emailRe.MatchString(body) {
		add("body contains an email address; bodies never contain addresses")
	}
	checkPrices(body, p, add)
	if strings.Contains(body, OptOutLine) {
		add("body contains the opt-out line; the footer adds it")
	}
	return problems
}

// WordCount counts the words in s, separated by white space.
func WordCount(s string) int {
	return len(strings.Fields(s))
}

func checkMarkup(body string, add func(string)) {
	for _, tag := range angleRe.FindAllString(body, -1) {
		if isHTML(tag) {
			add("body contains HTML; it must be plain text")
		} else {
			add("body contains a placeholder: " + tag)
		}
	}
	for _, placeholder := range bracketRe.FindAllString(body, -1) {
		add("body contains a placeholder: " + placeholder)
	}
}

// isHTML reports whether an angle-bracketed tag is markup rather than a
// placeholder: a closing tag, a comment or doctype, a self-closing tag, one
// with attributes, or a bare lower-case element name such as <p>.
func isHTML(tag string) bool {
	inner := tag[1 : len(tag)-1]
	return strings.HasPrefix(inner, "/") || strings.HasPrefix(inner, "!") ||
		strings.HasSuffix(inner, "/") || strings.Contains(inner, "=") || tagNameRe.MatchString(inner)
}

func checkLinks(body string, p settings.OwnerProfile, leadWebsite string, add func(string)) {
	var allowed []string
	for _, u := range append([]string{p.BookingURL, leadWebsite}, portfolioURLs(p)...) {
		if host := hostOf(u); host != "" {
			allowed = append(allowed, host)
		}
	}
	for _, link := range urlRe.FindAllString(body, -1) {
		link = strings.TrimRight(link, ".,;:!?")
		if host := hostOf(link); host == "" || !slices.Contains(allowed, host) {
			add(fmt.Sprintf("body links to %s, which is not the booking link, a portfolio site "+
				"or the lead's site", link))
		}
	}
}

func portfolioURLs(p settings.OwnerProfile) []string {
	urls := make([]string, 0, len(p.Portfolio))
	for _, item := range p.Portfolio {
		urls = append(urls, item.URL)
	}
	return urls
}

// hostOf returns the lower-case host of a link without a leading "www.", so
// www.example.com and EXAMPLE.com compare equal. It returns "" when there is
// no host.
func hostOf(link string) string {
	if link == "" {
		return ""
	}
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func checkPrices(body string, p settings.OwnerProfile, add func(string)) {
	for _, re := range []*regexp.Regexp{moneyBefore, moneyAfter} {
		for _, m := range re.FindAllStringSubmatch(body, -1) {
			if !inProfile(m[1], m[2] != "", p) {
				add("body states a price that is not in the profile: " + strings.TrimSpace(m[0]))
			}
		}
	}
}

// inProfile reports whether an amount such as "1,500", "4,000.00" or "4"
// with thousands set is one of the From or To values of the profile's price
// ranges.
func inProfile(amount string, thousands bool, p settings.OwnerProfile) bool {
	value, err := strconv.ParseFloat(strings.ReplaceAll(amount, ",", ""), 64)
	if err != nil {
		return false
	}
	if thousands {
		value *= 1000
	}
	for _, r := range p.PriceRanges {
		if value == float64(r.From) || value == float64(r.To) {
			return true
		}
	}
	return false
}
