package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestEmptySlotsAreStoppedAtStart(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"bot-1", "bot-2", "bot-3"} {
		w.engine.set(name, "running")
	}
	a := w.newApp()
	w.saveBot(a, 2)

	if err := app.Prepare(context.Background(), a); err != nil {
		t.Fatalf("start steps: %v", err)
	}

	if got := w.engine.controlCalls(); !slices.Equal(got, []string{"stop bot-1", "stop bot-3"}) {
		t.Errorf("Docker calls = %v, want bot-1 and bot-3 stopped and nothing else", got)
	}
	if w.engine.state("fleet") != "running" || w.engine.state("bot-2") != "running" {
		t.Error("the fleet's own container or a registered bot was stopped")
	}
}

func TestExistingBotOneIsRegisteredOnFirstStart(t *testing.T) {
	tests := []struct {
		name               string
		summary            fleetclient.Summary
		wantName, wantGoal string
	}{
		{"named, with a model", withSetup(fleetclient.Summary{Slot: 1, Name: "Dentist leads", Goal: "get_signups"}, true, false), "Dentist leads", "get_signups"},
		{"unnamed, with a sender", withSetup(fleetclient.Summary{Slot: 1}, false, true), "Bot 1", "book_calls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			w := newWorld(t)
			w.bot(1).setSummary(tt.summary)
			w.engine.set("bot-1", "running")

			a := w.started()

			b, ok, err := app.Store(a).Bot(ctx, 1)
			if err != nil || !ok {
				t.Fatalf("Bot(1) = %v, %v; want bot 1 registered", ok, err)
			}
			if b.Name != tt.wantName || string(b.Goal) != tt.wantGoal {
				t.Errorf("bot 1 = %q, %q; want %q, %q", b.Name, b.Goal, tt.wantName, tt.wantGoal)
			}
			if w.engine.state("bot-1") != "running" {
				t.Error("bot-1 was stopped as an empty slot")
			}
		})
	}
}

// withSetup marks which connections a summary reports.
func withSetup(s fleetclient.Summary, model, sender bool) fleetclient.Summary {
	s.Setup.Model, s.Setup.Sender = model, sender
	return s
}

// A fresh bot-1 that Compose started beside the fleet has neither a model
// nor a sender; adopting it would skip the first run.
func TestFreshBotOneIsNotRegistered(t *testing.T) {
	w := newWorld(t)
	w.bot(1).setSummary(fleetclient.Summary{Slot: 1})
	w.engine.set("bot-1", "running")

	a := w.started()

	if n := len(snapshot(t, a)); n != 0 {
		t.Errorf("snapshot has %d bots, want none", n)
	}
	if w.engine.state("bot-1") != "exited" {
		t.Error("the fresh bot-1 was not stopped as an empty slot")
	}
}

func TestBotOneIsNotRegisteredWhenItDoesNotAnswer(t *testing.T) {
	w := newWorld(t)
	w.engine.set("bot-1", "running")

	a := w.started()

	if n := len(snapshot(t, a)); n != 0 {
		t.Errorf("snapshot has %d bots, want none", n)
	}
	if w.engine.state("bot-1") != "exited" {
		t.Error("bot-1 was not stopped as an empty slot")
	}
}

func TestNewRefusesMainScreenOffLoopbackOutsideAContainer(t *testing.T) {
	w := newWorld(t)
	cfg := w.config()
	cfg.Addr = "0.0.0.0:7878"
	if a, err := app.New(context.Background(), cfg, w.clk, w.client()); err == nil {
		_ = a.Close()
		t.Fatal("New accepted 0.0.0.0 outside a container")
	}

	cfg.Container = true
	a, err := app.New(context.Background(), cfg, w.clk, w.client())
	if err != nil {
		t.Fatalf("New in a container: %v", err)
	}
	_ = a.Close()
}

func TestRunStopsOnContextCancel(t *testing.T) {
	w := newWorld(t)
	w.bot(1)
	w.engine.set("bot-1", "running")
	w.engine.mu.Lock()
	w.engine.cpu["bot-1"] = 125
	w.engine.mu.Unlock()
	a := w.newApp()
	w.saveBot(a, 1)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, http.NotFoundHandler()) }()

	// The sampler reads stats as Run starts; wait for its reading to show.
	eventually(t, func() bool {
		r := slotOf(t, snapshot(t, a), 1).Resources
		return r != nil && r.CPUMilli == 125
	})
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v, want nil after cancel", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
}

