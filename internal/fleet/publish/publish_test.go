package publish_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/publish"
)

// Compile-time check that *docker.Client satisfies publish.Docker.
var _ publish.Docker = (*docker.Client)(nil)

var baseTime = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type fakeDocker struct {
	mu         sync.Mutex
	containers []docker.Container
	calls      []string
	failOn     map[string]error
}

func newFakeDocker(cts ...docker.Container) *fakeDocker {
	return &fakeDocker{containers: cts, failOn: map[string]error{}}
}

func allContainers(pubState string) []docker.Container {
	return []docker.Container{
		{Name: "fleet", State: "running", Labels: map[string]string{"outreach.role": "fleet"}},
		{Name: "bot-1", State: "running", Labels: map[string]string{"outreach.role": "bot", "outreach.slot": "1"}},
		{Name: "docker-proxy", State: "running", Labels: map[string]string{"outreach.role": "service"}},
		{Name: "unrelated", State: "running", Labels: map[string]string{"other": "value"}},
		// Deliberately out of order to prove On/Off sort into stages.
		{Name: "outreach-postiz", State: pubState, Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"}},
		{Name: "outreach-temporal", State: pubState, Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"}},
		{Name: "outreach-postiz-redis", State: pubState, Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"}},
		{Name: "outreach-temporal-postgresql", State: pubState, Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"}},
		{Name: "outreach-postiz-postgres", State: pubState, Labels: map[string]string{"outreach.role": "service", "outreach.group": "publishing"}},
	}
}

func (f *fakeDocker) List(_ context.Context) ([]docker.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failOn["list"]; err != nil {
		return nil, err
	}
	out := make([]docker.Container, len(f.containers))
	copy(out, f.containers)
	return out, nil
}

func (f *fakeDocker) Start(_ context.Context, name string) error {
	return f.control("start", name, "running")
}

func (f *fakeDocker) Stop(_ context.Context, name string) error {
	return f.control("stop", name, "exited")
}

func (f *fakeDocker) Restart(_ context.Context, name string) error {
	return f.control("restart", name, "running")
}

func (f *fakeDocker) control(action, name, nextState string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := action + " " + name
	if err := f.failOn[call]; err != nil {
		return err
	}
	f.calls = append(f.calls, call)
	for i := range f.containers {
		if f.containers[i].Name == name {
			f.containers[i].State = nextState
		}
	}
	return nil
}

func (f *fakeDocker) recordedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeDocker) resetCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

type eventRow struct {
	kind   string
	agent  sql.NullString
	detail string
}

func openTestStore(t *testing.T, clk clock.Clock) (*fleet.Store, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "fleet.db")
	st, err := fleet.Open(t.Context(), dbPath, clk)
	if err != nil {
		t.Fatalf("fleet.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dbPath
}

func readEvents(t *testing.T, dbPath string) []eventRow {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, agent_id, detail_json FROM events ORDER BY id`)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	defer rows.Close()
	var out []eventRow
	for rows.Next() {
		var r eventRow
		if err := rows.Scan(&r.kind, &r.agent, &r.detail); err != nil {
			t.Fatalf("scan event: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	return out
}

// mastodonFake serves a local TLS server and returns an *http.Client that
// routes any host to it, so tests never touch the real network.
func mastodonFake(t *testing.T, h http.Handler) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // test-only TLS to local httptest server
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	return srv, &http.Client{Transport: tr}
}

func TestOnStartsPublishingInOrderAndOffStopsIt(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, dbPath := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", &http.Client{}, st, clk)

	got, err := svc.State(t.Context())
	if err != nil {
		t.Fatalf("State before On: %v", err)
	}
	if !got.Installed || got.On {
		t.Fatalf("initial State = Installed:%v On:%v, want Installed:true On:false", got.Installed, got.On)
	}
	if len(got.Containers) != 5 {
		t.Fatalf("len(Containers) = %d, want 5", len(got.Containers))
	}

	if err := svc.On(t.Context()); err != nil {
		t.Fatalf("On: %v", err)
	}
	startCalls := dk.recordedCalls()
	if len(startCalls) != 5 {
		t.Fatalf("On calls = %v, want 5 starts", startCalls)
	}
	// Stage 1 (data stores) first, stage 2 (temporal) second, stage 3 (postiz) last.
	stores := startCalls[:3]
	wantStores := []string{"start outreach-postiz-postgres", "start outreach-postiz-redis", "start outreach-temporal-postgresql"}
	if !slices.Equal(stores, wantStores) {
		t.Errorf("data store start order = %v, want %v", stores, wantStores)
	}
	if startCalls[3] != "start outreach-temporal" {
		t.Errorf("4th start = %q, want start outreach-temporal", startCalls[3])
	}
	if startCalls[4] != "start outreach-postiz" {
		t.Errorf("5th start = %q, want start outreach-postiz", startCalls[4])
	}

	got, err = svc.State(t.Context())
	if err != nil {
		t.Fatalf("State after On: %v", err)
	}
	if !got.On {
		t.Errorf("State.On = false after On, want true")
	}

	dk.resetCalls()
	if err := svc.Off(t.Context()); err != nil {
		t.Fatalf("Off: %v", err)
	}
	stopCalls := dk.recordedCalls()
	if len(stopCalls) != 5 {
		t.Fatalf("Off calls = %v, want 5 stops", stopCalls)
	}
	// Reverse order: postiz first, temporal second, data stores last.
	if stopCalls[0] != "stop outreach-postiz" {
		t.Errorf("1st stop = %q, want stop outreach-postiz", stopCalls[0])
	}
	if stopCalls[1] != "stop outreach-temporal" {
		t.Errorf("2nd stop = %q, want stop outreach-temporal", stopCalls[1])
	}
	stopStores := append([]string(nil), stopCalls[2:]...)
	slices.Sort(stopStores)
	wantStopStores := []string{"stop outreach-postiz-postgres", "stop outreach-postiz-redis", "stop outreach-temporal-postgresql"}
	if !slices.Equal(stopStores, wantStopStores) {
		t.Errorf("data store stops = %v, want %v", stopStores, wantStopStores)
	}

	got, err = svc.State(t.Context())
	if err != nil {
		t.Fatalf("State after Off: %v", err)
	}
	if got.On {
		t.Errorf("State.On = true after Off, want false")
	}

	evs := readEvents(t, dbPath)
	if len(evs) != 2 || evs[0].kind != "publishing.started" || evs[1].kind != "publishing.stopped" {
		t.Errorf("events = %+v, want publishing.started then publishing.stopped", evs)
	}
	for _, ev := range evs {
		if ev.agent.Valid {
			t.Errorf("event %s has agent %s, want NULL", ev.kind, ev.agent.String)
		}
	}
}

func TestOnlyPublishingContainersAreTouched(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	svc := publish.New(dk, t.TempDir(), "http://postiz:5000", "http://localhost:7809", &http.Client{}, st, clk)

	if err := svc.On(t.Context()); err != nil {
		t.Fatalf("On: %v", err)
	}
	if err := svc.SetNetwork(t.Context(), publish.Network{
		Name:         "linkedin",
		ClientID:     "li-client-id",
		ClientSecret: "li-client-secret",
	}); err != nil {
		t.Fatalf("SetNetwork: %v", err)
	}
	if err := svc.Off(t.Context()); err != nil {
		t.Fatalf("Off: %v", err)
	}

	forbidden := []string{"fleet", "bot-1", "docker-proxy", "unrelated"}
	for _, call := range dk.recordedCalls() {
		for _, bad := range forbidden {
			if strings.HasSuffix(call, " "+bad) {
				t.Errorf("non-publishing container touched: %q", call)
			}
		}
	}

	got, err := svc.State(t.Context())
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	for _, ct := range got.Containers {
		if ct.Labels["outreach.group"] != "publishing" {
			t.Errorf("State.Containers included non-publishing container %q", ct.Name)
		}
	}
}

func TestNotInstalledWithoutTheVariables(t *testing.T) {
	clk := clock.NewFake(baseTime)
	st, _ := openTestStore(t, clk)
	dk := newFakeDocker(allContainers("exited")...)
	dir := t.TempDir()

	cases := []struct {
		name          string
		dir, uiURL    string
		wantInstalled bool
	}{
		{"neither set", "", "", false},
		{"only dir set", dir, "", false},
		{"only uiURL set", "", "http://postiz:5000", false},
		{"both set", dir, "http://postiz:5000", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dk.resetCalls()
			svc := publish.New(dk, tc.dir, tc.uiURL, "http://localhost:7809", &http.Client{}, st, clk)
			got, err := svc.State(t.Context())
			if err != nil {
				t.Fatalf("State: %v", err)
			}
			if got.Installed != tc.wantInstalled {
				t.Errorf("State.Installed = %v, want %v", got.Installed, tc.wantInstalled)
			}
			if !tc.wantInstalled {
				if svc.UIURL() != "" {
					t.Errorf("UIURL() = %q when not installed, want empty", svc.UIURL())
				}
				if err := svc.On(t.Context()); err == nil {
					t.Error("On succeeded when not installed, want error")
				}
				if err := svc.Off(t.Context()); err == nil {
					t.Error("Off succeeded when not installed, want error")
				}
				if err := svc.SetNetwork(t.Context(), publish.Network{Name: "linkedin", ClientID: "a", ClientSecret: "b"}); err == nil {
					t.Error("SetNetwork succeeded when not installed, want error")
				}
				if calls := dk.recordedCalls(); len(calls) != 0 {
					t.Errorf("Docker calls when not installed = %v, want none", calls)
				}
			} else if svc.UIURL() != "http://postiz:5000" {
				t.Errorf("UIURL() = %q, want http://postiz:5000", svc.UIURL())
			}
		})
	}
}
