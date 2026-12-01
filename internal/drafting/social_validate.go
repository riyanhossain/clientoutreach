package drafting

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// socialTLDs are common generic top-level domains, every two-letter country
// code in the IANA root zone, and .example / .social for tests and handles.
const socialTLDs = "com org net edu gov mil int info biz app dev xyz online site website shop " +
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

var (
	socialURLRe        = regexp.MustCompile(`(?i)\b(?:https?://|ftp://|mailto:|www\.)[^\s<>"'()\[\]{}]+`)
	socialBareDomainRe = regexp.MustCompile(`(?i)\b[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:/[^\s<>"'()\[\]{}]*)?`)
	socialEmailRe      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	socialAngleRe      = regexp.MustCompile(`<[/!]?[A-Za-z][^<>\n]*>`)
	socialTagNameRe    = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	socialBracketRe    = regexp.MustCompile(`\[[^\[\]\n]*\]|\{\{?[^{}\n]*\}?\}`)
	socialMDLinkRe     = regexp.MustCompile(`\[[^\[\]\n]+\]\([^()\n]+\)`)
	socialMDHeadRe     = regexp.MustCompile(`(?m)^#{1,6}[ \t]+\S`)
	socialMDCodeRe     = regexp.MustCompile("```|`[^`\\n]+`")
	socialMDBoldRe     = regexp.MustCompile(`\*\*[^*\s\n](?:[^*\n]*[^*\s\n])?\*\*|(?:^|[^A-Za-z0-9_])__[^_\s\n](?:[^_\n]*[^_\s\n])__(?:$|[^A-Za-z0-9_])`)
	socialMDItalRe     = regexp.MustCompile(`(?:^|[^A-Za-z0-9*])\*[^*\s\n](?:[^*\n]*[^*\s\n])?\*(?:$|[^A-Za-z0-9*])`)
)

// ValidateSocial lists what stops body from being sent for action ("comment",
// "connect" or "message") and profile p; an empty slice means it may be sent.
// Both drafting and the approval screen call it so an owner edit cannot pass
// approval and be refused at send.
func ValidateSocial(body, action string, p settings.OwnerProfile) []string {
	var maxChars int
	var allowBooking bool
	switch action {
	case "comment":
		maxChars = maxCommentChars
	case "connect":
		maxChars = maxConnectChars
	case "message":
		maxChars, allowBooking = maxMessageChars, true
	default:
		return []string{fmt.Sprintf("unknown social action %q", action)}
	}
	if strings.TrimSpace(body) == "" {
		return []string{"body is empty"}
	}
	var problems []string
	add := func(problem string) {
		if !slices.Contains(problems, problem) {
			problems = append(problems, problem)
		}
	}
	if n := len(utf16.Encode([]rune(body))); n > maxChars {
		add(fmt.Sprintf("body is %d characters; the limit for %s is %d", n, action, maxChars))
	}
	if strings.ContainsFunc(body, unicode.IsControl) {
		add("body must be one paragraph with no line breaks or tabs")
	}
	checkSocialMarkupAndPlaceholders(body, add)
	checkSocialLinks(body, allowBooking, p.BookingURL, add)
	return problems
}

func validateSocialDraft(body string, m socialMotion, p settings.OwnerProfile) []string {
	return ValidateSocial(body, m.action, p)
}

func checkSocialMarkupAndPlaceholders(body string, add func(string)) {
	hasMarkup := false
	for _, tag := range socialAngleRe.FindAllString(body, -1) {
		if isSocialHTML(tag) {
			hasMarkup = true
		} else {
			add("body contains a placeholder: " + tag)
		}
	}
	if socialMDLinkRe.MatchString(body) || socialMDHeadRe.MatchString(body) ||
		socialMDCodeRe.MatchString(body) || socialMDBoldRe.MatchString(body) || socialMDItalRe.MatchString(body) {
		hasMarkup = true
	}
	if hasMarkup {
		add("body contains markup; drafts must be plain text")
	}
	// Blank out Markdown links before checking bracket placeholders so
	// [label](url) reports markup rather than a bracket placeholder.
	withoutMDLinks := socialMDLinkRe.ReplaceAllString(body, " ")
	for _, placeholder := range socialBracketRe.FindAllString(withoutMDLinks, -1) {
		add("body contains a placeholder: " + placeholder)
	}
}

func isSocialHTML(tag string) bool {
	inner := tag[1 : len(tag)-1]
	return strings.HasPrefix(inner, "/") || strings.HasPrefix(inner, "!") ||
		strings.HasSuffix(inner, "/") || strings.Contains(inner, "=") || socialTagNameRe.MatchString(inner)
}

func checkSocialLinks(body string, allowBooking bool, bookingURL string, add func(string)) {
	for _, link := range append(socialURLRe.FindAllString(body, -1), socialBareDomains(body)...) {
		link = strings.TrimRight(link, ".,;:!?")
		if allowBooking && sameBookingURL(link, bookingURL) {
			continue
		}
		add("body contains a disallowed link: " + link)
	}
}

func socialBareDomains(body string) []string {
	rest := socialURLRe.ReplaceAllString(body, " ")
	rest = socialEmailRe.ReplaceAllString(rest, " ")
	tlds := strings.Fields(socialTLDs)
	var domains []string
	for _, word := range socialBareDomainRe.FindAllString(rest, -1) {
		host, _, hasSlash := strings.Cut(word, "/")
		tld := host[strings.LastIndex(host, ".")+1:]
		// Ignore missing spaces after sentence punctuation ("slowly.It") and
		// non-TLD dotted terms ("Node.js", "v1.2").
		if (!hasSlash && isSocialCapitalised(tld)) || !slices.Contains(tlds, strings.ToLower(tld)) {
			continue
		}
		domains = append(domains, word)
	}
	return domains
}

func isSocialCapitalised(s string) bool {
	return len(s) > 1 && unicode.IsUpper(rune(s[0])) && unicode.IsLower(rune(s[1]))
}

func sameBookingURL(link, bookingURL string) bool {
	if strings.TrimSpace(bookingURL) == "" {
		return false
	}
	a, okA := canonicalSocialURL(link)
	b, okB := canonicalSocialURL(bookingURL)
	return okA && okB && a == b
}

func canonicalSocialURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "" {
		return "", false
	}
	if port := u.Port(); port != "" {
		host += ":" + port
	}
	res := host + strings.TrimRight(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		res += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		res += "#" + u.Fragment
	}
	return res, true
}
