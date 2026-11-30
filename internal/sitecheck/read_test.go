package sitecheck_test

import (
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const readMenuPage = `<!doctype html><html><head><title>Acme Bakery</title></head><body>
	<h1>Fresh   Bread</h1>
	<p>Open	Monday
	through&nbsp;&nbsp;Saturday.</p>
	<a href="bread.html">Bread</a>
	<a href="/about">About</a>
	<a href="/about#team">Team</a>
	<a href="/about?lang=en#top">English</a>
	<a href="https://partner.example/coffee#roast">Coffee</a>
	<a href="//cdn.example/catalog">Catalog</a>
	<a href="https://partner.example/coffee">Coffee again</a>
	<a href="#top">Back to top</a>
	<a href="">Empty</a>
	<a>No href</a>
	<a href="mailto:info@bakery.example">Mail</a>
	<a href="javascript:void(0)">JS</a>
	<a href="tel:+15550100">Call</a>
	<a href="ftp://files.example/menu.pdf">FTP</a>
	<a href="http://">Empty host</a>
</body></html>`

func TestReadReturnsVisibleTextAndLinks(t *testing.T) {
	plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/menu":
			http.Redirect(w, r, "/pages/menu.html", http.StatusFound)
		case "/pages/menu.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, readMenuPage)
		default:
			http.NotFound(w, r)
		}
	})
	ck, _ := newChecker(serveSite(t, "bakery.example", nil, plain))

	p, err := ck.Read(t.Context(), "http://bakery.example/menu")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if p.FinalURL != "http://bakery.example/pages/menu.html" || p.Status != http.StatusOK {
		t.Errorf("got (%q, %d), want (http://bakery.example/pages/menu.html, 200)", p.FinalURL, p.Status)
	}
	wantText := "Acme Bakery Fresh Bread Open Monday through Saturday. Bread About Team English Coffee Catalog Coffee again Back to top Empty No href Mail JS Call FTP Empty host"
	if p.Text != wantText {
		t.Errorf("Text = %q, want %q", p.Text, wantText)
	}
	wantLinks := []string{
		"http://bakery.example/pages/bread.html",
		"http://bakery.example/about",
		"http://bakery.example/about?lang=en",
		"https://partner.example/coffee",
		"http://cdn.example/catalog",
	}
	if !slices.Equal(p.Links, wantLinks) {
		t.Errorf("Links = %v, want %v", p.Links, wantLinks)
	}

	t.Run("at most 200 links", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("<html><body>")
		for i := 1; i <= 250; i++ {
			fmt.Fprintf(&b, `<a href="/item/%d">Item %d</a>`, i, i)
		}
		b.WriteString("</body></html>")
		ck, _ := newChecker(serveSite(t, "bakery.example", nil, page(b.String(), nil)))

		p, err := ck.Read(t.Context(), "http://bakery.example/")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(p.Links) != 200 || p.Links[0] != "http://bakery.example/item/1" || p.Links[199] != "http://bakery.example/item/200" {
			t.Errorf("got %d links (%q..), want 200 links item/1..item/200", len(p.Links), p.Links[0])
		}
	})
}

func TestReadHonoursRobots(t *testing.T) {
	tests := []struct {
		name      string
		robots    string
		wantFetch bool
	}{
		{name: "disallowed for every agent", robots: "User-agent: *\nDisallow: /\n", wantFetch: false},
		{name: "disallowed in shared group", robots: "User-agent: otherbot\nUser-agent: *\nDisallow: /shop # all\n", wantFetch: false},
		{name: "wildcard disallow", robots: "User-agent: *\nDisallow: /*\n", wantFetch: false},
		{name: "disallowed for another agent only", robots: "User-agent: otherbot\nDisallow: /\n\nUser-agent: *\nDisallow: /private\n", wantFetch: true},
		{name: "longer allow wins", robots: "User-agent: *\nDisallow: /\nAllow: /shop\n", wantFetch: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fetched atomic.Bool
			secure := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/robots.txt":
					io.WriteString(w, tt.robots)
				case "/shop/":
					fetched.Store(true)
					w.Header().Set("Content-Type", "text/html")
					io.WriteString(w, "<html><body><p>Welcome</p></body></html>")
				default:
					http.NotFound(w, r)
				}
			})
			ck, _ := newChecker(serveSite(t, "example.com", secure, nil))

			p, err := ck.Read(t.Context(), "https://example.com/shop/")

			if fetched.Load() != tt.wantFetch {
				t.Fatalf("page fetched = %v, want %v", fetched.Load(), tt.wantFetch)
			}
			if tt.wantFetch {
				if err != nil || p.Text != "Welcome" {
					t.Fatalf("Read = (%+v, %v), want Welcome with nil error", p, err)
				}
			} else if err == nil {
				t.Fatalf("Read succeeded (%+v), want robots error", p)
			}
		})
	}
}

