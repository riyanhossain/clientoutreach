package e2e

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

const modelKey = "fleet-e2e-model-key"

// fleetHarness is the registry, what remains of the fleet service (browser
// environments and their leases) and real agents in one process, run by one
// host as the service runs them: each agent is built with its ID and a
// fleetclient.Local bound to it. Docker and the model provider are fakes, and
// every agent shares the fake clock.
type fleetHarness struct {
	t         *testing.T
	ctx       context.Context
	clock     *clock.Fake
	store     *fleet.Store
	fleet     *fleetapp.App
	registry  *registry            // the store as agents reach it
	browsers  fleetclient.Browsers // the fleet's browser calls as agents reach them
	host      *host.Host
	provider  *httptest.Server
	bots      map[int]*bot
	dataDir   string     // where fleet.db and the agents' data live
	checkJobs func(*bot) // run as each agent's test ends
}

// bot is one agent, with the single agent harness's helpers over it.
type bot struct {
	*harness
	slot int // its number in the test, in the order it was created
}

// newFleetHarness builds the registry and the fleet service, with no agents
// and no browser environments.
func newFleetHarness(t *testing.T) *fleetHarness {
	return newFleetHarnessWith(t, fleetapp.Config{}, http.HandlerFunc(serveModel))
}

// newFleetHarnessWith builds the harness with the fleet service on cfg and
// the model provider model.
func newFleetHarnessWith(t *testing.T, cfg fleetapp.Config, model http.Handler) *fleetHarness {
	t.Helper()
	fh := &fleetHarness{t: t, ctx: t.Context(), clock: clock.NewFake(start), bots: map[int]*bot{}, dataDir: t.TempDir(),
		checkJobs: (*bot).requireNoFailedJobs}
	st, err := fleet.Open(fh.ctx, filepath.Join(fh.dataDir, "fleet.db"), fh.clock)
	fh.check(err, "opening the registry")
	closeOnCleanup(t, "the registry", st.Close)
	fh.store, fh.registry = st, &registry{store: st}
	fh.fleet = fleetapp.New(cfg, st, fh.clock, &http.Client{})
	fh.browsers = fh.fleet
	fh.newHost()
	fh.provider = startServer(t, model)
	return fh
}

// newHost makes the host every agent of the test runs in, over fh.registry
// and fh.browsers as they are now.
func (fh *fleetHarness) newHost() {
	fh.host = host.New(host.Config{DataDir: fh.dataDir}, fh.store, host.Deps{Local: fh.local(),
		Options: func(id string) app.Options { return fh.bot(id).opts }}, fh.clock)
}

// local is what each agent's registry client calls: the store through the
// suite's switch, and the fleet's browser calls.
func (fh *fleetHarness) local() fleetclient.LocalDeps {
	return fleetclient.LocalDeps{Registry: fh.registry, Browsers: fh.browsers}
}

// bot returns the agent with ID id.
func (fh *fleetHarness) bot(id string) *bot {
	for _, b := range fh.bots {
		if b.id == id {
			return b
		}
	}
	fh.t.Fatalf("no agent %s in the test", id)
	return nil
}

// newFleet is a fleet of two agents, set up; agent 1's map data lists bs1,
// agent 2's bs2.
func newFleet(t *testing.T, bs1, bs2 []business) (*fleetHarness, *bot, *bot) {
	t.Helper()
	fh := newFleetHarness(t)
	return fh, fh.createBot("Dentists east", bs1...), fh.createBot("Dentists west", bs2...)
}

