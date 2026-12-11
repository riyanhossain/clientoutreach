package e2e

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// start is a Monday at 07:00 UTC, before working hours, so the first send
// has to wait for 09:00.
var start = time.Date(2026, 11, 16, 7, 0, 0, 0, time.UTC)

// tick is the sequence.tick and inbox.poll interval.
const tick = 5 * time.Minute

var profile = settings.OwnerProfile{
	Name:            "Example Owner",
	BusinessName:    "Example Studio",
	BusinessAddress: "100 Example Avenue, Springfield",
	Services:        []string{"Websites", "Mobile apps"},
}

// workingHours are fixed to UTC so the suite does not depend on the time
// zone of the machine it runs on.
var workingHours = settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
	Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}}

// harness is one real agent, run by the host as the service runs it, on a
// temporary data directory, with fakes for everything outside the process.
// The test drives its queue with RunOnce, since the host's Run never runs.
type harness struct {
	t      *testing.T
	ctx    context.Context
	host   *host.Host
	id     string        // the agent's ID
	cfg    config.Config // the agent's own, as the host builds it
	opts   app.Options   // the fakes the host builds the agent with
	clock  *clock.Fake
	app    *app.App
	mail   *emailtest.Servers
	places *places
	models models
}

// newHarness builds the application with the map data listing bs, sets the
// owner profile and working hours, and turns the email channel on through
// the dashboard's Test connection, as the go-live runbook has the owner do.
func newHarness(t *testing.T, bs ...business) *harness {
	t.Helper()
	h := &harness{
		t:      t,
		ctx:    t.Context(),
		clock:  clock.NewFake(start),
		mail:   emailtest.NewServers(t),
		places: &places{list: bs},
		models: newModels(),
	}
	h.hostAgent(t.TempDir(), "")
	mapData := httptest.NewServer(h.places)
	t.Cleanup(mapData.Close)
	site := httptest.NewServer(http.HandlerFunc(serveSite))
	t.Cleanup(site.Close)
	mailConfig := h.mail.Config
	h.opts = app.Options{Clock: h.clock, Model: h.models, Email: &mailConfig, OverpassURL: mapData.URL,
		NominatimURL: mapData.URL, SiteClient: siteClient(site), Notify: []notify.Option{notify.WithRunner(noDesktop)}}

	h.build()
	t.Cleanup(func() {
		if err := h.app.Close(); err != nil {
			t.Errorf("closing the app: %v", err)
		}
	})
	// Registered after the close, so it runs before it.
	t.Cleanup(h.requireNoFailedJobs)

	st := h.settings()
	h.check(st.SetProfile(h.ctx, profile), "setting the owner profile")
	h.check(st.Set(h.ctx, "working_hours", workingHours), "setting working hours")
	if resp := h.post("/channels/email/test", nil); resp.StatusCode >= 400 {
		t.Fatalf("Test connection answered %s", resp.Status)
	}
	// A new install's channel is disabled until the owner clicks Turn on
	// email, which the Channels screen offers once the test passes.
	if resp := h.post("/channels/email/resume", nil); resp.StatusCode >= 400 {
		t.Fatalf("turning email on answered %s", resp.Status)
	}
	if s, err := h.app.Guard().ChannelState(h.ctx, "email"); err != nil || s.Status != "ok" {
		t.Fatalf("email channel after Test connection = %+v, %v; want ok", s, err)
	}
	return h
}

func noDesktop(string, ...string) error { return nil }

// hostAgent registers one agent in a new registry in dir and gives h the
// host that runs it: the host builds the agent with h.opts, and h.cfg is set
// to the agent's own config. postizAPI is where it publishes; "" when it
// does not.
func (h *harness) hostAgent(dir, postizAPI string) {
	h.t.Helper()
	st, err := fleet.Open(h.ctx, filepath.Join(dir, "outreach.db"), h.clock)
	h.check(err, "opening the registry")
	closeOnCleanup(h.t, "the registry", st.Close)
	a, err := st.CreateAgent(h.ctx, "Example agent", "book_calls")
	h.check(err, "registering the agent")
	local := fleetclient.LocalDeps{Registry: st, Browsers: fleetapp.New(fleetapp.Config{}, st, h.clock, &http.Client{})}
	hst := host.New(host.Config{DataDir: dir, PostizAPI: postizAPI}, st,
		host.Deps{Local: local, Options: func(string) app.Options { return h.opts }}, h.clock)
	h.useHost(hst, dir, a.ID, local, postizAPI)
}

// useHost makes h the agent id of hst, whose data directory is dir: h.cfg is
// set to the config the host builds the agent with, and the agent's
// directory is made, so a test may write to it before the first build.
func (h *harness) useHost(hst *host.Host, dir, id string, local fleetclient.LocalDeps, postizAPI string) {
	h.t.Helper()
	agentDir := filepath.Join(dir, "agents", id)
	h.host, h.id = hst, id
	h.cfg = config.Config{DataDir: agentDir, DBPath: filepath.Join(agentDir, "outreach.db"),
		SecretsPath: filepath.Join(agentDir, "secrets.env"), Addr: "127.0.0.1:7878", PostizAPI: postizAPI,
		Registry: fleetclient.Local(local, id)}
	h.check(os.MkdirAll(agentDir, 0o700), "making the agent's data directory")
}

// build starts the agent through the host.
func (h *harness) build() {
	h.t.Helper()
	h.check(h.host.Start(h.ctx, h.id), "starting the agent")
	h.app, _ = h.host.Agent(h.id)
}

// restart stops the agent and starts it again on the same data directory,
// as a restart of the service would.
func (h *harness) restart() {
	h.t.Helper()
	h.check(h.host.Stop(h.ctx, h.id), "stopping the agent")
	h.build()
}