func TestReadRefusesPrivateAddresses(t *testing.T) {
	tests := []struct {
		name string
		url  string
		ips  []string
	}{
		{name: "ipv4 loopback", url: "http://loopback.example/", ips: []string{"127.0.0.1"}},
		{name: "private", url: "http://private.example/", ips: []string{"10.0.0.5"}},
		{name: "cloud metadata", url: "http://metadata.example/", ips: []string{"169.254.169.254"}},
		{name: "ipv6 loopback", url: "http://loopback6.example/", ips: []string{"::1"}},
		{name: "ipv6 unique local", url: "http://ula.example/", ips: []string{"fd00::1"}},
		{name: "ipv4-mapped private", url: "http://mapped.example/", ips: []string{"::ffff:192.168.1.1"}},
		{name: "shared address space", url: "http://cgnat.example/", ips: []string{"100.100.100.100"}},
		{name: "literal private address", url: "http://10.0.0.5/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newFakeNet(t, page("<html><body>secret</body></html>", nil))
			host := strings.TrimSuffix(strings.TrimPrefix(tt.url, "http://"), "/")
			for _, ip := range tt.ips {
				n.hosts[host] = append(n.hosts[host], netip.MustParseAddr(ip))
			}
			ck, _ := newChecker(n.client())

			if _, err := ck.Read(t.Context(), tt.url); err == nil {
				t.Fatalf("Read(%q) succeeded, want refused error", tt.url)
			}
			if got := n.dialledAddrs(); len(got) != 0 {
				t.Errorf("dialled %v, want no connection attempt", got)
			}
		})
	}

	t.Run("redirect to private address", func(t *testing.T) {
		n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/robots.txt" {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, "http://internal.example/admin", http.StatusFound)
		}))
		n.hosts["internal.example"] = []netip.Addr{netip.MustParseAddr("10.0.0.5")}
		ck, _ := newChecker(n.client())

		if _, err := ck.Read(t.Context(), "http://shop.example/"); err == nil {
			t.Fatal("Read succeeded on redirect to private address, want error")
		}
		for _, a := range n.dialledAddrs() {
			if strings.HasPrefix(a, "10.0.0.5:") {
				t.Errorf("dialled %s, want redirect refused before connecting", a)
			}
		}
	})
}

func TestReadStopsAtSizeCap(t *testing.T) {
	const capBytes = 2 << 20
	head := `<html><body><p>Before cap</p><p>`
	tail := `</p><p>After cap after@shop.example</p><a href="/after-cap">After</a></body></html>`
	body := []byte(head + strings.Repeat("x", capBytes) + tail)

	n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write(body)
	}))
	ck, _ := newChecker(n.client())

	p, err := ck.Read(t.Context(), "http://shop.example/")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if p.FinalURL != "http://shop.example/" || p.Status != http.StatusOK {
		t.Errorf("got FinalURL=%q Status=%d, want http://shop.example/ 200", p.FinalURL, p.Status)
	}
	if len(p.Text) > capBytes {
		t.Errorf("len(Text) = %d, want <= %d", len(p.Text), capBytes)
	}
	if !strings.Contains(p.Text, "Before cap") {
		t.Errorf("Text missing prefix before cap")
	}
	if strings.Contains(p.Text, "After cap") {
		t.Errorf("Text contains content past 2 MB cap")
	}
	if slices.Contains(p.Links, "http://shop.example/after-cap") {
		t.Errorf("Links contains link past 2 MB cap")
	}
	if slices.Contains(p.Emails, "after@shop.example") {
		t.Errorf("Emails contains address past 2 MB cap")
	}
}

func TestReadKeepsOnlyPublishedEmails(t *testing.T) {
	var kontaktFetched atomic.Bool
	plain := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, bakeryHome)
		case "/kontakt":
			kontaktFetched.Store(true)
			io.WriteString(w, bakeryContact)
		default:
			http.NotFound(w, r)
		}
	})
	ck, _ := newChecker(serveSite(t, "bakery.example", nil, plain))

	p, err := ck.Read(t.Context(), "http://bakery.example/")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if kontaktFetched.Load() {
		t.Errorf("Read fetched /kontakt; must read only the requested page")
	}
	want := []string{"info@bakery.example", "owner.bakery@gmail.com"}
	if !slices.Equal(p.Emails, want) {
		t.Errorf("Emails = %v, want %v", p.Emails, want)
	}

	t.Run("at most 5 emails", func(t *testing.T) {
		const many = `<html><body>a@bakery.example b@bakery.example c@bakery.example
			d@bakery.example e@bakery.example f@bakery.example a@bakery.example</body></html>`
		ck, _ := newChecker(serveSite(t, "bakery.example", nil, page(many, nil)))

		p, err := ck.Read(t.Context(), "http://bakery.example/")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		want := []string{
			"a@bakery.example", "b@bakery.example", "c@bakery.example",
			"d@bakery.example", "e@bakery.example",
		}
		if !slices.Equal(p.Emails, want) {
			t.Errorf("Emails = %v, want %v", p.Emails, want)
		}
	})
}

