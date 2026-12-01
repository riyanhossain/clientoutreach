package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

const (
	publishWeek     = "2026-11-16"
	publishKey      = "pz-e2e-bot-1-workspace-key"
	publishKey2     = "pz-e2e-bot-2-workspace-key"
	publishKeyFresh = "pz-e2e-bot-1-reconnected-key"
)

var defaultPostBodies = []string{
	"Fast websites keep visitors reading on a phone.",
	"Clear service pages help local customers decide quickly.",
	"Small layout fixes often beat a full site rebuild.",
}

// publishHarness runs a real app instance pointed at an in-process postiztest
// fake via OUTREACH_POSTIZ_API, with a fake clock and fake model.
type publishHarness struct {
	*harness
	postiz   *postiztest.Server
	key      string
	accounts map[string]string
	posts    *posts.Service
}

// newPublishHarness builds a real instance with OUTREACH_POSTIZ_API set to
// fake (creating a default workspace with Bluesky and Mastodon if fake is
// nil). Replies defaults to a clean three-post batch.
func newPublishHarness(t *testing.T, fake *postiztest.Server, key string, replies ...string) *publishHarness {
	t.Helper()
	if key == "" {
		key = publishKey
	}
	accounts := map[string]string{}
	if fake == nil {
		fake = postiztest.New(t)
		accounts["bluesky"] = fake.AddAccount(key, "bluesky", "Example Studio Bluesky")
		accounts["mastodon"] = fake.AddAccount(key, "mastodon", "Example Studio Mastodon")
	}
	if len(replies) == 0 {
		replies = slices.Repeat([]string{postBatchJSON(defaultPostBodies...)}, 10)
	}
	dir := t.TempDir()
	clearPublishEnv(t, dir, fake.URL)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}

	h := &harness{
		t:     t,
		ctx:   t.Context(),
		clock: clock.NewFake(start),
		cfg:   cfg,
	}
	h.opts = app.Options{
		Clock:  h.clock,
		Model:  llmtest.NewFake(replies...),
		Notify: []notify.Option{notify.WithRunner(noDesktop)},
	}
	h.build()
	t.Cleanup(func() {
		if err := h.app.Close(); err != nil {
			t.Errorf("closing the app: %v", err)
		}
	})
	t.Cleanup(h.requireNoFailedJobs)

	st := h.settings()
	h.check(st.SetProfile(h.ctx, profile), "setting owner profile")
	h.check(st.Set(h.ctx, "working_hours", workingHours), "setting working hours")
	return &publishHarness{
		harness:  h,
		postiz:   fake,
		key:      key,
		accounts: accounts,
		posts:    posts.New(h.db(), st, h.actions(), h.clock),
	}
}

func clearPublishEnv(t *testing.T, dataDir, postizAPI string) {
	t.Helper()
	t.Setenv("OUTREACH_CONTAINER", "")
	t.Setenv("OUTREACH_ADDR", "127.0.0.1:7878")
	t.Setenv("OUTREACH_DATA_DIR", dataDir)
	t.Setenv("OUTREACH_SECRETS", "")
	t.Setenv("OUTREACH_POSTIZ_API", postizAPI)
	t.Setenv("OUTREACH_FLEET_URL", "")
	t.Setenv("OUTREACH_FLEET_TOKEN", "")
	t.Setenv("OUTREACH_BOT_SLOT", "")
	t.Setenv("OUTREACH_OWNER_KEY", "")
}

