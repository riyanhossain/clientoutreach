package e2e

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/linkedin"
	fleetweb "github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// browserHarness runs the real fleet service and real bot instances with
// LinkedIn's browser network, a fake browser dialer over browsertest pages,
// and a fake remote-view server on browser-1:6080.
type browserHarness struct {
	*fleetHarness
	bEngine          *browserEngine
	dialer           *browserDialer
	bAPI             *browserAPI
	model            *browserModel
	view             *fakeBrowserView
	viewSrv          *httptest.Server
	viewDone         chan struct{}
	allowInboxErrors bool
}

func startServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func closeOnCleanup(t *testing.T, what string, fn func() error) {
	t.Cleanup(func() {
		if err := fn(); err != nil {
			t.Errorf("closing %s: %v", what, err)
		}
	})
}

func newBrowserHarness(t *testing.T) *browserHarness {
	t.Helper()
	eng, view, dialer, clk, dataDir := newBrowserEngine(), &fakeBrowserView{key: browserKey(1)}, newBrowserDialer(t), clock.NewFake(start), t.TempDir()
	net := &network{engine: eng.engine, addrs: map[string]string{
		dockerHost:       startServer(t, eng).Listener.Addr().String(),
		"browser-1:6080": startServer(t, view).Listener.Addr().String(),
	}}
	var tokens, bKeys [5]string
	keys := fleetweb.Keys{Fleet: fleetKey}
	for i := range tokens {
		tokens[i], keys.Bots[i] = botToken(i+1), botKey(i+1)
		keys.Browsers[i], bKeys[i] = browserKey(i+1), browserKey(i+1)
	}
	a, err := fleetapp.New(t.Context(), fleetapp.Config{
		Addr: "127.0.0.1:7878", APIAddr: "127.0.0.1:7870", DataDir: dataDir,
		Tokens: tokens, DockerHost: "tcp://" + dockerHost, BrowserKeys: bKeys,
		Networks: []browser.Network{linkedin.New()}, Dialer: dialer,
	}, clk, net.client())
	if err != nil {
		t.Fatalf("building fleet: %v", err)
	}
	closeOnCleanup(t, "fleet", a.Close)
	bAPI, model, viewDone := newBrowserAPI(t, a.API()), newBrowserModel(), make(chan struct{}, 4)
	fAPI := &fleetAPI{next: bAPI}
	apiSrv, provider := startServer(t, fAPI), startServer(t, model)
	baseScreen := fleetweb.New(a, clk, keys, net.client().Transport)
	screen := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		baseScreen.ServeHTTP(w, r)
		if r.Header.Get("Upgrade") != "" && strings.HasPrefix(r.URL.Path, "/environments/") {
			viewDone <- struct{}{}
		}
	})
	fh := &fleetHarness{
		t: t, ctx: t.Context(), clock: clk, fleet: a, screen: screen,
		api: fAPI, apiURL: apiSrv.URL, engine: eng.engine, net: net,
		provider: provider, bots: map[int]*bot{}, dataDir: dataDir,
	}
	return &browserHarness{
		fleetHarness: fh, bEngine: eng, dialer: dialer, bAPI: bAPI,
		model: model, view: view, viewSrv: startServer(t, screen), viewDone: viewDone,
	}
}

// addBrowserInstance builds a real instance for slot using our custom job
// check so tests that exercise stopped or busy browser accounts can opt in.
func (bh *browserHarness) addBrowserInstance(slot int, bs ...business) *bot {
	t := bh.t
	t.Helper()
	dir := t.TempDir()
	b := &bot{slot: slot, harness: &harness{t: t, ctx: bh.ctx, clock: bh.clock, mail: emailtest.NewServers(t),
		cfg: config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"), Addr: "127.0.0.1:7878"},
		places: &places{list: bs}}}
	mapData, site := startServer(t, b.places), startServer(t, http.HandlerFunc(serveSite))
	mailConfig := b.mail.Config
	b.opts = app.Options{Clock: bh.clock, Email: &mailConfig, OverpassURL: mapData.URL, NominatimURL: mapData.URL,
		SiteClient: siteClient(site), Notify: []notify.Option{notify.WithRunner(noDesktop)}}

	t.Setenv("OUTREACH_FLEET_URL", bh.apiURL)
	t.Setenv("OUTREACH_FLEET_TOKEN", botToken(slot))
	t.Setenv("OUTREACH_BOT_SLOT", strconv.Itoa(slot))
	t.Setenv("OUTREACH_OWNER_KEY", botKey(slot))
	b.build()
	closeOnCleanup(t, fmt.Sprintf("bot %d", slot), b.app.Close)
	t.Cleanup(func() { bh.requireNoUnexpectedJobs(b) })

	srv := startServer(t, b.recordCookies(b.app.Handler()))
	bh.net.add(fmt.Sprintf("bot-%d:7878", slot), srv.Listener.Addr().String())
	bh.engine.set(fmt.Sprintf("bot-%d", slot), "running")
	bh.bots[slot] = b
	return b
}

