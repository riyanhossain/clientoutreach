package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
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

// network resolves the Compose names the fleet dials: the Docker proxy, and
// bot-N:7878 while bot-N's container runs. A stopped bot refuses the
// connection, as a stopped container does.
type network struct {
	engine *engine
	mu     sync.Mutex
	addrs  map[string]string // Compose name and port → loopback address
}

func (n *network) add(name, addr string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.addrs[name] = addr
}

func (n *network) client() *http.Client {
	var d net.Dialer
	// No kept connections, so a stopped container is never reached.
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			n.mu.Lock()
			real, ok := n.addrs[addr]
			n.mu.Unlock()
			if container, isBot := strings.CutSuffix(addr, ":7878"); isBot && n.engine.state(container) != "running" {
				ok = false
			}
			if !ok {
				return nil, fmt.Errorf("dial %s: connection refused", addr)
			}
			return d.DialContext(ctx, network, real)
		}}}
}

// engine plays the Docker Engine API for the fleet's container and the
// five bots'. Each running container answers stats with its cpu (tenths of
// a percent) and memory.
type engine struct {
	mu     sync.Mutex
	states map[string]string
	cpu    map[string]int
	mem    map[string]int64
	calls  []string // "start bot-3", in order
}

func newEngine() *engine {
	e := &engine{states: map[string]string{"fleet": "running"}, cpu: map[string]int{}, mem: map[string]int64{}}
	for slot := 1; slot <= 5; slot++ {
		e.states[fmt.Sprintf("bot-%d", slot)] = "exited"
	}
	return e
}

func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/containers/json", e.list)
	mux.HandleFunc("GET /v1.44/containers/{name}/json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"State": {"StartedAt": "2026-11-16T06:00:00Z"}}`)
	})
	mux.HandleFunc("GET /v1.44/containers/{name}/stats", e.stats)
	mux.HandleFunc("POST /v1.44/containers/{name}/{action}", e.control)
	mux.ServeHTTP(w, r)
}

func (e *engine) list(w http.ResponseWriter, _ *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	type container struct {
		Names  []string
		State  string
		Labels map[string]string
	}
	var out []container
	for name, state := range e.states {
		labels := map[string]string{"outreach.role": "fleet"}
		if slot, ok := strings.CutPrefix(name, "bot-"); ok {
			labels = map[string]string{"outreach.role": "bot", "outreach.slot": slot}
		}
		out = append(out, container{Names: []string{"/" + name}, State: state, Labels: labels})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Names[0] < out[j].Names[0] })
	_ = json.NewEncoder(w).Encode(out)
}

func (e *engine) stats(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	name := r.PathValue("name")
	cpu, mem := e.cpu[name], e.mem[name]
	e.mu.Unlock()
	fmt.Fprintf(w, `{"read": "2026-11-16T09:00:00Z",
		"cpu_stats": {"cpu_usage": {"total_usage": %d}, "system_cpu_usage": 2000, "online_cpus": 1},
		"precpu_stats": {"cpu_usage": {"total_usage": 0}, "system_cpu_usage": 1000, "online_cpus": 1},
		"memory_stats": {"usage": %d}}`, cpu, mem)
}

func (e *engine) control(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, action+" "+name)
	switch action {
	case "start", "restart":
		e.states[name] = "running"
	case "stop":
		e.states[name] = "exited"
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *engine) set(name, state string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.states[name] = state
}

func (e *engine) controlCalls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.calls...)
}

func (e *engine) state(name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.states[name]
}

// reading sets what name's stats answer: cpu in tenths of a percent.
func (e *engine) reading(name string, cpu int, memBytes int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cpu[name], e.mem[name] = cpu, memBytes
}

// fleetAPI is the fleet's internal API with two things added for the
// suite: a switch that stops it, and the log of every check it answered.
type fleetAPI struct {
	next http.Handler

	mu      sync.Mutex
	down    bool
	answers []checkAnswer
}

// checkAnswer is one answered POST /api/v1/check.
type checkAnswer struct {
	Slot    int
	To      string
	Allowed bool
	Reason  string
}

func (f *fleetAPI) setDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

func (f *fleetAPI) checks() []checkAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]checkAnswer(nil), f.answers...)
}

func (f *fleetAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		// A stopped service accepts nothing: the bot sees the connection close.
		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			conn.Close()
		}
		return
	}
	if r.URL.Path != "/api/v1/check" {
		f.next.ServeHTTP(w, r)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "reading the body", http.StatusBadRequest)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	rec := httptest.NewRecorder()
	f.next.ServeHTTP(rec, r)
	var req fleetclient.CheckRequest
	var res fleetclient.CheckResult
	if rec.Code == http.StatusOK && json.Unmarshal(body, &req) == nil && json.Unmarshal(rec.Body.Bytes(), &res) == nil {
		f.mu.Lock()
		f.answers = append(f.answers, checkAnswer{Slot: req.Slot, To: req.To, Allowed: res.Allowed, Reason: res.Reason})
		f.mu.Unlock()
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// serveModel is a model provider speaking the chat-completions interface.
// It answers each of botModels' tasks as the version 1 suite's fakes do,
// anything else (a connection test) with "OK", and reports a small usage
// and cost, so every bot has tokens and spend to show.
func serveModel(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+modelKey {
		http.Error(w, `{"error": {"message": "unknown key"}}`, http.StatusUnauthorized)
		return
	}
	var req struct{ Model string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": {"message": "bad request"}}`, http.StatusBadRequest)
		return
	}
	text := map[string]string{"example/score": scoreReply, "example/draft": draftReply,
		"example/classify": interestedReply, "example/reply": replyDraft}[req.Model]
	if text == "" {
		text = "OK"
	}
	reply := map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}},
		"usage": map[string]any{"prompt_tokens": 40, "completion_tokens": 10, "cost": 0.01}}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}
