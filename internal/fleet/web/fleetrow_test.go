package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/docker"
	"github.com/riyanhossain/clientoutreach/internal/fleet/sampler"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// composeFleetName is the name Docker reports for the fleet service. Compose
// would call it outreach-fleet-1; docker-compose.yml sets container_name, which
// deploy's TestComposeGivesTheFleetAFixedContainerName pins.
const composeFleetName = "fleet"

// storeApp serves samples from the fleet's own database, as the real app does.
type storeApp struct {
	*fakeApp
	store *fleet.Store
}

func (a storeApp) Samples(ctx context.Context, container string, since time.Time) ([]fleet.Sample, error) {
	return a.store.Samples(ctx, container, since)
}

// dockerWithFleet plays the Docker Engine API with only the fleet container
// running: 3.0% of one CPU and 50 MiB of memory.
func dockerWithFleet(t *testing.T, name string) *docker.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"Names": ["/` + name + `"], "State": "running", "Labels": {"outreach.role": "fleet"}}]`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"State": {"StartedAt": "2026-11-16T08:00:00Z"}}`))
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"read": "2026-11-16T09:00:00Z",
			"cpu_stats": {"cpu_usage": {"total_usage": 30}, "system_cpu_usage": 2000, "online_cpus": 1},
			"precpu_stats": {"cpu_usage": {"total_usage": 0}, "system_cpu_usage": 1000, "online_cpus": 1},
			"memory_stats": {"usage": 52428800},
			"networks": {"eth0": {"rx_bytes": 10, "tx_bytes": 20}}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parsing the fake engine's address: %v", err)
	}
	return docker.New("tcp://"+u.Host, srv.Client())
}

func TestFleetRowShowsItsOwnCPUAndMemory(t *testing.T) {
	clk := clock.NewFake(now)
	st, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "fleet.db"), clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sampler.New(st, dockerWithFleet(t, composeFleetName), clk).RunOnce(t.Context())
	// A fleet with no bot sends the owner to the welcome screen, not the table.
	app := storeApp{fakeApp: &fakeApp{slots: []fleetapp.Slot{live(1, "Accounting firm leads", accounting)}}, store: st}
	srv := httptest.NewServer(web.New(app, clk, web.Keys{}, nil))
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()
	page := readBody(t, resp)

	row := rowOf(t, page, `<span class="mono">fleet</span>`)
	for _, want := range []string{"3.0%", "50 MB"} {
		if !strings.Contains(row, want) {
			t.Errorf("the fleet's row lacks %q:\n%s", want, row)
		}
	}
}

func TestFleetRowShowsNoApprovedStrategy(t *testing.T) {
	planning := live(1, "Clients for the pet clinic", nil)
	approved := live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
	})
	starting := live(3, "New studio bot", nil)
	starting.Summary = nil
	stopped := live(4, "Old studio bot", nil)
	stopped.ContainerState = "exited"
	h := newHarness(t, planning, approved, starting, stopped)

	fleetPage := h.get(t, "/")

	petRow := rowOf(t, fleetPage, "Clients for the pet clinic</a>")
	for _, want := range []string{`<span class="pill data">Planning</span>`, "no approved strategy yet"} {
		if !strings.Contains(petRow, want) {
			t.Errorf("planning bot's fleet row lacks %q:\n%s", want, petRow)
		}
	}
	acctRow := rowOf(t, fleetPage, "Accounting firm leads</a>")
	if !strings.Contains(acctRow, `<span class="pill pos">Running</span>`) || strings.Contains(acctRow, "Planning") ||
		strings.Contains(acctRow, "no approved strategy yet") {
		t.Errorf("approved bot's fleet row should show Running, not Planning:\n%s", acctRow)
	}
	startRow := rowOf(t, fleetPage, "New studio bot</a>")
	if !strings.Contains(startRow, "Starting") || strings.Contains(startRow, "Planning") {
		t.Errorf("unheard bot's fleet row should show Starting, not Planning:\n%s", startRow)
	}
	stopRow := rowOf(t, fleetPage, "Old studio bot</a>")
	if !strings.Contains(stopRow, "Stopped") || strings.Contains(stopRow, "Planning") {
		t.Errorf("stopped bot's fleet row should show Stopped, not Planning:\n%s", stopRow)
	}

	petBotPage := h.get(t, "/bots/1")
	for _, want := range []string{"<b>Planning.</b>", `<span class="pill data">Planning</span>`, `href="http://127.0.0.1:7801/strategy"`} {
		if !strings.Contains(petBotPage, want) {
			t.Errorf("planning bot's page lacks %q:\n%s", want, petBotPage)
		}
	}
	acctBotPage := h.get(t, "/bots/2")
	if !strings.Contains(acctBotPage, "<b>Running since ") || strings.Contains(acctBotPage, "<b>Planning.</b>") {
		t.Errorf("approved bot's page should show Running since, not Planning:\n%s", acctBotPage)
	}
	stopBotPage := h.get(t, "/bots/4")
	if strings.Contains(stopBotPage, "Planning") {
		t.Errorf("stopped bot's page should show dashes, not Planning:\n%s", stopBotPage)
	}
}