func (h *harness) db() *sql.DB               { return h.app.DB() }
func (h *harness) settings() *settings.Store { return settings.New(h.db()) }
func (h *harness) messages() *message.Store  { return message.New(h.db(), h.clock) }
func (h *harness) actions() *actionlog.Log   { return actionlog.New(h.db(), h.clock) }
func (h *harness) leads() *leads.Service     { return leads.New(h.db(), h.actions(), h.clock) }
func (h *harness) sentCount() int            { return len(h.mail.Sent()) }

func (h *harness) check(err error, what string) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("%s: %v", what, err)
	}
}

// runOnce runs every due schedule and job once.
func (h *harness) runOnce() {
	h.t.Helper()
	_, err := h.app.Jobs().RunOnce(h.ctx)
	h.check(err, "running the queue")
}

// advance moves the clock on by d, then runs the queue once.
func (h *harness) advance(d time.Duration) {
	h.t.Helper()
	h.clock.Advance(d)
	h.runOnce()
}

// advanceDays runs the queue every two hours for days days. Nothing waits
// on a shorter interval once a sequence has stopped.
func (h *harness) advanceDays(days int) {
	h.t.Helper()
	for range days * 12 {
		h.advance(2 * time.Hour)
	}
}

// runUntilSent ticks every five minutes until the fake SMTP server holds n
// messages, failing after a week of ticks.
func (h *harness) runUntilSent(n int) []emailtest.RawMessage {
	h.t.Helper()
	for range 7 * 24 * 12 {
		if h.sentCount() >= n {
			return h.mail.Sent()
		}
		h.advance(tick)
	}
	h.t.Fatalf("the SMTP server received %d messages in a week of ticks, want %d", h.sentCount(), n)
	return nil
}

// post sends a form to the dashboard as the owner's browser would: to the
// loopback address, from a page of the dashboard.
func (h *harness) post(path string, form url.Values) *http.Response {
	h.t.Helper()
	req := httptest.NewRequestWithContext(h.ctx, http.MethodPost, "http://"+h.cfg.Addr+path,
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://"+h.cfg.Addr)
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, req)
	return rec.Result()
}

// createCampaign saves and activates a campaign through the dashboard's
// campaign form, failing unless the form is accepted.
func (h *harness) createCampaign(form url.Values) {
	h.t.Helper()
	resp := h.post("/campaigns", form)
	if resp.StatusCode != http.StatusSeeOther {
		body, _ := io.ReadAll(resp.Body)
		h.t.Fatalf("saving the campaign answered %s:\n%s", resp.Status, body)
	}
}

// springfieldCampaign is an active campaign for dentists in Springfield,
// US. Its place is found through the dashboard's place search.
func springfieldCampaign(dailyCap string) url.Values {
	return url.Values{
		"name": {"Springfield dentists"}, "segment": {"A"}, "status": {"active"},
		"daily_cap": {dailyCap}, "min_score": {"50"}, "country": {"US"}, "category": {"amenity=dentist"},
		"find": {"Find"}, "find_place": {"Springfield"}, "find_country": {"US"},
	}
}

// findAndDraft creates the Springfield campaign and runs the queue until
// its businesses are found, checked, scored, enrolled and drafted. The
// first pass finds, checks and scores them; campaign.enroll runs hourly.
func (h *harness) findAndDraft(dailyCap string) {
	h.t.Helper()
	h.createCampaign(springfieldCampaign(dailyCap))
	h.runOnce()
	h.advance(time.Hour)
}

// approveAll approves every pending approval item and returns how many.
func (h *harness) approveAll() int {
	h.t.Helper()
	items, err := h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	for _, it := range items {
		h.check(h.app.Approvals().Approve(h.ctx, it.ID), "approving")
	}
	return len(items)
}

// leadAt returns the lead whose website is on host.
func (h *harness) leadAt(host string) leads.Lead {
	h.t.Helper()
	all, err := h.leads().List(h.ctx, leads.Filter{Limit: 100})
	h.check(err, "listing leads")
	for _, l := range all {
		if l.Domain == leads.NormalizeDomain(host) {
			return l
		}
	}
	h.t.Fatalf("no lead at %s among %d leads", host, len(all))
	return leads.Lead{}
}

// actionTypes returns the types of lead leadID's actions, oldest first.
func (h *harness) actionTypes(leadID int64) []string {
	h.t.Helper()
	entries, err := h.actions().List(h.ctx, actionlog.Filter{LeadID: leadID, Limit: 1000})
	h.check(err, "listing actions")
	types := make([]string, 0, len(entries))
	for _, e := range slices.Backward(entries) {
		types = append(types, e.Type)
	}
	return types
}

// alerts counts lead leadID's alerts of kind, with title unless it is "".
func (h *harness) alerts(kind notify.Kind, title string, leadID int64) int {
	h.t.Helper()
	var n int
	err := h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM alerts
		WHERE kind = ? AND lead_id = ? AND (? = '' OR title = ?)`, string(kind), leadID, title, title).Scan(&n)
	h.check(err, "counting alerts")
	return n
}

// requireNoFailedJobs fails the test for any job that returned an error, so
// a missing handler or a broken wire shows up even when the scenario's own
// assertions pass.
func (h *harness) requireNoFailedJobs() {
	rows, err := h.db().QueryContext(context.WithoutCancel(h.ctx),
		`SELECT kind, status, last_error FROM jobs WHERE last_error != '' ORDER BY id`)
	if err != nil {
		h.t.Errorf("reading jobs: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var kind, status, lastErr string
		if err := rows.Scan(&kind, &status, &lastErr); err != nil {
			h.t.Errorf("reading jobs: %v", err)
			return
		}
		h.t.Errorf("job %s (%s) failed: %s", kind, status, lastErr)
	}
}