func (bh *browserHarness) requireNoUnexpectedJobs(b *bot) {
	rows, err := b.db().QueryContext(context.WithoutCancel(b.ctx),
		`SELECT kind, last_error FROM jobs WHERE last_error != '' ORDER BY id`)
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
		if bh.allowInboxErrors && kind == "inbox.browser" && isExpectedBrowserRefusal(lastErr) {
			continue
		}
		b.t.Errorf("bot %d job %s failed: %s", b.slot, kind, lastErr)
	}
}

func isExpectedBrowserRefusal(msg string) bool {
	for _, s := range []string{"lease_held", "account_stopped", "account_not_live", "challenge", "page_changed"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// newSharedBrowserFleet creates two bots sharing environment 1 with LinkedIn
// live, turns LinkedIn on for both bots, and puts the clock in working hours.
func newSharedBrowserFleet(t *testing.T) (*browserHarness, *bot, *bot) {
	t.Helper()
	bh := newBrowserHarness(t)
	bh.addBrowserInstance(1)
	bh.addBrowserInstance(2)
	bh.prepare()
	bot1, bot2 := bh.createBot("Clinic east"), bh.createBot("Clinic west")
	bh.setupEnvironment("Shared browser", "live", 1, 2)
	bh.turnOnLinkedIn(bot1, bot2)
	bh.clock.Advance(2 * time.Hour)
	return bh, bot1, bot2
}

func (bh *browserHarness) setupEnvironment(name, state string, slots ...int) {
	bh.t.Helper()
	bh.mustRedirect(bh.post("/environments", url.Values{"name": {name}}), "creating environment")
	for _, slot := range slots {
		bh.mustRedirect(bh.post(fmt.Sprintf("/bots/%d/environment", slot), url.Values{"environment": {"1"}}), "assigning environment")
	}
	if state == "" {
		return
	}
	bh.mustRedirect(bh.post("/environments/1/accounts", url.Values{"network": {"linkedin"}, "accept_terms": {"yes"}}), "adding LinkedIn")
	if state == "signed_out" {
		return
	}
	bh.mustRedirect(bh.post("/environments/1/accounts/linkedin/check", nil), "checking sign-in")
	if state == "read_only" {
		return
	}
	bh.mustRedirect(bh.post("/environments/1/accounts/linkedin/live", nil), "moving live")
}

func (bh *browserHarness) turnOnLinkedIn(bots ...*bot) {
	bh.t.Helper()
	for _, b := range bots {
		bh.mustRedirect(bh.botPost(b.slot, "/channels/linkedin/resume", nil), fmt.Sprintf("bot %d linkedin resume", b.slot))
	}
}

func (bh *browserHarness) mustRedirect(resp *http.Response, what string) {
	bh.t.Helper()
	if resp.StatusCode != http.StatusSeeOther {
		bh.t.Fatalf("%s answered %s:\n%s", what, resp.Status, bh.body(resp))
	}
}

// seedCampaignPosts registers posts under phrase and saves an active LinkedIn
// campaign for b searching that phrase.
func (bh *browserHarness) seedCampaignPosts(b *bot, name, phrase string, posts ...liPost) {
	bh.t.Helper()
	bh.dialer.setPage(linkedInSearchFor(phrase), linkedInSearchHTML(posts...))
	for _, p := range posts {
		bh.dialer.setPage(linkedInPostURL(p.urn), linkedInPostHTML(p))
	}
	bh.createLinkedInCampaign(b, name, phrase)
}

func (bh *browserHarness) createLinkedInCampaign(b *bot, name, phrase string) {
	bh.t.Helper()
	form := url.Values{
		"name": {name}, "segment": {"B"}, "channel": {"linkedin"},
		"daily_cap": {"10"}, "min_score": {"0"}, "status": {"active"},
		"phrase": {phrase}, "variant_name": {"Helpful note"},
		"variant_brief": {"Answer the question in their post briefly."}, "variant_active": {"0"},
	}
	bh.mustRedirect(bh.botPost(b.slot, "/campaigns", form), fmt.Sprintf("bot %d saving LinkedIn campaign", b.slot))
}

func (bh *browserHarness) setInboxThreads(threads ...liThread) {
	bh.dialer.setPage(linkedInMessagingURL, linkedInMessagingHTML(threads...))
	for _, th := range threads {
		bh.dialer.setPage("https://www.linkedin.com"+th.path, linkedInThreadHTML(th))
	}
}

// searchAndDraft runs campaign.source + source.posts.search, then advances 15m
// so draft.social turns every recorded signal into a pending social approval.
func (bh *browserHarness) searchAndDraft(bots ...*bot) {
	bh.t.Helper()
	for _, b := range bots {
		b.runOnce()
	}
	bh.clock.Advance(15 * time.Minute)
	for _, b := range bots {
		b.runOnce()
	}
}

func (bh *browserHarness) runUntilSocialSent(b *bot, want int) {
	bh.t.Helper()
	for range 3 * 24 * 12 {
		if b.sentSocialCount("linkedin") >= want {
			return
		}
		bh.advance(tick)
	}
	bh.t.Fatalf("bot %d sent %d linkedin actions, want %d", b.slot, b.sentSocialCount("linkedin"), want)
}

func (b *bot) sentSocialCount(channel string) int {
	b.t.Helper()
	var n int
	err := b.db().QueryRowContext(b.ctx,
		`SELECT COUNT(*) FROM messages WHERE channel = ? AND direction = 'out' AND status = 'sent'`, channel).Scan(&n)
	b.check(err, "counting sent social messages")
	return n
}

func (b *bot) socialMessages(channel string) []message.Message {
	b.t.Helper()
	rows, err := b.db().QueryContext(b.ctx,
		`SELECT id, lead_id, channel, direction, action, to_addr, from_addr, body, status, external_id, classification
		FROM messages WHERE channel = ? ORDER BY id`, channel)
	b.check(err, "listing social messages")
	defer rows.Close()
	var out []message.Message
	for rows.Next() {
		var m message.Message
		b.check(rows.Scan(&m.ID, &m.LeadID, &m.Channel, &m.Direction, &m.Action, &m.To, &m.From,
			&m.Body, &m.Status, &m.ExternalID, &m.Classification), "scanning social message")
		out = append(out, m)
	}
	b.check(rows.Err(), "iterating social messages")
	return out
}

func (bh *browserHarness) accountState(env int, network string) (state, reason string) {
	bh.t.Helper()
	envs, err := bh.fleet.Environments(bh.ctx)
	bh.check(err, "reading environments")
	for _, e := range envs {
		if e.Slot != env {
			continue
		}
		for _, a := range e.Accounts {
			if a.Network == network {
				return a.State, a.StopReason
			}
		}
	}
	return "", ""
}

func (bh *browserHarness) fleetEvents() []string {
	bh.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(bh.dataDir, "fleet.db"))
	bh.check(err, "opening fleet.db")
	defer db.Close()
	rows, err := db.QueryContext(bh.ctx, `SELECT kind FROM events ORDER BY id`)
	bh.check(err, "querying fleet events")
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var k string
		bh.check(rows.Scan(&k), "scanning fleet event")
		kinds = append(kinds, k)
	}
	bh.check(rows.Err(), "iterating fleet events")
	return kinds
}

