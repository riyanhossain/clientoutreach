package web_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

// The fleet's other screens never ask for the publisher.
func (*fakeApp) Publisher() *publish.Service { return nil }

// withPublisher is the fleet service with a real publishing service over a
// fake Docker.
type withPublisher struct {
	*fakeApp
	pub *publish.Service
}

func (a withPublisher) Publisher() *publish.Service { return a.pub }

// fakeDocker holds the five publishing containers, created and stopped as
// the install leaves them, and records every start and stop.
type fakeDocker struct {
	mu    sync.Mutex
	cts   []docker.Container
	calls []string
}

func newFakeDocker() *fakeDocker {
	d := &fakeDocker{}
	for _, svc := range []string{"postiz", "temporal", "postiz-postgres", "postiz-redis", "temporal-postgresql"} {
		d.cts = append(d.cts, docker.Container{Name: "outreach-" + svc, State: "exited", Labels: map[string]string{
			"outreach.role": "service", "outreach.group": "publishing", "com.docker.compose.service": svc}})
	}
	return d
}

func (d *fakeDocker) List(context.Context) ([]docker.Container, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.cts), nil
}

func (d *fakeDocker) set(call, name, state string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, call+" "+name)
	for i := range d.cts {
		if d.cts[i].Name == name {
			d.cts[i].State = state
		}
	}
	return nil
}

func (d *fakeDocker) Start(_ context.Context, name string) error {
	return d.set("start", name, "running")
}
func (d *fakeDocker) Stop(_ context.Context, name string) error { return d.set("stop", name, "exited") }
func (d *fakeDocker) Restart(_ context.Context, name string) error {
	return d.set("restart", name, "running")
}

func (d *fakeDocker) callLog() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

// fakePostiz stands in for Postiz's screens. It records what reached it, and
// answers every request with its own session cookie and an attempt to plant
// the owner cookie.
type fakePostiz struct {
	srv *httptest.Server

	mu       sync.Mutex
	cookies  []string // every request's Cookie header, "" when it had none
	hosts    []string
	origins  []string
	requests []string // method and request URI
}

func newFakePostiz(t *testing.T) *fakePostiz {
	t.Helper()
	p := &fakePostiz{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.cookies = append(p.cookies, strings.Join(r.Header.Values("Cookie"), "; "))
		p.hosts = append(p.hosts, r.Host)
		p.origins = append(p.origins, r.Header.Get("Origin"))
		p.requests = append(p.requests, r.Method+" "+r.RequestURI)
		p.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "auth", Value: "postiz-session", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: dashboard.OwnerCookie, Value: "planted-by-postiz", Path: "/"})
		fmt.Fprint(w, "postiz screen")
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakePostiz) seen() (cookies, hosts, origins, requests []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.cookies), slices.Clone(p.hosts), slices.Clone(p.origins), slices.Clone(p.requests)
}

// publishing is the owner's machine with the publishing stack: the fleet,
// whose one listener Compose publishes on 7878 and 7809, a fake Docker
// holding the publishing containers, and Postiz, which the fleet reaches by
// its container name.
type publishing struct {
	app    withPublisher
	docker *fakeDocker
	postiz *fakePostiz
	fleet  *httptest.Server
	dir    string // where the fleet writes postiz.env
	clock  *clock.Fake
}

// newPublishing builds the machine; with installed false, the fleet has no
// address for Postiz, as an installation without publishing.
func newPublishing(t *testing.T, installed bool) publishing {
	t.Helper()
	p := publishing{docker: newFakeDocker(), postiz: newFakePostiz(t), dir: t.TempDir(), clock: clock.NewFake(now)}
	ui := ""
	if installed {
		ui = "http://postiz:5000"
	}
	p.app = withPublisher{
		fakeApp: &fakeApp{samples: map[string][]fleet.Sample{}},
		pub:     publish.New(p.docker, p.dir, ui, nil, nil, clock.NewFake(now)),
	}
	networks := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "postiz:5000" {
			return nil, fmt.Errorf("dial %s: connection refused", addr)
		}
		var d net.Dialer
		return d.DialContext(ctx, network, p.postiz.srv.Listener.Addr().String())
	}}
	keys := web.Keys{Fleet: fleetKey}
	for slot := 1; slot <= 5; slot++ {
		keys.Bots[slot-1] = botKey(slot)
	}
	p.fleet = httptest.NewServer(web.New(p.app, p.clock, keys, networks))
	t.Cleanup(p.fleet.Close)
	return p
}

// owner is the owner's browser after opening their link once, and the
// publisher once from the Publishing screen.
func (p publishing) owner(t *testing.T) *http.Client {
	t.Helper()
	b := machine{fleet: p.fleet}.browser(t)
	if code, body := open(t, b, http.MethodGet, "http://127.0.0.1:7878/?key="+fleetKey, "", nil); code != http.StatusOK {
		t.Fatalf("the owner's link: status %d, body %q", code, body)
	}
	if code, body := submit(t, b, "/publishing/open", nil); code != http.StatusOK {
		t.Fatalf("opening the publisher: status %d, body %q", code, body)
	}
	return b
}

