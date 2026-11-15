package sitecheck_test

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// cleanPage is a modern page with nothing to report.
const cleanPage = `<!doctype html><html><head>
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/s.css">
<script src="https://cdn.example.org/jquery-3.7.1.min.js"></script>
<script src="/app.js"></script>
</head><body><img src="/logo.png" alt=""><footer>© 2018–2025 Bakery</footer></body></html>`

var cleanAssets = map[string]int{"/s.css": 200, "/app.js": 200, "/logo.png": 200}

func TestFindings(t *testing.T) {
	tests := []struct {
		name       string
		page       string
		status     int            // of "/"; 0 means 200
		assets     map[string]int // overrides cleanAssets
		noRedirect bool           // http serves the page instead of redirecting
		took       time.Duration  // fake time the page takes
		want       []string
		wantDetail string
	}{
		{name: "clean modern page", page: cleanPage, want: []string{}},
		{name: "error status", page: cleanPage, status: 500, want: []string{sitecheck.Unreachable}, wantDetail: "500"},
		{name: "http does not redirect", page: cleanPage, noRedirect: true, want: []string{sitecheck.NoHTTPS}},
		{name: "no viewport", page: strings.Replace(cleanPage, `<meta name="viewport" content="width=device-width, initial-scale=1">`, "", 1),
			want: []string{sitecheck.NotMobile}},
		{name: "slow page", page: cleanPage, took: 4001 * time.Millisecond, want: []string{sitecheck.Slow}, wantDetail: "4001 ms"},
		{name: "page at the slow limit", page: cleanPage, took: 4000 * time.Millisecond, want: []string{}},
		{name: "broken assets", page: cleanPage, assets: map[string]int{"/logo.png": 404, "/app.js": 500},
			want: []string{sitecheck.BrokenAssets}, wantDetail: "/app.js returns 500, /logo.png returns 404"},
		{name: "copyright three years old", page: strings.Replace(cleanPage, "© 2018–2025", "Copyright 2016 - 2023", 1),
			want: []string{sitecheck.OutdatedYear}, wantDetail: "2023"},
		{name: "copyright two years old", page: strings.Replace(cleanPage, "© 2018–2025", "© 2024", 1), want: []string{}},
		{name: "marquee", page: strings.Replace(cleanPage, "<footer>", "<marquee>Sale!</marquee><footer>", 1),
			want: []string{sitecheck.OutdatedPlatform}, wantDetail: "<marquee>"},
		{name: "font", page: strings.Replace(cleanPage, "<footer>", `<font color="red">Hi</font><footer>`, 1),
			want: []string{sitecheck.OutdatedPlatform}, wantDetail: "<font>"},
		{name: "frameset", page: strings.Replace(cleanPage, `<body><img src="/logo.png" alt=""><footer>© 2018–2025 Bakery</footer></body>`,
			`<frameset><frame src="/menu.html"></frameset>`, 1),
			want: []string{sitecheck.OutdatedPlatform}, wantDetail: "<frameset>"},
		{name: "flash", page: strings.Replace(cleanPage, "<footer>", `<embed src="/intro.swf"><footer>`, 1),
			assets: map[string]int{"/intro.swf": 200}, want: []string{sitecheck.OutdatedPlatform}, wantDetail: "Flash"},
		{name: "jquery 1.x", page: strings.Replace(cleanPage, "jquery-3.7.1", "ajax/libs/jquery/1.12.4/jquery", 1),
			want: []string{sitecheck.OutdatedPlatform}, wantDetail: "jQuery 1.x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assets := map[string]int{}
			for p, s := range cleanAssets {
				assets[p] = s
			}
			for p, s := range tt.assets {
				assets[p] = s
			}
			var ck *sitecheck.Checker
			var c *clock.Fake
			home := page(tt.page, assets)
			secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/" {
					c.Advance(tt.took)
					if tt.status != 0 {
						w.WriteHeader(tt.status)
						return
					}
				}
				home(w, r)
			})
			var plain http.Handler = toHTTPS
			if tt.noRedirect {
				plain = home
			}
			ck, c = newChecker(serveSite(t, "example.com", secure, plain))

			r := mustCheck(t, ck, "example.com")

			if got := codes(r.Findings); !slices.Equal(got, tt.want) {
				t.Fatalf("codes = %v, want %v (findings %+v)", got, tt.want, r.Findings)
			}
			if tt.wantDetail != "" && !strings.Contains(r.Findings[0].Detail, tt.wantDetail) {
				t.Errorf("detail = %q, want it to contain %q", r.Findings[0].Detail, tt.wantDetail)
			}
			for _, f := range r.Findings {
				if f.Detail == "" {
					t.Errorf("finding %s has no detail", f.Code)
				}
			}
		})
	}
}

