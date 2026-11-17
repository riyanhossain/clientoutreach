package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// Each bot's token and owner key differ, so one bot's credentials open
// nothing of another's.
func botToken(slot int) string { return fmt.Sprintf("fleet-e2e-bot-%d-token", slot) }
func botKey(slot int) string   { return fmt.Sprintf("fleet-e2e-bot-%d-owner-key", slot) }

const (
	fleetKey   = "fleet-e2e-fleet-owner-key"
	modelKey   = "fleet-e2e-model-key"
	dockerHost = "docker-proxy:2375"
)

// fleetHarness is the real fleet service and real bot instances in one
// process: the fleet's screens and internal API, each bot on its own
// loopback server, and fakes for Docker, the model provider and the mail
// servers. Every bot shares the fleet's fake clock, and the fleet's tickers
// are replaced by calls to Refresh.
type fleetHarness struct {
	t        *testing.T
	ctx      context.Context
	clock    *clock.Fake
	fleet    *fleetapp.App
	screen   http.Handler
	api      *fleetAPI
	apiURL   string
	engine   *engine
	net      *network
	provider *httptest.Server
	bots     map[int]*bot
	dataDir  string // where fleet.db lives
	// responses holds every screen answer, headers and body, for the
	// secrets check.
	responses []string
}

// bot is one instance, reached by the fleet at bot-N:7878, with the
// version 1 harness's helpers over it.
type bot struct {
	*harness
	slot int

	mu      sync.Mutex
	cookies []string // the Cookie headers its dashboard received
}

// newFleetHarness builds the fleet service on an empty fleet.db with every
// bot container stopped. Its start steps run when the test calls prepare.
func newFleetHarness(t *testing.T) *fleetHarness {
	t.Helper()
	fh := &fleetHarness{t: t, ctx: t.Context(), clock: clock.NewFake(start), engine: newEngine(), bots: map[int]*bot{}}
	dockerSrv := httptest.NewServer(fh.engine)
	t.Cleanup(dockerSrv.Close)
	fh.net = &network{engine: fh.engine, addrs: map[string]string{dockerHost: dockerSrv.Listener.Addr().String()}}

	var tokens [5]string
	keys := fleetweb.Keys{Fleet: fleetKey}
	for i := range tokens {
		tokens[i], keys.Bots[i] = botToken(i+1), botKey(i+1)
	}
	fh.dataDir = t.TempDir()
	cfg := fleetapp.Config{Addr: "127.0.0.1:7878", APIAddr: "127.0.0.1:7870", DataDir: fh.dataDir,
		Tokens: tokens, DockerHost: "tcp://" + dockerHost}
	a, err := fleetapp.New(fh.ctx, cfg, fh.clock, fh.net.client())
	if err != nil {
		t.Fatalf("building the fleet: %v", err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("closing the fleet: %v", err)
		}
	})
	fh.fleet = a
	fh.api = &fleetAPI{next: a.API()}
	apiSrv := httptest.NewServer(fh.api)
	t.Cleanup(apiSrv.Close)
	fh.apiURL = apiSrv.URL
	fh.screen = fleetweb.New(a, fh.clock, keys, fh.net.client().Transport)
	fh.provider = httptest.NewServer(http.HandlerFunc(serveModel))
	t.Cleanup(fh.provider.Close)
	return fh
}

// newFleet is a fleet whose two bots were made through the New bot screen
// and set up; bot 1's map data lists bs1, bot 2's bs2.
func newFleet(t *testing.T, bs1, bs2 []business) (*fleetHarness, *bot, *bot) {
	t.Helper()
	fh := newFleetHarness(t)
	fh.addInstance(1, t.TempDir(), bs1...)
	fh.addInstance(2, t.TempDir(), bs2...)
	fh.prepare()
	return fh, fh.createBot("Dentists east"), fh.createBot("Dentists west")
}

