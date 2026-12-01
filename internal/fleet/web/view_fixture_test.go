package web_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

func browserKey(env int) string { return fmt.Sprintf("browser-%d-view-key", env) }

const viewKeyHeader = "X-Outreach-View-Key"

// OpenView makes fakeApp an App; the view's own tests use viewApp, whose
// holds are real.
func (*fakeApp) OpenView(context.Context, int) (func(), error) { return func() {}, nil }

// viewApp holds environments with the fleet's real lease manager, so a test
// can ask for a bot's lease while the view is open, and reports each release.
type viewApp struct {
	*fakeApp
	leases   *lease.Manager
	released chan int
}

func (a viewApp) OpenView(ctx context.Context, env int) (func(), error) {
	release, err := a.leases.Owner(ctx, env)
	if err != nil {
		return nil, err
	}
	return func() { release(); a.released <- env }, nil
}

// fakeView is browser-1's view server as deploy/browser runs it: every
// request needs the view key, a websocket echoes lines until the owner
// closes it or sends "close", and every answer tries to plant a cookie
// holding the key in the owner's browser.
type fakeView struct {
	srv *httptest.Server

	mu       sync.Mutex
	requests []http.Header // every request that reached it
	paths    []string
}

func newFakeView(t *testing.T) *fakeView {
	t.Helper()
	v := &fakeView{}
	v.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.mu.Lock()
		v.requests = append(v.requests, r.Header.Clone())
		v.paths = append(v.paths, r.URL.RequestURI())
		v.mu.Unlock()
		if r.Header.Get(viewKeyHeader) != browserKey(1) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "view", Value: browserKey(1), Path: "/"})
		switch {
		case r.Header.Get("Upgrade") == "websocket":
			echo(w)
		case r.URL.Path == "/redirect":
			http.Redirect(w, r, "/vnc_lite.html", http.StatusFound)
		default:
			fmt.Fprintf(w, "noVNC's %s", r.URL.Path)
		}
	}))
	t.Cleanup(v.srv.Close)
	return v
}

func echo(w http.ResponseWriter) {
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	for brw.Flush() == nil {
		line, err := brw.ReadString('\n')
		if err != nil || line == "close\n" {
			return
		}
		brw.WriteString(line)
	}
}

func (v *fakeView) seen() ([]http.Header, []string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]http.Header(nil), v.requests...), append([]string(nil), v.paths...)
}

// viewMachine is the owner's machine with environment 1 running and
// environment 2 stopped: the fleet on its one listener and browser-1's view,
// which the fleet reaches by container name on browser-1-net.
type viewMachine struct {
	app   viewApp
	fleet *httptest.Server
	view  *fakeView
}

func newViewMachine(t *testing.T) viewMachine {
	t.Helper()
	m := viewMachine{view: newFakeView(t), app: viewApp{
		fakeApp: &fakeApp{samples: map[string][]fleet.Sample{}, envs: []fleetapp.EnvironmentState{
			{Environment: fleet.Environment{Slot: 1, Name: "Founder browser", Container: "browser-1"}, Container: "running",
				Accounts: []fleet.Account{{Env: 1, Network: "linkedin", State: "signed_out"}}},
			{Environment: fleet.Environment{Slot: 2, Name: "Spare browser", Container: "browser-2"}, Container: "exited"},
		}},
		leases:   lease.New(clock.NewFake(now)),
		released: make(chan int, 10),
	}}
	keys := web.Keys{Fleet: fleetKey}
	for i := range keys.Browsers {
		keys.Bots[i], keys.Browsers[i] = botKey(i+1), browserKey(i+1)
	}
	networks := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "browser-1:6080" {
			return nil, fmt.Errorf("dial %s: connection refused", addr)
		}
		var d net.Dialer
		return d.DialContext(ctx, network, m.view.srv.Listener.Addr().String())
	}}
	m.fleet = httptest.NewServer(web.New(m.app, clock.NewFake(now), keys, networks))
	t.Cleanup(m.fleet.Close)
	return m
}

// owner is the owner's browser after opening their link once.
func (m viewMachine) owner(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: jar}
	if code, _ := open(t, c, http.MethodGet, m.fleet.URL+"/?key="+fleetKey, "", nil); code != http.StatusOK {
		t.Fatalf("opening the owner's link: status %d", code)
	}
	return c
}

// websocket opens path's websocket through the fleet from origin and returns
// the answer; on 101 its Body is the connection.
func (m viewMachine) websocket(t *testing.T, c *http.Client, path, origin string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, m.fleet.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("opening the websocket %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// say sends line over an open websocket and returns what came back.
func say(t *testing.T, conn io.ReadWriter, line string) string {
	t.Helper()
	if _, err := io.WriteString(conn, line+"\n"); err != nil {
		t.Fatalf("writing to the view: %v", err)
	}
	got, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("reading the view: %v", err)
	}
	return strings.TrimSuffix(got, "\n")
}

// waitReleased waits for the owner's hold on env to end.
func (m viewMachine) waitReleased(t *testing.T, env int) {
	t.Helper()
	select {
	case got := <-m.app.released:
		if got != env {
			t.Fatalf("released environment %d, want %d", got, env)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the hold on environment %d was never released", env)
	}
}
