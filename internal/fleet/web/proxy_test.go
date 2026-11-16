package web_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	dashboard "github.com/riyanhossain/clientoutreach/internal/web"
)

const fleetKey = "fleet-owner-key"

func botKey(slot int) string { return fmt.Sprintf("bot-%d-owner-key", slot) }

// fakeBot is one bot's dashboard behind its own web.Gate, as the product
// runs it. It records what reached it, and tries to plant a cookie in the
// owner's browser with every answer.
type fakeBot struct {
	srv *httptest.Server

	mu      sync.Mutex
	cookies []string // every Cookie header that reached the bot
	hosts   []string
	origins []string
}

func newFakeBot(t *testing.T, slot int) *fakeBot {
	t.Helper()
	b := &fakeBot{}
	screen := dashboard.Gate(botKey(slot), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: dashboard.OwnerCookie, Value: "planted-by-a-bot", Path: "/"})
		fmt.Fprintf(w, "bot %d's dashboard", slot)
	}))
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		b.cookies = append(b.cookies, r.Header.Values("Cookie")...)
		b.hosts = append(b.hosts, r.Host)
		b.origins = append(b.origins, r.Header.Get("Origin"))
		b.mu.Unlock()
		screen.ServeHTTP(w, r)
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *fakeBot) seen() (cookies, hosts, origins []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.cookies...), append([]string(nil), b.hosts...), append([]string(nil), b.origins...)
}

// machine is the owner's machine: the fleet, whose one listener Compose
// publishes on 127.0.0.1:7878 and on each bot's port 7801 to 7805, and the
// running bots, which the fleet reaches by container name on their networks.
type machine struct {
	app   *fakeApp
	fleet *httptest.Server
	bots  map[int]*fakeBot
}

func newMachine(t *testing.T, running ...int) machine {
	t.Helper()
	m := machine{app: &fakeApp{samples: map[string][]fleet.Sample{}}, bots: map[int]*fakeBot{}}
	addrs := map[string]string{}
	keys := web.Keys{Fleet: fleetKey}
	for slot := 1; slot <= 5; slot++ {
		keys.Bots[slot-1] = botKey(slot)
	}
	for _, slot := range running {
		m.app.slots = append(m.app.slots, live(slot, fmt.Sprintf("Bot %d", slot), nil))
		m.bots[slot] = newFakeBot(t, slot)
		addrs[fmt.Sprintf("bot-%d:7878", slot)] = m.bots[slot].srv.Listener.Addr().String()
	}
	// The bots' networks: a stopped bot's name does not answer.
	networks := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		real, ok := addrs[addr]
		if !ok {
			return nil, fmt.Errorf("dial %s: connection refused", addr)
		}
		var d net.Dialer
		return d.DialContext(ctx, network, real)
	}}
	m.fleet = httptest.NewServer(web.New(m.app, clock.NewFake(now), keys, networks))
	t.Cleanup(m.fleet.Close)
	return m
}

// browser is a client whose every connection lands on the fleet's
// listener, as every published port does. Its cookie jar scopes cookies by
// host and ignores the port, as browsers do (RFC 6265bis §8.5).
func (m machine) browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, m.fleet.Listener.Addr().String())
		},
	}}
}

// open sends method to rawURL from origin and returns the status and body.
func open(t *testing.T, c *http.Client, method, rawURL, origin string, header http.Header) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, rawURL, nil)
	if err != nil {
		t.Fatalf("building %s %s: %v", method, rawURL, err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s %s: %v", method, rawURL, err)
	}
	return resp.StatusCode, string(body)
}

// The owner opens the fleet with their link, then each bot's dashboard and
// a change on it. Every bot sees only its own key, never the fleet's or
// another bot's, and the browser holds only the fleet's.
func TestOneServicesKeyIsNeverSentToAnother(t *testing.T) {
	m := newMachine(t, 1, 2)
	b := m.browser(t)

	if code, body := open(t, b, http.MethodGet, "http://127.0.0.1:7878/?key="+fleetKey, "", nil); code != http.StatusOK {
		t.Fatalf("the owner's link: status %d, body %q", code, body)
	}
	for _, slot := range []int{1, 2} {
		base := fmt.Sprintf("http://127.0.0.1:%d", 7800+slot)
		if code, body := open(t, b, http.MethodGet, base+"/leads", "", nil); code != http.StatusOK || !strings.Contains(body, fmt.Sprintf("bot %d's dashboard", slot)) {
			t.Errorf("bot %d's dashboard: status %d, body %q", slot, code, body)
		}
		if code, body := open(t, b, http.MethodPost, base+"/pause", base, nil); code != http.StatusOK {
			t.Errorf("a change on bot %d's dashboard: status %d, body %q", slot, code, body)
		}
	}

	for slot, bot := range m.bots {
		cookies, _, _ := bot.seen()
		if len(cookies) == 0 {
			t.Errorf("bot %d received no request", slot)
		}
		for _, c := range cookies {
			if c != dashboard.OwnerCookie+"="+botKey(slot) {
				t.Errorf("bot %d received Cookie %q, want only its own key", slot, c)
			}
		}
	}
	held := b.Jar.Cookies(&url.URL{Scheme: "http", Host: "127.0.0.1"})
	if len(held) != 1 || held[0].Name != dashboard.OwnerCookie || held[0].Value != fleetKey {
		t.Errorf("the browser holds %v, want only the fleet's key", held)
	}
}