func (bh *browserHarness) openViewSocket() *http.Response {
	bh.t.Helper()
	req, err := http.NewRequestWithContext(bh.ctx, http.MethodGet, bh.viewSrv.URL+"/environments/1/view/websockify", nil)
	bh.check(err, "building view websocket request")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Origin", bh.viewSrv.URL)
	req.Header.Set("Referer", bh.viewSrv.URL+"/?key="+fleetKey)
	req.AddCookie(&http.Cookie{Name: web.OwnerCookie, Value: fleetKey})
	resp, err := bh.viewSrv.Client().Do(req)
	bh.check(err, "opening view websocket")
	if resp.StatusCode != http.StatusSwitchingProtocols {
		bh.t.Fatalf("view websocket status = %s, want 101", resp.Status)
	}
	bh.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func echoLine(t *testing.T, rw io.ReadWriter, line string) string {
	t.Helper()
	if _, err := io.WriteString(rw, line+"\n"); err != nil {
		t.Fatalf("writing to view socket: %v", err)
	}
	got, err := bufio.NewReader(rw).ReadString('\n')
	if err != nil {
		t.Fatalf("reading from view socket: %v", err)
	}
	return strings.TrimSuffix(got, "\n")
}

func (bh *browserHarness) assertClean(logText string, forbidden []string) {
	bh.t.Helper()
	files, err := filepath.Glob(filepath.Join(bh.dataDir, "fleet.db*"))
	bh.check(err, "listing fleet.db files")
	for _, f := range files {
		data, err := os.ReadFile(f)
		bh.check(err, "reading "+f)
		for _, bad := range forbidden {
			if bytes.Contains(data, []byte(bad)) {
				bh.t.Errorf("%s contains forbidden text or URL %q", filepath.Base(f), bad)
			}
		}
	}
	for _, bad := range append(slices.Clone(forbidden), "in/ana-example", "in/owner-friend") {
		if strings.Contains(logText, bad) {
			bh.t.Errorf("logs contain forbidden value %q", bad)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(bh.dataDir, "fleet.db"))
	bh.check(err, "opening fleet.db")
	defer db.Close()
	rows, err := db.QueryContext(bh.ctx, `SELECT kind, detail_json FROM events`)
	bh.check(err, "reading fleet events")
	defer rows.Close()
	for rows.Next() {
		var kind, detail string
		bh.check(rows.Scan(&kind, &detail), "scanning event")
		for _, bad := range []string{"in/ana-example", "in/owner-friend", "http", "@"} {
			if strings.Contains(detail, bad) {
				bh.t.Errorf("fleet event %s detail %q contains %q", kind, detail, bad)
			}
		}
	}
}
