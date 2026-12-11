package verify_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/verify"
)

func TestRobotsRefusalIsHonoured(t *testing.T) {
	home := `<html><body><h1>Harbor Dental</h1><p>Springfield.</p>
<a href="/contact">Contact</a><a href="/about">About</a><a href="https://www.facebook.com/harbordental">Facebook</a></body></html>`
	hosts := map[string]http.Handler{
		"clinic.example": htmlSite(map[string]string{"/": home, "/about": "<p>About Harbor Dental.</p>",
			"/contact": "<p>Call us.</p>", "/robots.txt": "User-agent: *\nDisallow: /contact\n"}),
		"www.facebook.com": htmlSite(map[string]string{"/harbordental": "<p>Harbor Dental</p>",
			"/robots.txt": "User-agent: *\nDisallow: /\n"}),
	}
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")

	e.mustRun(l.ID)

	urls := e.sites.urls()
	for _, refused := range []string{"http://clinic.example/contact", "https://www.facebook.com/harbordental"} {
		if slices.Contains(urls, refused) {
			t.Errorf("requested %s, which robots.txt refuses", refused)
		}
	}
	for _, read := range []string{"http://clinic.example/about", "https://www.facebook.com/robots.txt"} {
		if !slices.Contains(urls, read) {
			t.Errorf("requests %v, want %s", urls, read)
		}
	}
	if got := e.signals(l.ID)["networks"]; !slices.Equal(toStrings(got), []string{"facebook"}) {
		t.Errorf("networks = %v, want facebook recorded though its profile was not read", got)
	}
}

func TestARefusedHomePageLeavesTheSiteUnreachable(t *testing.T) {
	hosts := map[string]http.Handler{"clinic.example": htmlSite(map[string]string{"/": homePage,
		"/robots.txt": "User-agent: *\nDisallow: /\n"})}
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")

	e.mustRun(l.ID)

	if slices.Contains(e.sites.urls(), "http://clinic.example/") {
		t.Error("requested the home page, which robots.txt refuses")
	}
	if v := e.latest(l.ID); v.Verdict != verify.Unsure || v.Reason != "Its website could not be read." {
		t.Errorf("verdict = %+v, want unsure for an unreadable site", v)
	}
}

func TestAHomePageThatLeavesItsDomainIsNotTheLeadsSite(t *testing.T) {
	hosts := map[string]http.Handler{
		"clinic.example":  http.RedirectHandler("http://parking.example/", http.StatusFound),
		"parking.example": htmlSite(map[string]string{"/": homePage}),
	}
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")

	e.mustRun(l.ID)

	if v := e.latest(l.ID); v.Verdict != verify.Unsure || v.Reason != "Its website could not be read." {
		t.Errorf("verdict = %+v, want unsure: the page it ends on is another domain's", v)
	}
}

func TestNoLinkedInAddressIsEverRequested(t *testing.T) {
	home := `<html><body><h1>Harbor Dental</h1><p>Springfield.</p>
<a href="https://www.linkedin.com/company/harbor-dental">LinkedIn</a><a href="https://lnkd.in/harbor">Short</a>
<a href="/about">About</a></body></html>`
	toLinkedIn := http.RedirectHandler("https://linkedin.com/company/harbor-dental", http.StatusFound)
	hosts := map[string]http.Handler{
		"clinic.example":   http.NewServeMux(),
		"www.linkedin.com": htmlSite(map[string]string{"/company/harbor-dental": "<p>Harbor Dental</p>"}),
		"linkedin.com":     htmlSite(map[string]string{"/company/harbor-dental": "<p>Harbor Dental</p>"}),
		"lnkd.in":          toLinkedIn,
	}
	mux := hosts["clinic.example"].(*http.ServeMux)
	mux.Handle("/", htmlSite(map[string]string{"/": home}))
	mux.Handle("/about", toLinkedIn)
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")

	e.mustRun(l.ID)

	for _, u := range e.sites.urls() {
		if strings.Contains(u, "linkedin.com") || strings.Contains(u, "lnkd.in") {
			t.Errorf("requested %s", u)
		}
	}
	if !slices.Contains(e.sites.urls(), "http://clinic.example/about") {
		t.Errorf("requests %v, want the about page asked for (and its redirect refused)", e.sites.urls())
	}
	if got := e.signals(l.ID)["networks"]; !slices.Equal(toStrings(got), []string{"linkedin"}) {
		t.Errorf("networks = %v, want linkedin recorded", got)
	}
}

func TestRequestsToAHostAreASecondApart(t *testing.T) {
	home := `<html><body><h1>Harbor Dental</h1><p>Springfield.</p>
<a href="/contact">Contact</a><a href="/impressum">Imprint</a><a href="/services">Services</a></body></html>`
	hosts := map[string]http.Handler{"clinic.example": htmlSite(map[string]string{"/": home,
		"/contact": "<p>Call us.</p>", "/impressum": "<p>Harbor Dental LLC</p>", "/services": "<p>Cleaning.</p>"})}
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply}})
	l := e.addLead("Harbor Dental", "http://clinic.example/")

	e.mustRun(l.ID)

	var pages int
	reqs := e.sites.all()
	for i, r := range reqs {
		if !strings.HasSuffix(r.url, "/robots.txt") {
			pages++
		}
		if i > 0 && r.at.Sub(reqs[i-1].at) < time.Second {
			t.Errorf("%s came %v after %s, want a second apart", r.url, r.at.Sub(reqs[i-1].at), reqs[i-1].url)
		}
	}
	if pages != 3 || slices.Contains(e.sites.urls(), "http://clinic.example/services") {
		t.Errorf("requests %v, want the home page and two of its contact, about or imprint pages", e.sites.urls())
	}
}

func TestADomainRegisteredLatelyIsACaution(t *testing.T) {
	bootstrap := `{"version":"1.0","services":[[["org"],["https://rdap.org.example/"]],
[["example"],["http://rdap.example/","https://rdap.example/"]]]}`
	record := `{"objectClassName":"domain","ldhName":"clinic.example",
"events":[{"eventAction":"last changed","eventDate":"2026-12-01T00:00:00Z"},{"eventAction":"registration","eventDate":"2026-11-12T09:00:00Z"}]}`
	hosts := clinic(homePage)
	hosts["data.iana.org"] = htmlSite(map[string]string{"/rdap/dns.json": bootstrap})
	hosts["rdap.example"] = htmlSite(map[string]string{"/domain/clinic.example": record})
	e := newEnv(t, setup{hosts: hosts, replies: []string{verifiedReply, verifiedReply}})
	l := e.addLead("Harbor Dental", "http://www.clinic.example/")

	e.mustRun(l.ID)

	sg := e.signals(l.ID)
	if sg["domain_age_days"] != float64(30) || sg["new_domain"] != true {
		t.Errorf("signals = %v, want a domain 30 days old flagged as new", sg)
	}
	if v := e.latest(l.ID); !slices.Contains(v.Sources, verify.Result{Title: "Registry record", URL: "https://rdap.example/domain/clinic.example"}) {
		t.Errorf("sources = %+v, want the registry record over https", v.Sources)
	}

	e.mustRun(e.addLead("Harbor Dental", "http://shop.clinic.example/").ID)
	var bootstraps int
	for _, u := range e.sites.urls() {
		if u == "https://data.iana.org/rdap/dns.json" {
			bootstraps++
		}
	}
	if bootstraps != 1 {
		t.Errorf("bootstrap fetched %d times, want once: RFC 9224 §8 asks clients to keep it", bootstraps)
	}
}

func toStrings(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, s := range list {
		str, _ := s.(string)
		out = append(out, str)
	}
	return out
}