// eventually waits up to five seconds for cond, for work Run does on its own
// goroutines.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSamplesReadsTheStoredHistoryOfAContainer(t *testing.T) {
	w := newWorld(t)
	a := w.newApp()
	ctx := context.Background()
	stored := []fleet.Sample{
		{At: start.Add(-2 * time.Hour), Container: "bot-1", MemBytes: 1},
		{At: start.Add(-time.Minute), Container: "bot-1", MemBytes: 2},
		{At: start.Add(-time.Minute), Container: "bot-2", MemBytes: 3},
	}
	if err := app.Store(a).AddSamples(ctx, stored); err != nil {
		t.Fatalf("AddSamples: %v", err)
	}

	got, err := a.Samples(ctx, "bot-1", start.Add(-time.Hour))

	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	if len(got) != 1 || got[0].MemBytes != 2 {
		t.Errorf("Samples = %+v, want bot-1's one sample in the last hour", got)
	}
}

func TestIsBotAddrKnowsEveryBotAddressSeenThisRun(t *testing.T) {
	w := newWorld(t)
	w.engine.set("fleet", "running")
	// The world's engine reports no networks; this one answers the listing
	// with addresses and hands every other call to it. After the first
	// listing bot-1 is stopped and has no address.
	listings := 0
	w.addrs["docker-proxy:2375"] = w.serve(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			w.engine.ServeHTTP(rw, r)
			return
		}
		bot := `{"Names":["/bot-1"],"State":"running","Labels":{"outreach.role":"bot","outreach.slot":"1"},
			 "NetworkSettings":{"Networks":{"n1":{"IPAddress":"172.21.0.3"}}}}`
		if listings++; listings > 1 {
			bot = `{"Names":["/bot-1"],"State":"exited","Labels":{"outreach.role":"bot","outreach.slot":"1"}}`
		}
		_, _ = rw.Write([]byte(`[
			{"Names":["/fleet"],"State":"running","Labels":{"outreach.role":"fleet"},
			 "NetworkSettings":{"Networks":{"c":{"IPAddress":"172.20.0.2"},"n1":{"IPAddress":"172.21.0.2"}}}},
			` + bot + `,
			{"Names":["/docker-proxy"],"State":"running","Labels":{"outreach.role":"service"},
			 "NetworkSettings":{"Networks":{"c":{"IPAddress":"172.20.0.4"}}}}]`))
	}))
	a := w.newApp()

	for range 2 {
		if err := app.Prepare(context.Background(), a); err != nil {
			t.Fatalf("start steps: %v", err)
		}
	}

	for addr, want := range map[string]bool{
		"172.21.0.3": true,  // bot-1, though the latest listing shows it stopped
		"172.21.0.2": false, // the fleet itself
		"172.20.0.4": false, // docker-proxy
		"127.0.0.1":  false, // the published port
		"10.9.9.9":   false, // unknown
	} {
		if got := a.IsBotAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsBotAddr(%s) = %v, want %v", addr, got, want)
		}
	}
}

func serveListing(w *world, list func() string) {
	w.engine.set("fleet", "running")
	w.addrs["docker-proxy:2375"] = w.serve(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			w.engine.ServeHTTP(rw, r)
			return
		}
		_, _ = rw.Write([]byte(list()))
	}))
}

func TestIsBrowserAddrKnowsEveryBrowserAddressSeenThisRun(t *testing.T) {
	w := newWorld(t)
	listings := 0
	serveListing(w, func() string {
		browser := `{"Names":["/browser-1"],"State":"running","Labels":{"outreach.role":"env","outreach.env":"1"},
			 "NetworkSettings":{"Networks":{"b1":{"IPAddress":"172.22.0.3"}}}}`
		if listings++; listings > 1 {
			browser = `{"Names":["/browser-1"],"State":"exited","Labels":{"outreach.role":"env","outreach.env":"1"}}`
		}
		return `[
			{"Names":["/fleet"],"State":"running","Labels":{"outreach.role":"fleet"},
			 "NetworkSettings":{"Networks":{"c":{"IPAddress":"172.20.0.2"},"n1":{"IPAddress":"172.21.0.2"},"b1":{"IPAddress":"172.22.0.2"}}}},
			{"Names":["/bot-1"],"State":"running","Labels":{"outreach.role":"bot","outreach.slot":"1"},
			 "NetworkSettings":{"Networks":{"n1":{"IPAddress":"172.21.0.3"}}}},
			` + browser + `,
			{"Names":["/docker-proxy"],"State":"running","Labels":{"outreach.role":"service"},
			 "NetworkSettings":{"Networks":{"c":{"IPAddress":"172.20.0.4"}}}}]`
	})
	a := w.newApp()

	for range 2 {
		if err := app.Prepare(context.Background(), a); err != nil {
			t.Fatalf("start steps: %v", err)
		}
	}

	for addr, want := range map[string]bool{
		"172.22.0.3":        true,  // browser-1, though the latest listing shows it stopped
		"::ffff:172.22.0.3": true,  // IPv4-mapped IPv6 form
		"172.21.0.3":        false, // bot-1 is not a browser
		"172.22.0.2":        false, // the fleet itself
		"172.20.0.4":        false, // docker-proxy
		"127.0.0.1":         false, // the published port
		"10.9.9.9":          false, // unknown
	} {
		if got := a.IsBrowserAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsBrowserAddr(%s) = %v, want %v", addr, got, want)
		}
	}
	if a.IsBotAddr(netip.MustParseAddr("172.22.0.3")) {
		t.Error("IsBotAddr reported a browser address as a bot")
	}
}

