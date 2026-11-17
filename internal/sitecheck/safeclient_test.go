package sitecheck_test

import (
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

func TestRefusesPrivateAndLoopbackAddresses(t *testing.T) {
	tests := []struct {
		name string
		url  string
		ips  []string // what the host resolves to
	}{
		{name: "ipv4 loopback", url: "http://loopback.example/", ips: []string{"127.0.0.1"}},
		{name: "private", url: "http://private.example/", ips: []string{"10.0.0.5"}},
		{name: "cloud metadata", url: "http://metadata.example/", ips: []string{"169.254.169.254"}},
		{name: "ipv6 loopback", url: "http://loopback6.example/", ips: []string{"::1"}},
		{name: "ipv6 unique local", url: "http://ula.example/", ips: []string{"fd00::1"}},
		{name: "unspecified", url: "http://zero.example/", ips: []string{"0.0.0.0"}},
		{name: "ipv4-mapped private", url: "http://mapped.example/", ips: []string{"::ffff:192.168.1.1"}},
		{name: "one private among public", url: "http://mixed.example/", ips: []string{"203.0.113.10", "10.0.0.5"}},
		{name: "literal address", url: "http://10.0.0.5/"},
		{name: "shared address space", url: "http://cgnat.example/", ips: []string{"100.100.100.100"}},
		{name: "nat64 of private", url: "http://nat64.example/", ips: []string{"64:ff9b::a00:5"}},
		{name: "6to4 of private", url: "http://sixtofour.example/", ips: []string{"2002:a00:5::1"}},
		{name: "ipv4-mapped ten", url: "http://mapped10.example/", ips: []string{"::ffff:10.0.0.5"}},
		{name: "benchmarking", url: "http://bench.example/", ips: []string{"198.18.0.1"}},
		{name: "local nat64, /56 position", url: "http://nat64local56.example/", ips: []string{"64:ff9b:1:a00:5::1"}},
		{name: "local nat64, /96 position", url: "http://nat64local96.example/", ips: []string{"64:ff9b:1::a00:5"}},
		// 10.0.0.5 at the /64 position; read at the /48 and /96 positions it
		// gives public addresses, so only refusing the whole range catches it.
		{name: "local nat64, /64 position", url: "http://nat64local64.example/", ips: []string{"64:ff9b:1:cb00:a:0:500:1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newFakeNet(t, page(cleanPage, cleanAssets))
			host := strings.TrimSuffix(strings.TrimPrefix(tt.url, "http://"), "/")
			for _, ip := range tt.ips {
				n.hosts[host] = append(n.hosts[host], netip.MustParseAddr(ip))
			}
			ck, _ := newChecker(n.client())

			r := mustCheck(t, ck, tt.url)

			wantOnlyUnreachable(t, r, "refused address")
			if got := n.dialledAddrs(); len(got) != 0 {
				t.Errorf("dialled %v, want no connection attempt", got)
			}
		})
	}
}

func TestPublicAddressIsAllowed(t *testing.T) {
	for _, ip := range []string{"203.0.113.10", "64:ff9b::cb00:710a"} { // the second is NAT64 of the first
		t.Run(ip, func(t *testing.T) {
			n := newFakeNet(t, page(cleanPage, cleanAssets))
			n.hosts["shop.example"] = []netip.Addr{netip.MustParseAddr(ip)}
			ck, _ := newChecker(n.client())

			r := mustCheck(t, ck, "shop.example")

			if r.Status != 200 || len(r.Findings) == 0 || r.Findings[0].Code == sitecheck.Unreachable {
				t.Errorf("got status %d, findings %+v; want the page fetched", r.Status, r.Findings)
			}
		})
	}
}

func TestRedirectToPrivateAddressIsRefused(t *testing.T) {
	n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://internal.example/admin", http.StatusFound)
	}))
	n.hosts["internal.example"] = []netip.Addr{netip.MustParseAddr("10.0.0.5")}
	ck, _ := newChecker(n.client())

	r := mustCheck(t, ck, "shop.example")

	wantOnlyUnreachable(t, r, "refused address")
	for _, a := range n.dialledAddrs() {
		if strings.HasPrefix(a, "10.0.0.5:") {
			t.Errorf("dialled %s, want the redirect refused before connecting", a)
		}
	}
}