func TestCleanPageReportsFinalURLStatusAndLoadTime(t *testing.T) {
	var c *clock.Fake
	home := page(cleanPage, cleanAssets)
	secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			c.Advance(1200 * time.Millisecond)
		}
		home(w, r)
	})
	ck, c := newChecker(serveSite(t, "example.com", secure, toHTTPS))

	r := mustCheck(t, ck, "http://example.com")

	if r.FinalURL != "https://example.com/" || r.Status != 200 || r.LoadMs != 1200 {
		t.Errorf("got FinalURL %q, Status %d, LoadMs %d; want https://example.com/, 200, 1200", r.FinalURL, r.Status, r.LoadMs)
	}
}

func TestUnreachableReportsOnlyThatFinding(t *testing.T) {
	// Every other rule would fire on this page.
	const bad = `<html><body><marquee>Hi</marquee><img src="/x.png">© 2010 info@example.com</body></html>`
	tests := []struct {
		name          string
		secure, plain http.Handler
		detail        string
	}{
		{name: "error status", plain: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(bad))
		}), detail: "status 503"},
		{name: "connection refused", detail: "connection failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ck, _ := newChecker(serveSite(t, "example.com", tt.secure, tt.plain))
			wantOnlyUnreachable(t, mustCheck(t, ck, "example.com"), tt.detail)
		})
	}
}

func TestNonHTMLIsUnreachable(t *testing.T) {
	pdf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write([]byte("%PDF-1.4 <html><body>info@example.com</body></html>"))
	})
	ck, _ := newChecker(serveSite(t, "example.com", pdf, toHTTPS))

	r := mustCheck(t, ck, "example.com")

	wantOnlyUnreachable(t, r, "not html")
	if r.Status != 200 {
		t.Errorf("status = %d, want 200", r.Status)
	}
}

func TestRobotsDisallowIsRespected(t *testing.T) {
	tests := []struct {
		name      string
		robots    string
		wantFetch bool
	}{
		{name: "disallowed for every agent", robots: "User-agent: *\nDisallow: /\n", wantFetch: false},
		{name: "disallowed in a shared group", robots: "User-agent: otherbot\nUser-agent: *\nDisallow: /shop # all\n", wantFetch: false},
		{name: "disallowed for another agent only", robots: "User-agent: otherbot\nDisallow: /\n\nUser-agent: *\nDisallow: /private\n", wantFetch: true},
		{name: "longer allow wins", robots: "User-agent: *\nDisallow: /\nAllow: /shop\n", wantFetch: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fetched atomic.Bool
			home := page(cleanPage, cleanAssets)
			secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/robots.txt":
					w.Write([]byte(tt.robots))
				case "/shop/":
					fetched.Store(true)
					r.URL.Path = "/"
					home(w, r)
				default:
					home(w, r)
				}
			})
			ck, _ := newChecker(serveSite(t, "example.com", secure, toHTTPS))

			r := mustCheck(t, ck, "https://example.com/shop/")

			if fetched.Load() != tt.wantFetch {
				t.Fatalf("page fetched = %v, want %v", fetched.Load(), tt.wantFetch)
			}
			if !tt.wantFetch {
				wantOnlyUnreachable(t, r, "robots")
			}
		})
	}
}

// homeFetchedUnder checks example.com with robots as its robots.txt and
// reports whether the home page was fetched.
func homeFetchedUnder(t *testing.T, robots string) (bool, sitecheck.Result) {
	t.Helper()
	var fetched atomic.Bool
	home := page(cleanPage, cleanAssets)
	secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte(robots))
		case "/":
			fetched.Store(true)
			home(w, r)
		default:
			home(w, r)
		}
	})
	ck, _ := newChecker(serveSite(t, "example.com", secure, toHTTPS))
	r := mustCheck(t, ck, "https://example.com/")
	return fetched.Load(), r
}

func TestRobotsWildcardDisallowBlocksRoot(t *testing.T) {
	fetched, r := homeFetchedUnder(t, "User-agent: *\nDisallow: /*\n")
	if fetched {
		t.Fatal("home page fetched, want it blocked by Disallow: /*")
	}
	wantOnlyUnreachable(t, r, "robots")
}

func TestRobotsWildcardAllowDoesNotOverrideDisallow(t *testing.T) {
	fetched, r := homeFetchedUnder(t, "User-agent: *\nDisallow: /\nAllow: /*.css\n")
	if fetched {
		t.Fatal("home page fetched, want a wildcard Allow never to grant permission")
	}
	wantOnlyUnreachable(t, r, "robots")
}

func TestRobotsDollarAnchorDisallow(t *testing.T) {
	fetched, r := homeFetchedUnder(t, "User-agent: *\nDisallow: /$\n")
	if fetched {
		t.Fatal("home page fetched, want it blocked by Disallow: /$")
	}
	wantOnlyUnreachable(t, r, "robots")
}
