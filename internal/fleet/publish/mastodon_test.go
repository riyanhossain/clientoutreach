package publish_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

func TestMastodonAppIsRegisteredOnTheOwnersServer(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, dbPath := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("running")...)
	dir := t.TempDir()

	var gotMethod, gotPath, gotHost string
	var gotBody map[string]string
	_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotHost = r.Host
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"client_id":"masto-id-example","client_secret":"masto-secret-example"}`)
	}))

	svc := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hc, st, clk)
	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:   "mastodon",
		Server: "https://mastodon.example.com",
	}); err != nil {
		t.Fatalf("SetNetwork(mastodon): %v", err)
	}

	if gotMethod != http.MethodPost || gotPath != "/api/v1/apps" || gotHost != "mastodon.example.com" {
		t.Errorf("request = %s %s (Host: %s), want POST /api/v1/apps to mastodon.example.com", gotMethod, gotPath, gotHost)
	}
	if gotBody["client_name"] != "Outreach" {
		t.Errorf("client_name = %q, want Outreach", gotBody["client_name"])
	}
	if gotBody["scopes"] != "write:statuses profile write:media" {
		t.Errorf("scopes = %q, want write:statuses profile write:media", gotBody["scopes"])
	}

	envPath := filepath.Join(dir, "postiz.env")
	info, err := os.Stat(envPath)
	if err != nil {
		t.Fatalf("stat postiz.env: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("postiz.env mode = %o, want 0600", perm)
	}
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read postiz.env: %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"MASTODON_URL=https://mastodon.example.com",
		"MASTODON_CLIENT_ID=masto-id-example",
		"MASTODON_CLIENT_SECRET=masto-secret-example",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("postiz.env missing %q:\n%s", want, content)
		}
	}

	if calls := dk.recordedCalls(); !slices.Equal(calls, []string{"restart outreach-postiz"}) {
		t.Errorf("Docker calls = %v, want [restart outreach-postiz]", calls)
	}

	got, err := svc.State(t.Context())
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	var masto publish.NetworkState
	for _, n := range got.Networks {
		if n.Name == "mastodon" {
			masto = n
		}
	}
	if !masto.Set || masto.Server != "https://mastodon.example.com" || !masto.SetAt.Equal(baseTime) {
		t.Errorf("mastodon NetworkState = %+v, want Set:true Server:https://mastodon.example.com SetAt:%v", masto, baseTime)
	}

	evs := readEvents(t, dbPath)
	if len(evs) != 1 || evs[0].kind != "publishing.network_set" || evs[0].detail != `{"network":"mastodon"}` {
		t.Errorf("events = %+v, want single publishing.network_set with network=mastodon", evs)
	}
}

func TestMastodonAppUsesThePostizPublicURL(t *testing.T) {
	tests := []struct {
		name        string
		publicURL   string
		wantWebsite string
	}{
		{
			name:        "configured server address",
			publicURL:   "https://postiz.example.com",
			wantWebsite: "https://postiz.example.com",
		},
		{
			name:        "local default",
			publicURL:   "http://localhost:7809",
			wantWebsite: "http://localhost:7809",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clk := clock.NewFake(baseTime)
			st, _ := openTestStore(t, clk)
			var got map[string]string
			_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"client_id":"masto-id-example","client_secret":"masto-secret-example"}`)
			}))

			svc := publish.New(newFakeDocker(allContainers("running")...), t.TempDir(), "http://postiz:5000", tc.publicURL, hc, st, clk)
			if err := svc.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: "https://mastodon.example.com"}); err != nil {
				t.Fatalf("SetNetwork(mastodon): %v", err)
			}
			wantRedirect := tc.wantWebsite + "/integrations/social/mastodon"
			if got["redirect_uris"] != wantRedirect || got["website"] != tc.wantWebsite {
				t.Errorf("redirect_uris %q and website %q, want %q and %q",
					got["redirect_uris"], got["website"], wantRedirect, tc.wantWebsite)
			}
		})
	}
}