// A bot reaches the published ports through host.docker.internal with any
// Host it likes, but it never holds the fleet's key: not even a bot's own
// key opens a screen.
func TestBotPortRefusesARequestWithoutTheFleetKey(t *testing.T) {
	m := newMachine(t, 1, 2)
	tests := []struct{ name, url, cookie string }{
		{"the main screen, no key", "http://127.0.0.1:7878/", ""},
		{"bot 2's dashboard, no key", "http://127.0.0.1:7802/leads", ""},
		{"bot 2's dashboard with bot 1's own key", "http://127.0.0.1:7802/leads", dashboard.OwnerCookie + "=" + botKey(1)},
		{"bot 2's dashboard with bot 2's key", "http://127.0.0.1:7802/leads", dashboard.OwnerCookie + "=" + botKey(2)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			if tt.cookie != "" {
				header.Set("Cookie", tt.cookie)
			}
			code, body := open(t, m.browser(t), http.MethodGet, tt.url, "", header)
			if code != http.StatusForbidden {
				t.Errorf("status %d, want %d; body %q", code, http.StatusForbidden, body)
			}
		})
	}
	if cookies, _, _ := m.bots[2].seen(); len(cookies) > 0 {
		t.Errorf("a refused request reached bot 2: %v", cookies)
	}
}

// The API between the fleet and a bot is never the browser's, and the
// fleet's health check needs no bot.
func TestBotPortNeverPassesOnTheFleetAPIAndAnswersHealthItself(t *testing.T) {
	m := newMachine(t, 1)
	b := m.browser(t)
	open(t, b, http.MethodGet, "http://127.0.0.1:7878/?key="+fleetKey, "", nil)

	auth := http.Header{"Authorization": {"Bearer bot-1-token"}}
	if code, _ := open(t, b, http.MethodGet, "http://127.0.0.1:7801/fleet/v1/summary", "", auth); code != http.StatusNotFound {
		t.Errorf("GET /fleet/v1/summary on bot 1's port: status %d, want %d", code, http.StatusNotFound)
	}
	if code, body := open(t, b, http.MethodGet, "http://127.0.0.1:7801/healthz", "", nil); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Errorf("GET /healthz on bot 1's port: status %d, body %q", code, body)
	}
	if _, hosts, _ := m.bots[1].seen(); len(hosts) > 0 {
		t.Errorf("bot 1 received %d requests, want none", len(hosts))
	}
}

func TestStoppedBotGetsAPlainWordsPage(t *testing.T) {
	m := newMachine(t, 1)
	b := m.browser(t)
	open(t, b, http.MethodGet, "http://127.0.0.1:7878/?key="+fleetKey, "", nil)

	code, body := open(t, b, http.MethodGet, "http://127.0.0.1:7803/", "", nil)
	if code != http.StatusServiceUnavailable || strings.TrimSpace(body) != "This bot is stopped. Start it from the fleet." {
		t.Errorf("a stopped bot's port: status %d, body %q", code, body)
	}
}

// The fleet passes the browser's Host and Origin to the bot, so the bot's
// own gate judges them as before; a change sent from another port's page
// stops at the fleet.
func TestBotDashboardSeesTheBrowsersHostAndOrigin(t *testing.T) {
	m := newMachine(t, 1)
	b := m.browser(t)
	open(t, b, http.MethodGet, "http://127.0.0.1:7878/?key="+fleetKey, "", nil)

	open(t, b, http.MethodPost, "http://127.0.0.1:7801/pause", "http://127.0.0.1:7801", nil)
	_, hosts, origins := m.bots[1].seen()
	if len(hosts) != 1 || hosts[0] != "127.0.0.1:7801" || origins[0] != "http://127.0.0.1:7801" {
		t.Errorf("bot 1 saw Host %v and Origin %v, want 127.0.0.1:7801 and http://127.0.0.1:7801", hosts, origins)
	}
	if code, _ := open(t, b, http.MethodPost, "http://127.0.0.1:7801/pause", "http://127.0.0.1:7878", nil); code != http.StatusForbidden {
		t.Errorf("a change on bot 1 from the fleet's page: status %d, want %d", code, http.StatusForbidden)
	}
	if _, hosts, _ := m.bots[1].seen(); len(hosts) != 1 {
		t.Errorf("the refused change reached bot 1")
	}
}

// The fleet joins every bot's network, so a bot reaches its listener
// directly; the bot-address rule holds on every port it answers for.
func TestBotPortsRefuseBotAddresses(t *testing.T) {
	m := newMachine(t, 1)
	m.app.bot = netip.MustParseAddr("172.21.0.3")
	h := web.New(m.app, clock.NewFake(now), web.Keys{}, nil)
	for _, path := range []string{"/", "/healthz", "/fleet/v1/summary"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7801"+path, nil)
		req.RemoteAddr = "172.21.0.3:40000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s on bot 1's port from a bot: status %d, want %d", path, rec.Code, http.StatusForbidden)
		}
	}
}