// submit posts form from the fleet's own page and follows the answer.
func submit(t *testing.T, c *http.Client, path string, form url.Values) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:7878"+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:7878")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading POST %s: %v", path, err)
	}
	return resp.StatusCode, string(body)
}

func TestTurnOnAndOffButtons(t *testing.T) {
	p := newPublishing(t, true)
	b := p.owner(t)

	code, page := open(t, b, http.MethodGet, "http://127.0.0.1:7878/publishing", "", nil)
	if code != http.StatusOK || !strings.Contains(page, `action="/publishing/on"`) || strings.Contains(page, `action="/publishing/off"`) {
		t.Fatalf("publishing off: status %d, want a Turn on button only; page:\n%s", code, page)
	}

	code, page = submit(t, b, "/publishing/on", nil)
	if code != http.StatusOK || !strings.Contains(page, "Publishing is on.") || !strings.Contains(page, `action="/publishing/off"`) {
		t.Fatalf("after Turn on: status %d, want it on with a Turn off button; page:\n%s", code, page)
	}
	code, page = submit(t, b, "/publishing/off", nil)
	if code != http.StatusOK || !strings.Contains(page, "Publishing is off.") || !strings.Contains(page, `action="/publishing/on"`) {
		t.Fatalf("after Turn off: status %d, want it off with a Turn on button; page:\n%s", code, page)
	}

	want := []string{
		"start outreach-postiz-postgres", "start outreach-postiz-redis", "start outreach-temporal-postgresql",
		"start outreach-temporal", "start outreach-postiz",
		"stop outreach-postiz", "stop outreach-temporal",
		"stop outreach-temporal-postgresql", "stop outreach-postiz-redis", "stop outreach-postiz-postgres",
	}
	if got := p.docker.callLog(); !slices.Equal(got, want) {
		t.Errorf("Docker calls %v, want %v", got, want)
	}
}

func TestNetworkSecretFieldsAreWriteOnly(t *testing.T) {
	p := newPublishing(t, true)
	b := p.owner(t)
	const id, secret = "example-linkedin-client-id", "example-linkedin-client-secret"

	code, page := submit(t, b, "/publishing/networks/linkedin", url.Values{"client_id": {id}, "client_secret": {secret}})
	if code != http.StatusOK {
		t.Fatalf("saving LinkedIn: status %d; page:\n%s", code, page)
	}
	env, err := os.ReadFile(filepath.Join(p.dir, "postiz.env"))
	if err != nil || !strings.Contains(string(env), id) || !strings.Contains(string(env), secret) {
		t.Fatalf("postiz.env holds %q (err %v), want the saved client ID and secret", env, err)
	}
	if strings.Contains(page, id) || strings.Contains(page, secret) {
		t.Errorf("the page shows a client ID or secret:\n%s", page)
	}
	if !strings.Contains(page, "The LinkedIn app is saved.") || strings.Count(page, "Set on 16 Nov") < 2 || !strings.Contains(page, "Replace") {
		t.Errorf("want the saved notice, and \"Set on 16 Nov\" with Replace on both fields; page:\n%s", page)
	}
}

func TestSavingANetworkThatFailsSaysSoInPlainWords(t *testing.T) {
	p := newPublishing(t, true)
	b := p.owner(t)

	code, page := submit(t, b, "/publishing/networks/mastodon", url.Values{"server": {"http://mastodon.example"}})
	if code != http.StatusOK || !strings.Contains(page, "Saving the Mastodon server did not work.") {
		t.Fatalf("status %d, want the plain-words failure; page:\n%s", code, page)
	}
	if strings.Contains(page, "must use https") {
		t.Errorf("the page shows the service's own error:\n%s", page)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "postiz.env")); err == nil {
		t.Errorf("a refused server was written to postiz.env")
	}
	if code, _ := submit(t, b, "/publishing/networks/bluesky", nil); code != http.StatusNotFound {
		t.Errorf("an unknown network: status %d, want %d", code, http.StatusNotFound)
	}
}

func TestPublishingScreenSaysWhenNotInstalled(t *testing.T) {
	p := newPublishing(t, false)
	_, page := open(t, p.owner(t), http.MethodGet, "http://127.0.0.1:7878/publishing", "", nil)
	if !strings.Contains(page, "Social publishing is not included in this installation.") || strings.Contains(page, `action="/publishing/on"`) {
		t.Errorf("want the not-installed words and no Turn on button; page:\n%s", page)
	}
}

func TestPublishingIsInTheFleetsNavigation(t *testing.T) {
	h := newHarness(t)
	if page := h.get(t, "/resources"); !strings.Contains(page, `<a href="/publishing"`) {
		t.Errorf("the navigation has no Publishing entry:\n%s", page)
	}
}