func TestStoppedBotShowsDashesForPosts(t *testing.T) {
	withPosts := func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
		s.Today.Posts = 3
		s.NeedsYou.Posts = 5
	}
	active := live(1, "Web clients, Austin", withPosts)
	zeroPosts := live(2, "Accounting firm leads", func(s *fleetclient.Summary) {
		accounting(s)
		s.Strategy.Approved = true
		s.Today.Posts = 0
	})
	stopped := live(3, "Stopped publisher", withPosts)
	stopped.ContainerState = "exited"
	unreachable := live(4, "Silent publisher", withPosts)
	unreachable.Unreachable = true

	h := newHarness(t, active, zeroPosts, stopped, unreachable)
	fleetPage := h.get(t, "/")

	if !strings.Contains(fleetPage, `<th class="num opt">Posts</th>`) {
		t.Fatalf("Fleet table lacks Posts header:\n%s", fleetPage)
	}
	if !strings.Contains(fleetPage, "3 posts today") {
		t.Errorf("Fleet strip lacks only active bots' post total '3 posts today':\n%s", fleetPage)
	}
	if row := rowOf(t, fleetPage, "Web clients, Austin</a>"); !strings.Contains(row, `<td class="num opt">3</td>`) {
		t.Errorf("active bot row lacks 3 posts cell:\n%s", row)
	}
	if row := rowOf(t, fleetPage, "Accounting firm leads</a>"); !strings.Contains(row, `<td class="num opt"><span class="muted">0</span></td>`) {
		t.Errorf("zero-post active bot row lacks muted 0 posts cell:\n%s", row)
	}

	for _, tc := range []struct {
		slot int
		name string
	}{{3, "Stopped publisher"}, {4, "Silent publisher"}} {
		assertStoppedPostsDashes(t, h, tc.slot, tc.name, fleetPage)
	}

	activeBotPage := h.get(t, "/bots/1")
	if !strings.Contains(activeBotPage, `<div class="k">Posts today</div><div class="v">3</div>`) {
		t.Errorf("active bot page lacks Posts today = 3:\n%s", activeBotPage)
	}

	needsPage := h.get(t, "/needs-you")
	if strings.Count(needsPage, "posts to approve") != 1 {
		t.Errorf("Needs you should list posts to approve only for the live bot:\n%s", needsPage)
	}
}

func assertStoppedPostsDashes(t *testing.T, h harness, slot int, name, fleetPage string) {
	t.Helper()
	row := rowOf(t, fleetPage, name+"</a>")
	if strings.Count(row, "–") < 9 {
		t.Errorf("%s row does not show dashes across all 9 figure cells:\n%s", name, row)
	}
	for _, stale := range []string{">3<", ">0<", "posts"} {
		if strings.Contains(row, stale) {
			t.Errorf("%s row shows %q instead of dashes:\n%s", name, stale, row)
		}
	}

	botPage := h.get(t, "/bots/"+string(rune('0'+slot)))
	if !strings.Contains(botPage, `<div class="k">Posts today</div><div class="v">–</div>`) {
		t.Errorf("%s bot page lacks dashed Posts today KPI:\n%s", name, botPage)
	}
	for _, stale := range []string{">3<", ">0<", "5 posts"} {
		if strings.Contains(botPage, stale) {
			t.Errorf("%s bot page shows %q instead of dashes:\n%s", name, stale, botPage)
		}
	}
}