func TestBrowserAddressIsRefusedOnBothListeners(t *testing.T) {
	w := newWorld(t)
	serveListing(w, func() string {
		return `[
			{"Names":["/fleet"],"State":"running","Labels":{"outreach.role":"fleet"},
			 "NetworkSettings":{"Networks":{"n1":{"IPAddress":"172.21.0.2"},"b1":{"IPAddress":"172.22.0.2"}}}},
			{"Names":["/bot-1"],"State":"running","Labels":{"outreach.role":"bot","outreach.slot":"1"},
			 "NetworkSettings":{"Networks":{"n1":{"IPAddress":"172.21.0.3"}}}},
			{"Names":["/browser-1"],"State":"running","Labels":{"outreach.role":"env","outreach.env":"1"},
			 "NetworkSettings":{"Networks":{"b1":{"IPAddress":"172.22.0.3"}}}}]`
	})
	a := w.started(1)
	screen, apiHandler := web.New(a, w.clk, web.Keys{}, nil), a.API()
	const checkBody = `{"Slot":1,"To":"lead@example.com","Domain":"example.com"}`
	tests := []struct {
		name                         string
		handler                      http.Handler
		method, url, body, rem, auth string
		want                         int
	}{
		{"screen/browser main", screen, http.MethodGet, "http://127.0.0.1:7878/", "", "172.22.0.3:40000", "", http.StatusForbidden},
		{"screen/browser v6", screen, http.MethodGet, "http://127.0.0.1:7878/", "", "[::ffff:172.22.0.3]:40000", "", http.StatusForbidden},
		{"screen/browser healthz", screen, http.MethodGet, "http://127.0.0.1:7878/healthz", "", "172.22.0.3:40000", "", http.StatusForbidden},
		{"screen/browser control", screen, http.MethodPost, "http://127.0.0.1:7878/pause-all", "", "172.22.0.3:40000", "", http.StatusForbidden},
		{"screen/browser bot port", screen, http.MethodGet, "http://127.0.0.1:7801/", "", "172.22.0.3:40000", "", http.StatusForbidden},
		{"screen/browser publisher", screen, http.MethodGet, "http://localhost:7809/", "", "172.22.0.3:40000", "", http.StatusForbidden},
		{"screen/loopback", screen, http.MethodGet, "http://127.0.0.1:7878/", "", "127.0.0.1:40000", "", http.StatusOK},
		{"api/browser no token", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "172.22.0.3:40000", "", http.StatusForbidden},
		{"api/browser bot token", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "172.22.0.3:40000", "Bearer " + tokenOf(1), http.StatusForbidden},
		{"api/browser v6 token", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "[::ffff:172.22.0.3]:40000", "Bearer " + tokenOf(1), http.StatusForbidden},
		{"api/unreadable source", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "nonsense", "Bearer " + tokenOf(1), http.StatusForbidden},
		{"api/bot valid token", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "172.21.0.3:40000", "Bearer " + tokenOf(1), http.StatusOK},
		{"api/bot no token", apiHandler, http.MethodPost, "http://fleet:7870/api/v1/check", checkBody, "172.21.0.3:40000", "", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.url, strings.NewReader(tt.body))
			req.RemoteAddr = tt.rem
			req.Header.Set("Origin", "http://127.0.0.1:7878")
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			rec := httptest.NewRecorder()
			tt.handler.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("%s %s from %s = %d, want %d (body: %q)", tt.method, tt.url, tt.rem, rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