func TestServerAddressMustBeHTTPSAndPublic(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	dir := t.TempDir()

	hits := 0
	_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = io.WriteString(w, `{"client_id":"bad","client_secret":"bad"}`)
	}))
	svc := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", hc, st, clk)

	badServers := []struct {
		name   string
		server string
	}{
		{"empty", ""},
		{"no scheme", "mastodon.example.com"},
		{"http scheme", "http://mastodon.example.com"},
		{"ftp scheme", "ftp://mastodon.example.com"},
		{"userinfo", "https://user:pass@mastodon.example.com"},
		{"has path", "https://mastodon.example.com/api"},
		{"has profile path", "https://mastodon.example.com/@example"},
		{"double slash path", "https://mastodon.example.com//"},
		{"has query", "https://mastodon.example.com?a=1"},
		{"has fragment", "https://mastodon.example.com#frag"},
		{"localhost", "https://localhost"},
		{"localhost with dot", "https://localhost."},
		{"sub localhost", "https://masto.localhost"},
		{"dot local", "https://masto.local"},
		{"dot internal", "https://masto.internal"},
		{"single label container", "https://postiz"},
		{"ipv4 loopback", "https://127.0.0.1"},
		{"ipv6 loopback", "https://[::1]"},
		{"rfc1918 10", "https://10.0.0.5"},
		{"rfc1918 172", "https://172.16.0.1"},
		{"rfc1918 192", "https://192.168.1.1"},
		{"link local metadata", "https://169.254.169.254"},
		{"cgnat", "https://100.64.0.1"},
		{"unspecified", "https://0.0.0.0"},
		{"ipv6 ula", "https://[fc00::1]"},
		{"ipv6 link local", "https://[fe80::1]"},
		{"ipv4 mapped loopback", "https://[::ffff:127.0.0.1]"},
		{"ipv4 mapped private", "https://[::ffff:10.0.0.1]"},
	}

	for _, tc := range badServers {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: tc.server})
			if err == nil {
				t.Errorf("SetNetwork(%q) succeeded, want error", tc.server)
			}
		})
	}
	if hits != 0 {
		t.Errorf("server received %d HTTP requests for invalid addresses, want 0", hits)
	}

	// DNS resolving a public-looking hostname to a non-public IP must also be refused.
	for _, resolved := range []string{"127.0.0.1", "10.0.0.2", "169.254.169.254", "100.64.1.1", "fc00::1", "::ffff:127.0.0.1"} {
		t.Run("dns_"+resolved, func(t *testing.T) {
			ip := netip.MustParseAddr(resolved)
			svcDNS := publish.New(dk, dir, "http://postiz:5000", "http://localhost:7809", &http.Client{}, st, clk)
			publish.SetLookup(svcDNS, func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{ip}, nil
			})
			err := svcDNS.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: "https://rebind.example.com"})
			if err == nil {
				t.Errorf("SetNetwork with DNS -> %s succeeded, want error", resolved)
			}
		})
	}
}

func TestMastodonRegistrationRefusesRedirectsOversizedAndSlowResponses(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)

	t.Run("no redirects", func(t *testing.T) {
		followed := false
		_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/redirected" {
				followed = true
				_, _ = io.WriteString(w, `{"client_id":"id","client_secret":"sec"}`)
				return
			}
			http.Redirect(w, r, "/redirected", http.StatusFound)
		}))
		svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", hc, st, clk)
		if err := svc.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: "https://mastodon.example.com"}); err == nil {
			t.Fatal("SetNetwork succeeded on 302 redirect, want error")
		}
		if followed {
			t.Error("client followed redirect")
		}
	})

	t.Run("size limit", func(t *testing.T) {
		_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"client_id":"id","client_secret":"`+strings.Repeat("a", 70<<10)+`"}`)
		}))
		svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", hc, st, clk)
		if err := svc.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: "https://mastodon.example.com"}); err == nil {
			t.Fatal("SetNetwork succeeded on oversized response, want error")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		_, hc := mastodonFake(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		// Register after mastodonFake so LIFO cleanup unblocks handlers before srv.Close.
		t.Cleanup(func() { close(release) })
		svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", hc, st, clk)
		publish.SetRegisterTimeout(svc, 50*time.Millisecond)
		if err := svc.SetNetwork(t.Context(), publish.Network{Name: "mastodon", Server: "https://mastodon.example.com"}); err == nil {
			t.Fatal("SetNetwork succeeded on hanging server, want timeout error")
		}
	})
}