func TestSafeClientFollowsAtMostFiveRedirects(t *testing.T) {
	n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			http.Redirect(w, r, "file:///etc/hosts", http.StatusFound)
			return
		}
		hops, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
		if hops > 0 {
			http.Redirect(w, r, fmt.Sprintf("/hop/%d", hops-1), http.StatusFound)
		}
	}))
	hc := n.client()

	for _, tt := range []struct {
		path   string
		wantOK bool
	}{{"/hop/5", true}, {"/hop/6", false}, {"/file", false}} {
		resp, err := hc.Get("http://shop.example" + tt.path)
		if err == nil {
			resp.Body.Close()
		}
		if (err == nil) != tt.wantOK {
			t.Errorf("GET %s: err = %v, want ok = %v", tt.path, err, tt.wantOK)
		}
	}
}

func TestBodyLargerThanTwoMegabytesIsCutOff(t *testing.T) {
	// The body is finite, so the test never waits on how fast the machine can
	// move bytes: only the client's cap can make it read exactly 2 MB.
	const bodySize = 4 << 20
	head := `<html><head><meta name="viewport" content="width=device-width"></head><body>`
	body := []byte(head + strings.Repeat("x", bodySize-len(head)))

	var written atomic.Int64
	n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		sent, _ := w.Write(body)
		written.Add(int64(sent))
	}))
	hc := n.client()

	resp, err := hc.Get("http://shop.example/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	got, err := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if err != nil || got != 2<<20 {
		t.Fatalf("read %d bytes (err %v), want exactly %d", got, err, 2<<20)
	}

	ck, _ := newChecker(hc)
	// Only a hang guard: generous enough that machine load cannot trip it.
	r := checkWithin(t, 2*time.Minute, ck, "shop.example")

	if r.FinalURL != "http://shop.example/" || r.Status != 200 {
		t.Errorf("got FinalURL %q, Status %d; want the page read up to the limit", r.FinalURL, r.Status)
	}
	for _, f := range r.Findings {
		if f.Code == sitecheck.Unreachable || f.Code == sitecheck.NotMobile {
			t.Errorf("unexpected finding %+v", f)
		}
	}
	// The body is fetched twice (the direct GET and the check), so the server
	// can have written it at most twice.
	if w := written.Load(); w > 2*bodySize {
		t.Errorf("server wrote %d bytes, want no more than two bodies of %d", w, bodySize)
	}
}

func TestSlowServerTimesOut(t *testing.T) {
	if got := sitecheck.NewSafeClient().Timeout; got != 15*time.Second {
		t.Errorf("NewSafeClient().Timeout = %v, want 15s", got)
	}

	// The server sends headers, then nothing until the client gives up.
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
	hc.Timeout = 50 * time.Millisecond // the same limit, shortened for the test
	ck, _ := newChecker(hc)

	r := checkWithin(t, 5*time.Second, ck, "shop.example")

	wantOnlyUnreachable(t, r, "timed out")
}

func TestUnknownHostIsUnreachable(t *testing.T) {
	n := newFakeNet(t, page(cleanPage, nil))
	ck, _ := newChecker(n.client())

	wantOnlyUnreachable(t, mustCheck(t, ck, "missing.example"), "dns lookup failed")
}

func TestSafeClientNamesTheProgram(t *testing.T) {
	var agent atomic.Value
	n := newFakeNet(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent.Store(r.UserAgent())
	}))

	resp, err := n.client().Get("http://shop.example/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()

	if got, _ := agent.Load().(string); !strings.HasPrefix(got, "outreach-sitecheck/") {
		t.Errorf("User-Agent = %q, want the program's own name", got)
	}
}

// checkWithin checks rawURL and fails the test if the check has not
// returned within limit.
func checkWithin(t *testing.T, limit time.Duration, ck *sitecheck.Checker, rawURL string) sitecheck.Result {
	t.Helper()
	type outcome struct {
		r   sitecheck.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := ck.Check(t.Context(), rawURL)
		done <- outcome{r, err}
	}()
	select {
	case o := <-done:
		if o.err != nil {
			t.Fatalf("Check(%q): %v", rawURL, o.err)
		}
		return o.r
	case <-time.After(limit):
		t.Fatalf("check of %q still running after %v", rawURL, limit)
		return sitecheck.Result{}
	}
}
