package posts

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const (
	// Bluesky (app.bsky.feed.post lexicon, https://atproto.com/specs/lexicon):
	// maxGraphemes is 300 Unicode Extended Grapheme Clusters and maxLength is
	// 3,000 UTF-8 bytes.
	blueskyMaxGraphemes = 300
	blueskyMaxBytes     = 3000

	// Mastodon (https://docs.joinmastodon.org/user/posting/ and
	// app/validators/status_length_validator.rb): default limit is 500 grapheme
	// clusters, with every http:// or https:// URL counted as 23 characters
	// regardless of its actual length.
	mastodonMaxGraphemes = 500
	mastodonURLChars     = 23

	// LinkedIn Posts API commentary limit
	// (https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/posts-api).
	linkedinMaxChars = 3000

	// topLevelDomains are common generic top-level domains plus the two-letter
	// country codes from the IANA root zone, and .example / .social for tests
	// and social handles.
	topLevelDomains = "com org net edu gov mil int info biz app dev xyz online site website shop " +
		"store tech blog cloud page design studio agency digital media art social example " +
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
	// httpURLRe matches explicit http(s) URLs for Mastodon's 23-char URL counting.
	httpURLRe = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'()\[\]{}]+`)
	// urlRe finds links with a scheme or a leading "www.".
	urlRe = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"'()\[\]{}]+`)
	// bareDomainRe finds dotted words with an optional path; bareDomains filters
	// them to known TLDs so "Node.js" and "v1.2" are ignored.
	bareDomainRe = regexp.MustCompile(`(?i)\b[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:/[^\s<>"'()\[\]{}]*)?`)
	emailRe      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// mentionRe matches @handle, @handle.domain and @user@server when not
	// immediately preceded by an email local-part character.
	mentionRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9._%+-])(@[A-Za-z0-9_](?:[A-Za-z0-9_-]|\.[A-Za-z0-9_-])*(?:@[A-Za-z0-9](?:[A-Za-z0-9-]|\.[A-Za-z0-9-])*)?)`)
	angleRe   = regexp.MustCompile(`<[/!]?[A-Za-z][^<>\n]*>`)
	tagNameRe = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	bracketRe = regexp.MustCompile(`\[[^\[\]\n]*\]|\{\{?[^{}\n]*\}?\}`)
	mdLinkRe  = regexp.MustCompile(`\[[^\[\]\n]+\]\([^()\n]+\)`)
	mdHeadRe  = regexp.MustCompile(`(?m)^#{1,6}[ \t]+\S`)
	mdCodeRe  = regexp.MustCompile("```|`[^`\\n]+`")
	mdBoldRe  = regexp.MustCompile(`\*\*[^*\s\n](?:[^*\n]*[^*\s\n])?\*\*|(?:^|[^A-Za-z0-9_])__[^_\s\n](?:[^_\n]*[^_\s\n])__(?:$|[^A-Za-z0-9_])`)
	mdItalRe  = regexp.MustCompile(`(?:^|[^A-Za-z0-9*])\*[^*\s\n](?:[^*\n]*[^*\s\n])?\*(?:$|[^A-Za-z0-9*])`)

	tldSet = buildTLDSet()
)

func buildTLDSet() map[string]bool {
	set := make(map[string]bool)
	for _, f := range strings.Fields(topLevelDomains) {
		set[f] = true
	}
	return set
}

// Limit returns the character limit for network, or 0 for an unknown network.
func Limit(network string) int {
	switch network {
	case "bluesky":
		return blueskyMaxGraphemes
	case "mastodon":
		return mastodonMaxGraphemes
	case "linkedin":
		return linkedinMaxChars
	}
	return 0
}

// Validate lists every rule body breaks for networks and profile p, as plain
// sentences. An empty slice means the post may be approved and published.
func Validate(body string, networks []string, p settings.OwnerProfile) []string {
	if strings.TrimSpace(body) == "" {
		return []string{"Post text is empty."}
	}
	var problems []string
	add := func(problem string) {
		if !slices.Contains(problems, problem) {
			problems = append(problems, problem)
		}
	}
	checkLength(body, networks, add)
	checkMentions(body, add)
	checkMarkupAndPlaceholders(body, add)
	checkLinks(body, p, add)
	return problems
}