// createBot registers an agent called name, builds it on its own data
// directory with map data listing bs, and sets it up as the owner would: a
// model, the owner profile, working hours and email.
func (fh *fleetHarness) createBot(name string, bs ...business) *bot {
	t := fh.t
	t.Helper()
	g, err := fh.store.CreateAgent(fh.ctx, name, "book_calls")
	fh.check(err, "creating an agent")
	b := &bot{slot: len(fh.bots) + 1, harness: &harness{t: t, ctx: fh.ctx, clock: fh.clock,
		mail: emailtest.NewServers(t), places: &places{list: bs}}}
	b.useHost(fh.host, fh.dataDir, g.ID, fh.local(), "")
	mapData, site := startServer(t, b.places), startServer(t, http.HandlerFunc(serveSite))
	mailConfig := b.mail.Config
	b.opts = app.Options{Clock: fh.clock, Email: &mailConfig, OverpassURL: mapData.URL, NominatimURL: mapData.URL,
		SiteClient: siteClient(site), Notify: []notify.Option{notify.WithRunner(noDesktop)}}
	fh.bots[b.slot] = b
	b.build()
	closeOnCleanup(t, name, b.app.Close)
	// Registered after the close, so it runs before it.
	t.Cleanup(func() { fh.checkJobs(b) })

	st := b.settings()
	b.check(st.SetBot(fh.ctx, name, "book_calls"), "naming the agent")
	b.check(st.SetProfile(fh.ctx, profile), "setting the owner profile")
	b.check(st.Set(fh.ctx, "working_hours", workingHours), "setting working hours")
	fh.connectModel(b)
	for _, path := range []string{"/channels/email/test", "/channels/email/resume"} {
		if resp := b.post(path, nil); resp.StatusCode >= 400 {
			t.Fatalf("agent %d %s answered %s", b.slot, path, resp.Status)
		}
	}
	return b
}

// connectModel connects b to the fake provider on its connections screen,
// with one model per task, so the provider answers each task as the version
// 1 suite's fakes do.
func (fh *fleetHarness) connectModel(b *bot) {
	fh.t.Helper()
	models := map[string]string{"score": "example/score", "draft": "example/draft",
		"classify": "example/classify", "reply": "example/reply"}
	b.check(b.settings().Set(fh.ctx, "llm_models", models), "choosing the models")
	form := url.Values{"provider": {"other"}, "base_url": {fh.provider.URL + "/v1"}, "key": {modelKey}}
	if resp := b.post("/settings/connections/model", form); resp.StatusCode != http.StatusSeeOther {
		fh.t.Fatalf("connecting agent %d's model answered %s", b.slot, resp.Status)
	}
}

func (fh *fleetHarness) check(err error, what string) {
	fh.t.Helper()
	if err != nil {
		fh.t.Fatalf("%s: %v", what, err)
	}
}

// runOnce runs every agent's queue, in the order they were created.
func (fh *fleetHarness) runOnce() {
	fh.t.Helper()
	for n := 1; n <= len(fh.bots); n++ {
		fh.bots[n].runOnce()
	}
}

// advance moves the shared clock on by d, then runs every agent's queue.
func (fh *fleetHarness) advance(d time.Duration) {
	fh.t.Helper()
	fh.clock.Advance(d)
	fh.runOnce()
}

// blocked counts bot b's sends blocked for reason.
func (b *bot) blocked(reason string) int {
	b.t.Helper()
	var n int
	err := b.db().QueryRowContext(b.ctx, `SELECT COUNT(*) FROM actions WHERE type = 'send.blocked' AND reason = ?`,
		reason).Scan(&n)
	b.check(err, "counting blocked sends")
	return n
}

// requireNoFailedJobs is the version 1 check, except that a fleet.sync that
// failed while the registry was down is expected.
func (b *bot) requireNoFailedJobs() {
	rows, err := b.db().QueryContext(context.WithoutCancel(b.ctx), `SELECT kind, last_error FROM jobs
		WHERE last_error != '' AND NOT (kind = 'fleet.sync' AND last_error LIKE '%' || ? || '%') ORDER BY id`,
		errDown.Error())
	if err != nil {
		b.t.Errorf("reading agent %d's jobs: %v", b.slot, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var kind, lastErr string
		if err := rows.Scan(&kind, &lastErr); err != nil {
			b.t.Errorf("reading agent %d's jobs: %v", b.slot, err)
			return
		}
		b.t.Errorf("agent %d job %s failed: %s", b.slot, kind, lastErr)
	}
}

// captureLogs sends the default logger to a buffer until the test ends.
func captureLogs(t *testing.T) *syncBuffer {
	var buf syncBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// syncBuffer is a buffer the servers' goroutines may log to at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