func TestReadIgnoresScriptAndStyle(t *testing.T) {
	const htmlPage = `<!doctype html><html><head>
		<style>body { color: red; } .hidden { display: none; }</style>
		<script>var secret = "script-text"; console.log("do-not-show");</script>
	</head><body>
		<h1>Visible Heading</h1>
		<noscript><p>Enable JavaScript</p><a href="/nojs">NoJS</a></noscript>
		<template><div><span>Template text</span><a href="/tpl">Tpl</a></div></template>
		<!-- html comment text -->
		<p>Visible   paragraph.</p>
		<script type="application/ld+json">{"name":"json-ld-text"}</script>
	</body></html>`

	ck, _ := newChecker(serveSite(t, "bakery.example", nil, page(htmlPage, nil)))

	p, err := ck.Read(t.Context(), "http://bakery.example/")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	want := "Visible Heading Visible paragraph."
	if p.Text != want {
		t.Errorf("Text = %q, want %q", p.Text, want)
	}
	if len(p.Links) != 0 {
		t.Errorf("Links = %v, want none (links inside noscript/template ignored)", p.Links)
	}
}

func TestReadErrorsOnBadStatusAndNonHTMLWithoutLeakingBody(t *testing.T) {
	const secretBody = "SENSITIVE_PAGE_BODY_MARKER"
	tests := []struct {
		name   string
		status int
		ct     string
		body   string
	}{
		{name: "400", status: http.StatusBadRequest, ct: "text/html", body: "<html><body>" + secretBody + "</body></html>"},
		{name: "404", status: http.StatusNotFound, ct: "text/html", body: "<html><body>" + secretBody + "</body></html>"},
		{name: "500", status: http.StatusInternalServerError, ct: "text/html", body: "<html><body>" + secretBody + "</body></html>"},
		{name: "pdf", status: http.StatusOK, ct: "application/pdf", body: "%PDF-1.4 " + secretBody},
		{name: "text", status: http.StatusOK, ct: "text/plain", body: secretBody},
		{name: "json", status: http.StatusOK, ct: "application/json", body: `{"body":"` + secretBody + `"}`},
		{name: "sniffed non-html", status: http.StatusOK, ct: "", body: "%PDF-1.4 " + secretBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					http.NotFound(w, r)
					return
				}
				if tt.ct != "" {
					w.Header().Set("Content-Type", tt.ct)
				}
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			})
			ck, _ := newChecker(serveSite(t, "bakery.example", nil, h))

			_, err := ck.Read(t.Context(), "http://bakery.example/")
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if strings.Contains(err.Error(), secretBody) {
				t.Errorf("error leaked page text: %v", err)
			}
		})
	}
}

func TestReadErrorsOnTimeoutAndInvalidAddress(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}))
		hc := n.client()
		hc.Timeout = 50 * time.Millisecond
		ck, _ := newChecker(hc)

		if _, err := ck.Read(t.Context(), "http://shop.example/"); err == nil {
			t.Fatal("Read succeeded on slow server, want timeout error")
		}
	})

	t.Run("invalid addresses", func(t *testing.T) {
		n := newFakeNet(t, page("<html><body>ok</body></html>", nil))
		ck, _ := newChecker(n.client())

		for _, bad := range []string{"", "ftp://shop.example/", "file:///etc/hosts", "mailto:info@bakery.example", "://bad", "not a url"} {
			if _, err := ck.Read(t.Context(), bad); err == nil {
				t.Errorf("Read(%q) succeeded, want error", bad)
			}
		}
		if got := n.dialledAddrs(); len(got) != 0 {
			t.Errorf("dialled %v for invalid addresses, want none", got)
		}
	})
}

func TestReadFallsBackToHTTPWhenSchemeOmitted(t *testing.T) {
	ck, _ := newChecker(serveSite(t, "bakery.example", nil, page("<html><body><p>Hello</p></body></html>", nil)))

	p, err := ck.Read(t.Context(), "bakery.example")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if p.FinalURL != "http://bakery.example/" || p.Text != "Hello" {
		t.Errorf("got (%q, %q), want (http://bakery.example/, Hello)", p.FinalURL, p.Text)
	}
}