// addInstance builds slot's instance on dir, as Compose starts bot-N with
// its own volume, token and owner key, and lets its container run.
func (fh *fleetHarness) addInstance(slot int, dir string, bs ...business) *bot {
	t := fh.t
	t.Helper()
	b := &bot{slot: slot, harness: &harness{t: t, ctx: fh.ctx, clock: fh.clock, mail: emailtest.NewServers(t),
		cfg: config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"), Addr: "127.0.0.1:7878"},
		places: &places{list: bs}}}
	mapData := httptest.NewServer(b.places)
	t.Cleanup(mapData.Close)
	site := httptest.NewServer(http.HandlerFunc(serveSite))
	t.Cleanup(site.Close)
	mailConfig := b.mail.Config
	b.opts = app.Options{Clock: fh.clock, Email: &mailConfig, OverpassURL: mapData.URL, NominatimURL: mapData.URL,
		SiteClient: siteClient(site), Notify: []notify.Option{notify.WithRunner(noDesktop)}}

	t.Setenv("OUTREACH_FLEET_URL", fh.apiURL)
	t.Setenv("OUTREACH_FLEET_TOKEN", botToken(slot))
	t.Setenv("OUTREACH_BOT_SLOT", strconv.Itoa(slot))
	t.Setenv("OUTREACH_OWNER_KEY", botKey(slot))
	b.build()
	t.Cleanup(func() {
		if err := b.app.Close(); err != nil {
			t.Errorf("closing bot %d: %v", slot, err)
		}
	})
	// Registered after the close, so it runs before it.
	t.Cleanup(b.requireNoFailedJobs)

	srv := httptest.NewServer(b.recordCookies(b.app.Handler()))
	t.Cleanup(srv.Close)
	fh.net.add(fmt.Sprintf("bot-%d:7878", slot), srv.Listener.Addr().String())
	fh.engine.set(fmt.Sprintf("bot-%d", slot), "running")
	fh.bots[slot] = b
	return b
}

// recordCookies keeps the Cookie headers of every dashboard request.
func (b *bot) recordCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/fleet/v1/") {
			b.mu.Lock()
			b.cookies = append(b.cookies, r.Header.Values("Cookie")...)
			b.mu.Unlock()
		}
		next.ServeHTTP(w, r)
	})
}

func (fh *fleetHarness) prepare() {
	fh.t.Helper()
	if err := fh.fleet.Prepare(fh.ctx); err != nil {
		fh.t.Fatalf("the fleet's start steps: %v", err)
	}
}

// createBot makes the next bot through the New bot screen, then sets it up
// as the owner would: a model, the owner profile, working hours and email.
func (fh *fleetHarness) createBot(name string) *bot {
	fh.t.Helper()
	resp := fh.post("/bots", newBotForm(name))
	slot, ok := createdSlot(resp)
	if !ok {
		fh.t.Fatalf("creating %s answered %s, to %q", name, resp.Status, resp.Header.Get("Location"))
	}
	b := fh.bots[slot]
	// One model per task lets the fake provider answer each task as the
	// version 1 suite's fakes do.
	models := map[string]string{"score": "example/score", "draft": "example/draft",
		"classify": "example/classify", "reply": "example/reply"}
	res, err := fh.fleet.ConnectModel(fh.ctx, slot, fleetapp.ModelConnection{BaseURL: fh.provider.URL + "/v1",
		Key: modelKey, Models: models})
	if err != nil || !res.OK {
		fh.t.Fatalf("connecting bot %d's model = %+v, %v", slot, res, err)
	}
	b.check(b.settings().SetProfile(fh.ctx, profile), "setting the owner profile")
	b.check(b.settings().Set(fh.ctx, "working_hours", workingHours), "setting working hours")
	for _, path := range []string{"/channels/email/test", "/channels/email/resume"} {
		if resp := fh.botPost(slot, path, nil); resp.StatusCode >= 400 {
			fh.t.Fatalf("bot %d %s answered %s", slot, path, resp.Status)
		}
	}
	return b
}

// createdSlot reads the new bot's slot from the redirect to its page.
func createdSlot(resp *http.Response) (int, bool) {
	loc, err := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || err != nil || loc.Query().Has("failed") {
		return 0, false
	}
	slot, err := strconv.Atoi(loc.Query().Get("slot"))
	return slot, err == nil
}

// newBotForm is the New bot form for a freelancer finding US clients.
func newBotForm(name string) url.Values {
	return url.Values{"start": {"freelancer"}, "name": {name}, "goal": {"book_calls"},
		"answer": {"Websites for dental practices"}, "identity_name": {profile.Name},
		"business_name": {profile.BusinessName}, "business_address": {profile.BusinessAddress},
		"budget": {"$1.00"}, "country": {"US"}}
}

// get and post are the owner's browser on the fleet's main screen.
func (fh *fleetHarness) get(path string) *http.Response {
	return fh.do(http.MethodGet, 7878, path, nil, true)
}

