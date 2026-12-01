package linkedin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/browsertest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const (
	postAddr    = "https://www.linkedin.com/feed/update/urn:li:activity:7400000000000000001/"
	postURN     = "urn:li:activity:7400000000000000001"
	profileAddr = "https://www.linkedin.com/in/ana-example/"
	anaHandle   = "in/ana-example"
)

// fixture is a Network over saved pages, in one tab, whose waits return at
// once and are counted.
type fixture struct {
	n     *Network
	d     *browsertest.Dialer
	p     browser.Page
	waits []time.Duration
}

func newFixture(t *testing.T, pages map[string]string) *fixture {
	t.Helper()
	f := &fixture{n: New(), d: browsertest.NewDialer(pages)}
	f.n.wait = func(ctx context.Context, d time.Duration) error {
		f.waits = append(f.waits, d)
		return ctx.Err()
	}
	p, closeTab, err := f.d.Open(context.Background(), 1, f.n.Hosts())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(closeTab)
	f.p = p
	return f
}

// page returns the saved page testdata/name.
func page(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sent reports the Clicks and Types the fixture's tab received.
func (f *fixture) sent() []browsertest.Call {
	var got []browsertest.Call
	for _, c := range f.d.Calls() {
		if c.Op == "Click" || c.Op == "Type" {
			got = append(got, c)
		}
	}
	return got
}

// isStop reports whether err is a stop for reason.
func isStop(err error, reason string) bool {
	var stop *browser.StopError
	return errors.As(err, &stop) && stop.Reason == reason
}

// latePage hides css's matches for its first misses Finds, as a part that
// LinkedIn's script draws after the page loads does.
type latePage struct {
	browser.Page
	css    string
	misses int
}

func (l *latePage) Find(ctx context.Context, css string) ([]browser.Node, error) {
	if css == l.css && l.misses > 0 {
		l.misses--
		return nil, nil
	}
	return l.Page.Find(ctx, css)
}

// redirectedPage shows the address url, as a page LinkedIn redirected to.
type redirectedPage struct {
	browser.Page
	url string
}

func (r redirectedPage) URL() string { return r.url }

func TestNetworkIsLinkedInOnItsOwnHost(t *testing.T) {
	n := New()
	if n.Name() != "linkedin" {
		t.Errorf("Name() = %q", n.Name())
	}
	if got := n.Hosts(); len(got) != 1 || got[0] != "www.linkedin.com" {
		t.Errorf("Hosts() = %v", got)
	}
	var _ browser.Network = n
}

func TestSignedIn(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		want       bool
	}{
		{"the feed with the account's menu", "feed.html", true},
		{"the sign-in page", "login.html", false},
		{"the sign-in wall", "authwall.html", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, map[string]string{feedURL: page(t, tc.page)})
			got, err := f.n.SignedIn(context.Background(), f.p)
			if err != nil || got != tc.want {
				t.Fatalf("SignedIn = %v, %v; want %v", got, err, tc.want)
			}
			if calls := f.d.Calls(); calls[1].Op != "Go" || calls[1].Arg != feedURL {
				t.Errorf("calls = %v, want a Go to the feed", calls)
			}
		})
	}
}

func TestSignedInStopsOnAVerificationPage(t *testing.T) {
	f := newFixture(t, map[string]string{feedURL: page(t, "checkpoint.html")})
	got, err := f.n.SignedIn(context.Background(), f.p)
	if got || !isStop(err, "verification") {
		t.Fatalf("SignedIn = %v, %v; want a verification stop", got, err)
	}
}

func TestPartDrawnOnTheThirdTryIsFound(t *testing.T) {
	f := newFixture(t, map[string]string{feedURL: page(t, "feed.html")})
	late := &latePage{Page: f.p, css: signedIn, misses: 2}
	got, err := f.n.SignedIn(context.Background(), late)
	if err != nil || !got {
		t.Fatalf("SignedIn = %v, %v; want true", got, err)
	}
	if len(f.waits) != 2 || f.waits[0] != 250*time.Millisecond {
		t.Errorf("waits = %v, want two of 250ms", f.waits)
	}
}

