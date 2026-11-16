package docker_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
)

func TestListReturnsOnlyLabelledContainers(t *testing.T) {
	c, e := newClient(t)

	got, err := c.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var names []string
	for _, ct := range got {
		names = append(names, ct.Name)
	}
	if want := []string{"bot-1", "fleet", "bot-2"}; !slices.Equal(names, want) {
		t.Fatalf("List names = %v, want %v", names, want)
	}
	bot := got[0]
	if bot.State != "running" || bot.Labels["outreach.slot"] != "1" {
		t.Errorf("bot-1 = %+v, want running with slot label 1", bot)
	}
	if want := time.Date(2026, 11, 16, 8, 0, 0, 123e6, time.UTC); !bot.StartedAt.Equal(want) {
		t.Errorf("bot-1 StartedAt = %v, want %v", bot.StartedAt, want)
	}
	for _, r := range e.seen() {
		if strings.Contains(r, "stranger") {
			t.Errorf("request %q reads an unlabelled container", r)
		}
	}
}

func TestListReturnsEachContainersAddressOnEveryNetwork(t *testing.T) {
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			_, _ = w.Write([]byte(`[
				{"Names":["/fleet"],"State":"running","Labels":{"outreach.role":"fleet"},"NetworkSettings":{"Networks":{
					"outreach_control":{"IPAddress":"172.20.0.2"},"outreach_bot-1-net":{"IPAddress":"172.21.0.2"}}}},
				{"Names":["/bot-1"],"State":"running","Labels":{"outreach.role":"bot"},"NetworkSettings":{"Networks":{
					"outreach_bot-1-net":{"IPAddress":"172.21.0.3"}}}},
				{"Names":["/bot-2"],"State":"exited","Labels":{"outreach.role":"bot"},"NetworkSettings":{"Networks":{
					"outreach_bot-2-net":{"IPAddress":""}}}}]`))
			return
		}
		_, _ = w.Write([]byte(`{"State":{"StartedAt":"2026-11-16T08:00:00Z"}}`))
	}))

	got, err := c.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := map[string][]netip.Addr{
		"fleet": {netip.MustParseAddr("172.20.0.2"), netip.MustParseAddr("172.21.0.2")},
		"bot-1": {netip.MustParseAddr("172.21.0.3")},
		"bot-2": nil,
	}
	for _, ct := range got {
		if !slices.Equal(ct.IPs, want[ct.Name]) {
			t.Errorf("%s IPs = %v, want %v", ct.Name, ct.IPs, want[ct.Name])
		}
	}
}

func TestStartStopRestartRefuseUnlabelledContainer(t *testing.T) {
	ops := map[string]func(*docker.Client, string) error{
		"start":   func(c *docker.Client, n string) error { return c.Start(t.Context(), n) },
		"stop":    func(c *docker.Client, n string) error { return c.Stop(t.Context(), n) },
		"restart": func(c *docker.Client, n string) error { return c.Restart(t.Context(), n) },
	}
	for op, call := range ops {
		t.Run(op, func(t *testing.T) {
			c, e := newClient(t)
			if _, err := c.List(t.Context()); err != nil {
				t.Fatalf("List: %v", err)
			}
			listed := len(e.seen())
			for _, name := range []string{"stranger", "bot-9"} {
				if err := call(c, name); err == nil {
					t.Errorf("%s(%q) = nil, want a refusal", op, name)
				}
			}
			if extra := e.seen()[listed:]; len(extra) != 0 {
				t.Errorf("%s sent %v for a container List did not return", op, extra)
			}
		})
	}
}

func TestStartStopRestartControlListedContainer(t *testing.T) {
	c, e := newClient(t)
	if _, err := c.List(t.Context()); err != nil {
		t.Fatalf("List: %v", err)
	}
	listed := len(e.seen())
	if err := c.Start(t.Context(), "bot-2"); err != nil {
		t.Errorf("Start: %v", err)
	}
	if err := c.Stop(t.Context(), "bot-1"); err != nil {
		t.Errorf("Stop: %v", err)
	}
	if err := c.Restart(t.Context(), "bot-1"); err != nil {
		t.Errorf("Restart: %v", err)
	}
	// Docker answers 304 when the container is already in that state.
	if err := c.Stop(t.Context(), "fleet"); err != nil {
		t.Errorf("Stop of an already stopped container: %v", err)
	}
	want := []string{
		"POST /v1.44/containers/bot-2/start",
		"POST /v1.44/containers/bot-1/stop",
		"POST /v1.44/containers/bot-1/restart",
		"POST /v1.44/containers/fleet/stop",
	}
	if got := e.seen()[listed:]; !slices.Equal(got, want) {
		t.Errorf("requests = %v, want %v", got, want)
	}
}

func TestControlReturnsEngineError(t *testing.T) {
	c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if strings.HasSuffix(r.URL.Path, "/containers/json") {
				_, _ = w.Write([]byte(`[{"Names":["/bot-1"],"State":"running","Labels":{"outreach.role":"bot"}}]`))
				return
			}
			_, _ = w.Write([]byte(`{"State":{"StartedAt":"2026-11-16T08:00:00Z"}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"cannot start"}`))
	}))
	if _, err := c.List(t.Context()); err != nil {
		t.Fatalf("List: %v", err)
	}
	err := c.Start(t.Context(), "bot-1")
	if err == nil || !strings.Contains(err.Error(), "cannot start") {
		t.Errorf("Start = %v, want the engine's message", err)
	}
}

func TestClientReachesEngineOverUnixSocket(t *testing.T) {
	// A short directory keeps the socket path under the 104-byte macOS limit.
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(&engine{})
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)

	c := docker.New("unix://"+sock, &http.Client{Timeout: 5 * time.Second})
	got, err := c.List(t.Context())
	if err != nil {
		t.Fatalf("List over unix socket: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("List returned %d containers, want 3", len(got))
	}
}

func TestClientRefusesUnsupportedHost(t *testing.T) {
	c := docker.New("ssh://docker.example.com", http.DefaultClient)
	if _, err := c.List(t.Context()); err == nil {
		t.Error("List with an ssh:// host = nil error, want an error")
	}
}