func (fh *fleetHarness) post(path string, form url.Values) *http.Response {
	return fh.do(http.MethodPost, 7878, path, form, true)
}

// botPost is the owner's browser posting to bot slot's dashboard, which the
// fleet answers on port 7800+slot and passes to the bot.
func (fh *fleetHarness) botPost(slot int, path string, form url.Values) *http.Response {
	return fh.do(http.MethodPost, 7800+slot, path, form, true)
}

// do sends one request to the fleet's screens on port, from a page on that
// port, with the owner's cookie when withKey is true.
func (fh *fleetHarness) do(method string, port int, path string, form url.Values, withKey bool) *http.Response {
	fh.t.Helper()
	origin := fmt.Sprintf("http://127.0.0.1:%d", port)
	req := httptest.NewRequestWithContext(fh.ctx, method, origin+path, strings.NewReader(form.Encode()))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
	}
	if withKey {
		req.AddCookie(&http.Cookie{Name: web.OwnerCookie, Value: fleetKey})
	}
	rec := httptest.NewRecorder()
	fh.screen.ServeHTTP(rec, req)
	var head bytes.Buffer
	if err := rec.Result().Header.Write(&head); err != nil {
		fh.t.Fatalf("reading a response's headers: %v", err)
	}
	fh.responses = append(fh.responses, head.String()+rec.Body.String())
	return rec.Result()
}

func (fh *fleetHarness) body(resp *http.Response) string {
	fh.t.Helper()
	b, err := io.ReadAll(resp.Body)
	fh.check(err, "reading a response")
	return string(b)
}

func (fh *fleetHarness) check(err error, what string) {
	fh.t.Helper()
	if err != nil {
		fh.t.Fatalf("%s: %v", what, err)
	}
}

// runOnce runs the queue of every bot whose container runs, in slot order.
func (fh *fleetHarness) runOnce() {
	fh.t.Helper()
	for slot := 1; slot <= 5; slot++ {
		if b, ok := fh.bots[slot]; ok && fh.engine.state(fmt.Sprintf("bot-%d", slot)) == "running" {
			b.runOnce()
		}
	}
}

// advance moves the shared clock on by d, then runs every bot's queue.
func (fh *fleetHarness) advance(d time.Duration) {
	fh.t.Helper()
	fh.clock.Advance(d)
	fh.runOnce()
}

// summaryOf reads bot slot's own summary with its token, as the fleet does.
func (fh *fleetHarness) summaryOf(slot int) fleetclient.Summary {
	fh.t.Helper()
	resp := fh.botAPI(slot, "/fleet/v1/summary", botToken(slot))
	defer resp.Body.Close()
	var s fleetclient.Summary
	if resp.StatusCode != http.StatusOK {
		fh.t.Fatalf("bot %d's summary answered %s", slot, resp.Status)
	}
	fh.check(json.NewDecoder(resp.Body).Decode(&s), "reading a summary")
	return s
}

// botAPI asks bot slot's /fleet/v1/ API for path with token.
func (fh *fleetHarness) botAPI(slot int, path, token string) *http.Response {
	fh.t.Helper()
	req, err := http.NewRequestWithContext(fh.ctx, http.MethodGet, fmt.Sprintf("http://bot-%d:7878%s", slot, path), nil)
	fh.check(err, "building a request")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := fh.net.client().Do(req)
	fh.check(err, "calling bot "+strconv.Itoa(slot))
	return resp
}

// asBot is a fleet client holding bot slot's token, as that bot's guard does.
func (fh *fleetHarness) asBot(slot int) *fleetclient.Client {
	return fleetclient.New(fh.apiURL, botToken(slot), slot, &http.Client{})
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
// failed while the fleet could not be reached is expected.
func (b *bot) requireNoFailedJobs() {
	rows, err := b.db().QueryContext(context.WithoutCancel(b.ctx), `SELECT kind, last_error FROM jobs
		WHERE last_error != '' AND NOT (kind = 'fleet.sync' AND last_error LIKE '%cannot be reached%') ORDER BY id`)
	if err != nil {
		b.t.Errorf("reading bot %d's jobs: %v", b.slot, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var kind, lastErr string
		if err := rows.Scan(&kind, &lastErr); err != nil {
			b.t.Errorf("reading bot %d's jobs: %v", b.slot, err)
			return
		}
		b.t.Errorf("bot %d job %s failed: %s", b.slot, kind, lastErr)
	}
}