func checkLength(body string, networks []string, add func(string)) {
	sorted := slices.Clone(networks)
	slices.SortFunc(sorted, func(a, b string) int {
		if c := cmp.Compare(Limit(a), Limit(b)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	sorted = slices.Compact(sorted)

	// Check shortest limit first so a post that exceeds multiple networks gets
	// one clear message citing the tightest limit.
	lengthProblem := false
	for _, net := range sorted {
		limit := Limit(net)
		if limit == 0 {
			add(fmt.Sprintf("Unknown network %q.", net))
			continue
		}
		if lengthProblem {
			continue
		}
		if msg := exceedsNetwork(body, net); msg != "" {
			add(msg)
			lengthProblem = true
		}
	}
}

func exceedsNetwork(body, network string) string {
	switch network {
	case "bluesky":
		if n := uniseg.GraphemeClusterCount(body); n > blueskyMaxGraphemes {
			return fmt.Sprintf("Post is %d characters, over the %d-character limit for bluesky.", n, blueskyMaxGraphemes)
		}
		if len(body) > blueskyMaxBytes {
			return fmt.Sprintf("Post is %d bytes, over the %d-byte limit for bluesky.", len(body), blueskyMaxBytes)
		}
	case "mastodon":
		if n := mastodonLength(body); n > mastodonMaxGraphemes {
			return fmt.Sprintf("Post is %d characters, over the %d-character limit for mastodon.", n, mastodonMaxGraphemes)
		}
	case "linkedin":
		if n := utf8.RuneCountInString(body); n > linkedinMaxChars {
			return fmt.Sprintf("Post is %d characters, over the %d-character limit for linkedin.", n, linkedinMaxChars)
		}
	}
	return ""
}

// mastodonLength counts grapheme clusters after replacing every http(s) URL
// with Mastodon's 23-character placeholder (preserving trailing punctuation).
func mastodonLength(body string) int {
	placeholder := strings.Repeat("x", mastodonURLChars)
	normalized := httpURLRe.ReplaceAllStringFunc(body, func(raw string) string {
		trimmed := strings.TrimRight(raw, ".,;:!?")
		return placeholder + raw[len(trimmed):]
	})
	return uniseg.GraphemeClusterCount(normalized)
}

func checkMentions(body string, add func(string)) {
	for _, m := range mentionRe.FindAllStringSubmatch(body, -1) {
		add(fmt.Sprintf("Post mentions %s; posts must not mention or tag accounts.", m[1]))
	}
}

func checkMarkupAndPlaceholders(body string, add func(string)) {
	hasMarkup := false
	for _, tag := range angleRe.FindAllString(body, -1) {
		if isHTML(tag) {
			hasMarkup = true
		} else {
			add(fmt.Sprintf("Post contains a placeholder: %s.", tag))
		}
	}
	if mdLinkRe.MatchString(body) || mdHeadRe.MatchString(body) ||
		mdCodeRe.MatchString(body) || mdBoldRe.MatchString(body) || mdItalRe.MatchString(body) {
		hasMarkup = true
	}
	if hasMarkup {
		add("Post contains markup; posts must be plain text.")
	}
	// Blank out Markdown links before checking bracket placeholders so
	// [label](url) reports markup rather than a bracket placeholder.
	withoutMDLinks := mdLinkRe.ReplaceAllString(body, " ")
	for _, placeholder := range bracketRe.FindAllString(withoutMDLinks, -1) {
		add(fmt.Sprintf("Post contains a placeholder: %s.", placeholder))
	}
}

func isHTML(tag string) bool {
	inner := tag[1 : len(tag)-1]
	return strings.HasPrefix(inner, "/") || strings.HasPrefix(inner, "!") ||
		strings.HasSuffix(inner, "/") || strings.Contains(inner, "=") || tagNameRe.MatchString(inner)
}

func checkLinks(body string, p settings.OwnerProfile, add func(string)) {
	allowed := allowedHosts(p)
	for _, link := range append(urlRe.FindAllString(body, -1), bareDomains(body)...) {
		link = strings.TrimRight(link, ".,;:!?")
		if host := hostOf(link); host == "" || !slices.Contains(allowed, host) {
			add(fmt.Sprintf("Post links to %s, which is not the booking link or a portfolio site.", link))
		}
	}
}

func allowedHosts(p settings.OwnerProfile) []string {
	var hosts []string
	if h := hostOf(p.BookingURL); h != "" {
		hosts = append(hosts, h)
	}
	for _, item := range p.Portfolio {
		if h := hostOf(item.URL); h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// bareDomains finds domains written without a scheme or "www.". Full URLs,
// emails and @mentions are blanked out first so they are not double-reported.
func bareDomains(body string) []string {
	rest := urlRe.ReplaceAllString(body, " ")
	rest = emailRe.ReplaceAllString(rest, " ")
	rest = mentionRe.ReplaceAllString(rest, " ")
	var domains []string
	for _, word := range bareDomainRe.FindAllString(rest, -1) {
		host, _, _ := strings.Cut(word, "/")
		tld := host[strings.LastIndex(host, ".")+1:]
		if isCapitalised(tld) || !tldSet[strings.ToLower(tld)] {
			continue
		}
		domains = append(domains, word)
	}
	return domains
}

func isCapitalised(s string) bool {
	return len(s) > 1 && unicode.IsUpper(rune(s[0])) && unicode.IsLower(rune(s[1]))
}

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
