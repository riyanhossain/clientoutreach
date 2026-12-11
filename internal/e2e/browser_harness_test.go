package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/linkedin"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// browserHarness is the fleet harness with LinkedIn's browser network, a
// fake browser dialer over browsertest pages, and a check that every act and
// read runs under its agent's lease.
type browserHarness struct {
	*fleetHarness
	dialer           *browserDialer
	leases           *leaseCheck
	model            *browserModel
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
	eng, dialer, model := newEngine(), newBrowserDialer(t), newBrowserModel()
	for env := 1; env <= 5; env++ {
		eng.set(fmt.Sprintf("browser-%d", env), "exited")
	}
	fh := newFleetHarnessWith(t, fleetapp.Config{DockerHost: "tcp://" + startServer(t, eng).Listener.Addr().String(),
		Networks: []browser.Network{linkedin.New()}, Dialer: dialer}, model)
	fh.check(fh.fleet.Prepare(fh.ctx), "the fleet's start steps")
	bh := &browserHarness{fleetHarness: fh, dialer: dialer, leases: newLeaseCheck(t, fh.fleet), model: model}
	fh.browsers, fh.checkJobs = bh.leases, bh.requireNoUnexpectedJobs
	fh.newHost()
	return bh
}

func (bh *browserHarness) requireNoUnexpectedJobs(b *bot) {
	rows, err := b.db().QueryContext(context.WithoutCancel(b.ctx),
		`SELECT kind, last_error FROM jobs WHERE last_error != '' ORDER BY id`)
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
		if bh.allowInboxErrors && kind == "inbox.browser" && isExpectedBrowserRefusal(lastErr) {
			continue
		}
		b.t.Errorf("agent %d job %s failed: %s", b.slot, kind, lastErr)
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

// newSharedBrowserFleet creates two agents sharing environment 1 with
// LinkedIn live, turns LinkedIn on for both, and puts the clock in working
// hours.
func newSharedBrowserFleet(t *testing.T) (*browserHarness, *bot, *bot) {
	t.Helper()
	bh := newBrowserHarness(t)
	bot1, bot2 := bh.createBot("Clinic east"), bh.createBot("Clinic west")
	bh.setupEnvironment("Shared browser", "live", bot1, bot2)
	bh.turnOnLinkedIn(bot1, bot2)
	bh.clock.Advance(2 * time.Hour)
	return bh, bot1, bot2
}

// setupEnvironment creates environment 1 called name for bots, and takes its
// LinkedIn account to state as the owner does: accept the terms, sign in, go
// live. state "" adds no account.
func (bh *browserHarness) setupEnvironment(name, state string, bots ...*bot) {
	bh.t.Helper()
	_, err := bh.fleet.CreateEnvironment(bh.ctx, name)
	bh.check(err, "creating environment")
	for _, b := range bots {
		bh.check(bh.fleet.UseEnvironment(bh.ctx, b.id, 1), "assigning environment")
	}
	if state == "" {
		return
	}
	bh.check(bh.fleet.AddAccount(bh.ctx, 1, "linkedin", true), "adding LinkedIn")
	if state == "signed_out" {
		return
	}
	bh.checkSignIn()
	if state == "read_only" {
		return
	}
	bh.check(bh.fleet.GoLive(bh.ctx, 1, "linkedin"), "moving live")
}

// checkSignIn is the owner's "I've signed in" for environment 1's LinkedIn.
func (bh *browserHarness) checkSignIn() {
	bh.t.Helper()
	if ok, err := bh.fleet.CheckSignIn(bh.ctx, 1, "linkedin"); !ok || err != nil {
		bh.t.Fatalf("checking sign-in = %v, %v; want signed in", ok, err)
	}
}

func (bh *browserHarness) turnOnLinkedIn(bots ...*bot) {
	bh.t.Helper()
	for _, b := range bots {
		bh.mustRedirect(b.post("/channels/linkedin/resume", nil), fmt.Sprintf("agent %d linkedin resume", b.slot))
	}
}

func (bh *browserHarness) mustRedirect(resp *http.Response, what string) {
	bh.t.Helper()
	if resp.StatusCode != http.StatusSeeOther {
		bh.t.Fatalf("%s answered %s", what, resp.Status)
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
	bh.mustRedirect(b.post("/campaigns", form), fmt.Sprintf("agent %d saving LinkedIn campaign", b.slot))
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
