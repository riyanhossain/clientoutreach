package message

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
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

	// topLevelDomains are the common generic top-level domains and every
	// two-letter country code in the IANA root zone (version 2026111600).
	topLevelDomains = "com org net edu gov mil int info biz app dev xyz online site website shop " +
		"store tech blog cloud page design studio agency digital media art " +
		"ac ad ae af ag ai al am ao aq ar as at au aw ax az ba bb bd be bf bg bh bi bj bm bn bo " +
		"br bs bt bv bw by bz ca cc cd cf cg ch ci ck cl cm cn co cr cu cv cw cx cy cz de dj dk " +
		"dm do dz ec ee eg er es et eu fi fj fk fm fo fr ga gb gd ge gf gg gh gi gl gm gn gp gq " +
		"gr gs gt gu gw gy hk hm hn hr ht hu id ie il im in io iq ir is it je jm jo jp ke kg kh " +
		"ki km kn kp kr kw ky kz la lb lc li lk lr ls lt lu lv ly ma mc md me mg mh mk ml mm mn " +
		"mo mp mq mr ms mt mu mv mw mx my mz na nc ne nf ng ni nl no np nr nu nz om pa pe pf pg " +
		"ph pk pl pm pn pr ps pt pw py qa re ro rs ru rw sa sb sc sd se sg sh si sj sk sl sm sn " +
		"so sr ss st su sv sx sy sz tc td tf tg th tj tk tl tm tn to tr tt tv tw tz ua ug uk us " +
		"uy uz va vc ve vg vi vn vu wf ws ye yt za zm zw"
)

var (
	// urlRe finds links with a scheme or a leading "www.".
	urlRe = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"'()\[\]{}]+`)
	// bareDomainRe finds dotted words with an optional path, such as
	// example.org/pricing; bareDomains keeps those ending in a real
	// top-level domain, so "Node.js" and "v1.2" are not domains.
	bareDomainRe = regexp.MustCompile(`(?i)\b[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:/[^\s<>"'()\[\]{}]*)?`)
	emailRe      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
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
	// A bare domain counts as a link: mail clients make it one.
	for _, link := range append(urlRe.FindAllString(body, -1), bareDomains(body)...) {
		link = strings.TrimRight(link, ".,;:!?")
		if host := hostOf(link); host == "" || !slices.Contains(allowed, host) {
			add(fmt.Sprintf("body links to %s, which is not the booking link, a portfolio site "+
				"or the lead's site", link))
		}
	}
}

// bareDomains finds sites named without a scheme or "www.", such as
// example.org/pricing. Links and email addresses are blanked out first
// because they are checked on their own.
func bareDomains(body string) []string {
	rest := emailRe.ReplaceAllString(urlRe.ReplaceAllString(body, " "), " ")
	var domains []string
	for _, word := range bareDomainRe.FindAllString(rest, -1) {
		host, _, _ := strings.Cut(word, "/")
		tld := host[strings.LastIndex(host, ".")+1:]
		// "slowly.It" is a missing space between sentences, not a domain.
		if isCapitalised(tld) || !slices.Contains(strings.Fields(topLevelDomains), strings.ToLower(tld)) {
			continue
		}
		domains = append(domains, word)
	}
	return domains
}

// isCapitalised reports whether s starts with an upper-case letter followed
// by a lower-case one, like a word that opens a sentence.
func isCapitalised(s string) bool {
	return len(s) > 1 && unicode.IsUpper(rune(s[0])) && unicode.IsLower(rune(s[1]))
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
