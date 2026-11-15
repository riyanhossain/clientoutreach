package sitecheck_test

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// now is the fake time every check runs at.
var now = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

// serveSite serves host over https with secure and over http with plain, and
// returns a client that reaches them under that name. A nil handler leaves
// its port closed. The test certificate is valid for example.com only, so
// https works for that host alone.
func serveSite(t *testing.T, host string, secure, plain http.Handler) *http.Client {
	t.Helper()
	ports := map[string]string{}
	tr := &http.Transport{}
	if secure != nil {
		srv := httptest.NewUnstartedServer(secure)
		// Connections the client opened but did not need are cut when the
		// server closes; that is not worth a log line.
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.StartTLS()
		t.Cleanup(srv.Close)
		ports["443"] = srv.Listener.Addr().String()
		tr = srv.Client().Transport.(*http.Transport).Clone()
	}
	if plain != nil {
		srv := httptest.NewServer(plain)
		t.Cleanup(srv.Close)
		ports["80"] = srv.Listener.Addr().String()
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		h, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		target, ok := ports[port]
		if h != host || !ok {
			return nil, errors.New("connection refused")
		}
		var d net.Dialer
		return d.DialContext(ctx, network, target)
	}
	return &http.Client{Transport: tr}
}

// newChecker returns a checker over hc running at now.
func newChecker(hc *http.Client) (*sitecheck.Checker, *clock.Fake) {
	c := clock.NewFake(now)
	ck := sitecheck.New(hc)
	sitecheck.SetClock(ck, c)
	return ck, c
}

// page serves body as HTML at "/" and answers every path in statuses with
// that status; anything else is 404.
func page(body string, statuses map[string]int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, body)
			return
		}
		if s, ok := statuses[r.URL.Path]; ok {
			w.WriteHeader(s)
			return
		}
		http.NotFound(w, r)
	}
}

// toHTTPS redirects every request to the same path on https://example.com.
var toHTTPS = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "https://example.com"+r.URL.RequestURI(), http.StatusMovedPermanently)
})

func mustCheck(t *testing.T, ck *sitecheck.Checker, rawURL string) sitecheck.Result {
	t.Helper()
	r, err := ck.Check(t.Context(), rawURL)
	if err != nil {
		t.Fatalf("Check(%q): %v", rawURL, err)
	}
	return r
}

func codes(fs []sitecheck.Finding) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Code)
	}
	return out
}

func wantOnlyUnreachable(t *testing.T, r sitecheck.Result, detail string) {
	t.Helper()
	want := []sitecheck.Finding{{Code: sitecheck.Unreachable, Detail: detail}}
	if !slices.Equal(r.Findings, want) {
		t.Errorf("findings = %+v, want %+v", r.Findings, want)
	}
	if len(r.Emails) != 0 {
		t.Errorf("emails = %v, want none", r.Emails)
	}
}

// fakeNet stands in for DNS and the network behind the safe client. Names
// resolve from hosts; a dial to port 80 reaches target, and any other port is
// refused. It records every address dialled, so a test can show a refused
// address was never connected to.
type fakeNet struct {
	hosts  map[string][]netip.Addr
	target string

	mu      sync.Mutex
	dialled []string
}

// publicAddr is a documentation address the safe client treats as public.
var publicAddr = netip.MustParseAddr("203.0.113.10")

// newFakeNet returns a fakeNet whose port 80 is a server running h, with
// shop.example resolving to a public address.
func newFakeNet(t *testing.T, h http.Handler) *fakeNet {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &fakeNet{
		hosts:  map[string][]netip.Addr{"shop.example": {publicAddr}},
		target: srv.Listener.Addr().String(),
	}
}

func (f *fakeNet) lookup(_ context.Context, host string) ([]netip.Addr, error) {
	addrs, ok := f.hosts[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return addrs, nil
}

func (f *fakeNet) dial(ctx context.Context, network, address string) (net.Conn, error) {
	f.mu.Lock()
	f.dialled = append(f.dialled, address)
	f.mu.Unlock()
	if _, port, _ := net.SplitHostPort(address); port != "80" {
		return nil, errors.New("connection refused")
	}
	var d net.Dialer
	return d.DialContext(ctx, network, f.target)
}

func (f *fakeNet) client() *http.Client { return sitecheck.NewSafeClientWith(f.lookup, f.dial) }

func (f *fakeNet) dialledAddrs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.dialled)
}