func postBatchJSON(bodies ...string) string {
	type entry struct {
		Body    string   `json:"body"`
		Missing []string `json:"missing"`
	}
	items := make([]entry, len(bodies))
	for i, b := range bodies {
		items[i] = entry{Body: b, Missing: []string{}}
	}
	raw, err := json.Marshal(map[string]any{"posts": items})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func (p *publishHarness) get(path string) *http.Response {
	p.t.Helper()
	req := httptest.NewRequestWithContext(p.ctx, http.MethodGet, "http://"+p.cfg.Addr+path, nil)
	rec := httptest.NewRecorder()
	p.app.Handler().ServeHTTP(rec, req)
	return rec.Result()
}

func (p *publishHarness) getBody(path string) string {
	p.t.Helper()
	resp := p.get(path)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	p.check(err, "reading GET "+path)
	if resp.StatusCode != http.StatusOK {
		p.t.Fatalf("GET %s answered %s:\n%s", path, resp.Status, body)
	}
	return string(body)
}

func (p *publishHarness) postBody(path string, form url.Values) (*http.Response, string) {
	p.t.Helper()
	resp := p.post(path, form)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	p.check(err, "reading POST "+path)
	return resp, string(body)
}

func (p *publishHarness) connectPublishing(key string, perWeek int, networks ...string) {
	p.t.Helper()
	form := url.Values{"key": {key}, "posts_per_week": {strconv.Itoa(perWeek)}, "network": networks}
	resp, body := p.postBody("/settings/connections/publishing", form)
	if resp.StatusCode != http.StatusSeeOther {
		p.t.Fatalf("saving publishing settings answered %s:\n%s", resp.Status, body)
	}
}

func (p *publishHarness) turnOnNetworks(networks ...string) {
	p.t.Helper()
	for _, net := range networks {
		resp, body := p.postBody("/channels/"+net+"/resume", nil)
		if resp.StatusCode != http.StatusSeeOther {
			p.t.Fatalf("turning on %s answered %s:\n%s", net, resp.Status, body)
		}
		if st := p.channelState(net); st.Status != "ok" {
			p.t.Fatalf("%s state after turn-on = %+v, want ok", net, st)
		}
	}
}

// setupAndDraft configures the bot on Connections, turns on networks on
// Channels, and runs the queue once so posts.plan drafts the current week.
func (p *publishHarness) setupAndDraft(networks ...string) []posts.Post {
	p.t.Helper()
	p.connectPublishing(p.key, 3, networks...)
	p.turnOnNetworks(networks...)
	p.runOnce()
	return p.weekPosts(publishWeek)
}

func (p *publishHarness) approveWeek(week string) {
	p.t.Helper()
	resp, body := p.postBody("/posts/week/"+week+"/approve", nil)
	if resp.StatusCode != http.StatusSeeOther {
		p.t.Fatalf("approving week %s answered %s:\n%s", week, resp.Status, body)
	}
}

func (p *publishHarness) weekPosts(week string) []posts.Post {
	p.t.Helper()
	ps, err := p.posts.Week(p.ctx, week)
	p.check(err, "listing posts for week "+week)
	return ps
}

func (p *publishHarness) targetsByNetwork(postID int64) map[string]posts.Target {
	p.t.Helper()
	_, tgs, err := p.posts.Get(p.ctx, postID)
	p.check(err, "reading post targets")
	out := make(map[string]posts.Target, len(tgs))
	for _, tg := range tgs {
		out[tg.Network] = tg
	}
	return out
}

func (p *publishHarness) channelState(network string) safety.State {
	p.t.Helper()
	st, err := p.app.Guard().ChannelState(p.ctx, network)
	p.check(err, "reading channel state for "+network)
	return st
}

func (p *publishHarness) unresolvedEntries() []safety.LedgerEntry {
	p.t.Helper()
	entries, err := p.app.Guard().Unresolved(p.ctx)
	p.check(err, "listing unresolved sends")
	return entries
}

func (p *publishHarness) alertsOf(kind notify.Kind) []notify.Alert {
	p.t.Helper()
	all, err := notify.New(p.db(), p.clock, notify.WithRunner(noDesktop)).List(p.ctx, false)
	p.check(err, "listing alerts")
	var out []notify.Alert
	for _, a := range all {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

// advanceTo moves the fake clock forward to target and runs the queue once.
func (p *publishHarness) advanceTo(target time.Time) {
	p.t.Helper()
	d := target.Sub(p.clock.Now())
	if d < 0 {
		p.t.Fatalf("cannot move clock backwards from %s to %s", p.clock.Now(), target)
	}
	p.advance(d)
}

func hasCreatedFor(list []postiztest.Created, key, network, integrationID, body string) bool {
	for _, c := range list {
		if c.Key == key && c.Type == "now" && c.SettingsType == network &&
			c.IntegrationID == integrationID && c.Content == body {
			return true
		}
	}
	return false
}

func countCreatedByNetwork(list []postiztest.Created, network string) int {
	n := 0
	for _, c := range list {
		if c.SettingsType == network {
			n++
		}
	}
	return n
}

func unresolvedIDForNetwork(t *testing.T, entries []safety.LedgerEntry, network string) int64 {
	t.Helper()
	for _, e := range entries {
		if e.PostTargetID != 0 && e.Channel == network {
			return e.ID
		}
	}
	t.Fatalf("no unresolved post entry for %s in %+v", network, entries)
	return 0
}

func hasAlertNaming(alerts []notify.Alert, network, forbiddenBody string) bool {
	for _, a := range alerts {
		if a.LeadID == 0 && strings.Contains(a.Body, network) && !strings.Contains(a.Body, forbiddenBody) {
			return true
		}
	}
	return false
}