func TestPartThatNeverShowsIsPageChangedAfterTheLastTry(t *testing.T) {
	f := newFixture(t, map[string]string{feedURL: page(t, "feed.html")})
	late := &latePage{Page: f.p, css: signedIn, misses: 1000}
	_, err := f.n.SignedIn(context.Background(), late)
	if !isStop(err, "page_changed") {
		t.Fatalf("SignedIn err = %v, want page_changed", err)
	}
	if len(f.waits) != 39 {
		t.Errorf("waited %d times, want 39 between 40 tries", len(f.waits))
	}
}

func TestEndedContextIsNotPageChanged(t *testing.T) {
	f := newFixture(t, map[string]string{postAddr: page(t, "feed.html")})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.n.Act(ctx, f.p, fleetclient.Act{Action: "comment", Target: postAddr, Text: "Nice post."})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, browser.ErrNotSent) || isStop(err, "page_changed") {
		t.Fatalf("Act err = %v, want the context's error, not sent, and no stop", err)
	}
	if len(f.waits) != 1 {
		t.Errorf("waited %d times, want 1", len(f.waits))
	}
}

func TestEachStopIsFoundBeforeSending(t *testing.T) {
	acts := []fleetclient.Act{
		{Action: "comment", Target: postAddr, Text: "Nice post."},
		{Action: "connect", Target: anaHandle, Text: "Hello Ana."},
		{Action: "message", Target: anaHandle, Text: "Hello Ana."},
	}
	for _, tc := range []struct {
		name, page, redirect, reason string
	}{
		{"sign-in wall", "authwall.html", "", "login"},
		{"sign-in page, by its address", "feed.html", "https://www.linkedin.com/login?session_redirect=x", "login"},
		{"checkpoint, by its address", "feed.html", "https://www.linkedin.com/checkpoint/challenge/x", "verification"},
		{"checkpoint asking for a code", "checkpoint.html", "", "verification"},
		{"captcha", "captcha.html", "", "verification"},
		{"unusual-activity warning", "warning.html", "", "warning"},
	} {
		for _, a := range acts {
			t.Run(tc.name+"/"+a.Action, func(t *testing.T) {
				html := page(t, tc.page)
				f := newFixture(t, map[string]string{postAddr: html, profileAddr: html})
				var p browser.Page = f.p
				if tc.redirect != "" {
					p = redirectedPage{Page: f.p, url: tc.redirect}
				}
				_, err := f.n.Act(context.Background(), p, a)
				if !errors.Is(err, browser.ErrNotSent) || !isStop(err, tc.reason) {
					t.Fatalf("Act err = %v, want not sent and a %s stop", err, tc.reason)
				}
				if got := f.sent(); len(got) != 0 {
					t.Errorf("clicked or typed %v before the stop", got)
				}
				if len(f.waits) != 0 {
					t.Errorf("waited %v on a stop", f.waits)
				}
			})
		}
	}
}

func TestUnknownPageIsPageChanged(t *testing.T) {
	const blank = `<!doctype html><html><body><main><p>Something new</p></main></body></html>`
	pages := map[string]string{
		feedURL: blank, postAddr: blank, profileAddr: blank,
		searchURL + "?keywords=design": blank, notificationsURL: blank,
	}
	ctx := context.Background()
	for _, a := range []fleetclient.Act{
		{Action: "comment", Target: postAddr, Text: "Nice post."},
		{Action: "connect", Target: anaHandle, Text: "Hello Ana."},
		{Action: "message", Target: anaHandle, Text: "Hello Ana."},
	} {
		f := newFixture(t, pages)
		if _, err := f.n.Act(ctx, f.p, a); !errors.Is(err, browser.ErrNotSent) || !isStop(err, "page_changed") {
			t.Errorf("%s: err = %v, want not sent and page_changed", a.Action, err)
		}
		if got := f.sent(); len(got) != 0 {
			t.Errorf("%s: clicked or typed %v", a.Action, got)
		}
	}
	for _, r := range []fleetclient.Read{{Kind: "search", Query: "design"}, {Kind: "inbox"}} {
		f := newFixture(t, pages)
		if _, err := f.n.Read(ctx, f.p, r); !isStop(err, "page_changed") {
			t.Errorf("read %s: err = %v, want page_changed", r.Kind, err)
		}
	}
	f := newFixture(t, pages)
	if ok, err := f.n.SignedIn(ctx, f.p); ok || !isStop(err, "page_changed") {
		t.Errorf("SignedIn = %v, %v; want page_changed", ok, err)
	}
}
