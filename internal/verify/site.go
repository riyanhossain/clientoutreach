package verify

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

const (
	maxSubpages     = 2
	maxExcerptRunes = 1500 // of one page, for the model
	maxSentence     = 300  // runes of a closed sentence kept as a signal
)

// subpageWords name the pages that say who a business is and where.
var subpageWords = []string{"contact", "about", "imprint", "impressum"}

// closedWording says a business has closed, is for sale or its domain is
// parked, in the form words returns. A match on its own site rejects the
// lead, so each phrase is one an operating business would not write.
var closedWording = []string{
	"permanently closed", "closed permanently", "no longer in business", "ceased trading", "ceased operations",
	"dauerhaft geschlossen", "définitivement fermé", "fermé définitivement", "cerrado permanentemente",
	"domain is for sale", "buy this domain", "domain may be for sale", "this business is for sale",
	"parked free", "domain parking", "this domain is parked", "parked domain",
}

// legalForms are dropped from the end of a business's name before it is
// looked for on its site.
var legalForms = []string{"llc", "inc", "ltd", "limited", "gmbh", "corp", "co", "plc", "ag", "sa", "sarl", "bv"}

// networks are the social networks a site's links are recorded by.
var networks = []struct {
	name, label string
	hosts       []string
}{
	{"facebook", "Facebook profile", []string{"facebook.com", "fb.com"}},
	{"instagram", "Instagram profile", []string{"instagram.com"}},
	{"linkedin", "", []string{"linkedin.com", "lnkd.in"}},
	{"tiktok", "TikTok profile", []string{"tiktok.com"}},
	{"x", "X profile", []string{"x.com", "twitter.com"}},
	{"youtube", "YouTube channel", []string{"youtube.com", "youtu.be"}},
}

// readSite reads the lead's home page and up to two of its contact, about
// or imprint pages, then one profile on each network they link to, and
// sets the site's signals.
func (s *Service) readSite(ctx context.Context, lead leads.Lead, rd *reading) error {
	check, _, err := sitecheck.Latest(ctx, s.db, lead.ID)
	if err != nil {
		return err
	}
	rd.signals.Current = !slices.ContainsFunc(check.Findings,
		func(f sitecheck.Finding) bool { return f.Code == sitecheck.OutdatedYear })
	home, ok, err := s.readPage(ctx, lead.Website, lead.Domain)
	if err != nil || !ok {
		return err
	}
	own := []sitecheck.Page{home}
	for _, link := range subpages(home, lead.Domain) {
		p, ok, err := s.readPage(ctx, link, lead.Domain)
		if err != nil {
			return err
		}
		if ok {
			own = append(own, p)
		}
	}
	var text strings.Builder
	for _, p := range own {
		rd.add(p, "Website")
		text.WriteString(p.Text + " ")
	}
	w := words(text.String())
	rd.signals.Reachable = true
	rd.signals.NameOnSite = has(w, businessName(lead.Name))
	rd.signals.CityMatches = has(w, lead.City)
	rd.signals.Closed = closedSentence(text.String())
	return s.readProfiles(ctx, own, rd)
}

// readPage reads rawURL and reports false for a page that cannot be read or
// that ended up off domain, when domain is set. Only a cancelled ctx is an
// error.
func (s *Service) readPage(ctx context.Context, rawURL, domain string) (sitecheck.Page, bool, error) {
	p, err := s.ck.Read(ctx, rawURL)
	if ctx.Err() != nil {
		return sitecheck.Page{}, false, ctx.Err()
	}
	return p, err == nil && (domain == "" || leads.NormalizeDomain(p.FinalURL) == domain), nil
}

// readProfiles records the networks the lead's pages link to and reads the
// first profile on each. The pacer refuses LinkedIn's.
func (s *Service) readProfiles(ctx context.Context, own []sitecheck.Page, rd *reading) error {
	for _, p := range own {
		for _, link := range p.Links {
			name, label := networkOf(hostOf(link))
			if name == "" || slices.Contains(rd.signals.Networks, name) {
				continue
			}
			rd.signals.Networks = append(rd.signals.Networks, name)
			profile, ok, err := s.readPage(ctx, link, "")
			if err != nil {
				return err
			}
			if ok {
				rd.add(profile, label)
			}
		}
	}
	slices.Sort(rd.signals.Networks)
	return nil
}

// add keeps a page read as an excerpt for the model and as a source.
func (rd *reading) add(p sitecheck.Page, title string) {
	text := p.Text
	if utf8.RuneCountInString(text) > maxExcerptRunes {
		text = string([]rune(text)[:maxExcerptRunes])
	}
	rd.pages = append(rd.pages, excerpt{URL: p.FinalURL, Text: text})
	rd.sources = append(rd.sources, Result{Title: title, URL: p.FinalURL})
}

// subpages returns up to two links of home on domain whose path names a
// contact, about or imprint page.
func subpages(home sitecheck.Page, domain string) []string {
	var out []string
	for _, link := range home.Links {
		if len(out) == maxSubpages {
			break
		}
		u, err := url.Parse(link)
		if err != nil || link == home.FinalURL || slices.Contains(out, link) || leads.NormalizeDomain(link) != domain {
			continue
		}
		path := strings.ToLower(u.Path)
		if slices.ContainsFunc(subpageWords, func(w string) bool { return strings.Contains(path, w) }) {
			out = append(out, link)
		}
	}
	return out
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// networkOf names the social network host belongs to, with the title of a
// profile there, or returns "" for any other host.
func networkOf(host string) (name, label string) {
	for _, n := range networks {
		for _, h := range n.hosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				return n.name, n.label
			}
		}
	}
	return "", ""
}

// words returns s in lower case, apostrophes dropped and every other run of
// characters that are not letters or digits made one space, with a space at
// each end, so a phrase is found only as whole words.
func words(s string) string {
	var b strings.Builder
	b.WriteByte(' ')
	space := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r == '\'' || r == '’':
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		case !space:
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}
	return b.String()
}

// has reports whether phrase appears as whole words in w, which words
// returned.
func has(w, phrase string) bool {
	p := words(phrase)
	return p != " " && strings.Contains(w, p)
}

// businessName is name without a legal form at its end.
func businessName(name string) string {
	f := strings.Fields(words(name))
	for len(f) > 1 && slices.Contains(legalForms, f[len(f)-1]) {
		f = f[:len(f)-1]
	}
	return strings.Join(f, " ")
}

// closedSentence returns the first sentence of text that says the business
// has closed, is for sale or is a parked domain, or "".
func closedSentence(text string) string {
	for text != "" {
		end := strings.IndexAny(text, ".!?") + 1
		if end == 0 {
			end = len(text)
		}
		sentence := strings.TrimSpace(text[:end])
		text = text[end:]
		w := words(sentence)
		if slices.ContainsFunc(closedWording, func(p string) bool { return strings.Contains(w, " "+p+" ") }) {
			if utf8.RuneCountInString(sentence) > maxSentence {
				sentence = string([]rune(sentence)[:maxSentence])
			}
			return sentence
		}
	}
	return ""
}
