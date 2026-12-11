package leads

import (
	"net/url"
	"strings"
	"unicode"
)

// NormalizeDomain returns the host of a web address in the form leads are
// compared by: lower case, without scheme, "www.", port, path, query,
// fragment or trailing dot. It returns "" for empty input and for anything
// that is not a dotted host name.
func NormalizeDomain(s string) string {
	u, ok := parseWebAddress(s)
	if !ok {
		return ""
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	host = strings.TrimPrefix(host, "www.")
	if !validHost(host) {
		return ""
	}
	return host
}

// parseWebAddress parses s in lower case. Websites are often written without
// a scheme ("example.com/contact"), which url.Parse reads as a path or an
// opaque value, so those are parsed as http.
func parseWebAddress(s string) (*url.URL, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return nil, false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		u, err = url.Parse("http://" + s)
	}
	return u, err == nil
}

// validHost reports whether host has at least two labels, each made of
// letters, digits and hyphens.
func validHost(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || strings.ContainsFunc(label, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-'
		}) {
			return false
		}
	}
	return true
}

// NormalizeEmail returns an address trimmed and in lower case, or "" when it
// does not have exactly one "@" with a dotted domain after it, or when a mail
// server would refuse its local part (see validLocal). Dots and "+tags" in
// the local part are kept: they are a different mailbox at most providers,
// and suppressing or merging on a guess would be wrong.
func NormalizeEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	local, domain, ok := strings.Cut(s, "@")
	if !ok || !validLocal(local) || strings.Contains(domain, "@") || strings.ContainsFunc(s, unicode.IsSpace) {
		return ""
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return ""
	}
	return s
}

// validLocal reports whether local is an unquoted local part as RFC 5321
// allows it: 1 to 64 characters from letters, digits and
// ".!#$%&'*+/=?^_{|}~-", with no dot at either end and no two dots in a row.
func validLocal(local string) bool {
	if local == "" || len(local) > 64 || local[0] == '.' || local[len(local)-1] == '.' ||
		strings.Contains(local, "..") {
		return false
	}
	return !strings.ContainsFunc(local, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune(".!#$%&'*+/=?^_{|}~-", r))
	})
}

// normalizeHandle returns a social handle in lower case without its leading
// "@", or "" when nothing is left or it contains spaces.
func normalizeHandle(s string) string {
	h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
	if h == "" || strings.ContainsFunc(h, unicode.IsSpace) {
		return ""
	}
	return h
}
