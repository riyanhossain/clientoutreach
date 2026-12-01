package e2e

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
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
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The owner's mail server and the domain its three mailboxes send from.
// 203.0.113.0/24 is reserved for documentation, so it names no real server.
const (
	serverHost  = "mail.example.net"
	serverIPv4  = "203.0.113.10"
	poolDomain  = "studio.example.com"
	dkimKeyName = "mail"
	// testTo is where the owner sends the preflight test.
	testTo = "owner.test@example.org"
)

// poolAddresses are the three own_server mailboxes, in the order they are
// added.
var poolAddresses = []string{"anna@" + poolDomain, "ben@" + poolDomain, "cara@" + poolDomain}

// fakeDNS answers the preflight's lookups as a correctly set up domain and
// server would, and every other name, each blocklist query among them, as
// not found: the server is listed nowhere.
type fakeDNS struct{}

var dnsTXT = map[string][]string{
	poolDomain: {"v=spf1 ip4:" + serverIPv4 + " -all"},
	dkimKeyName + "._domainkey." + poolDomain: {"v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAexample"},
	"_dmarc." + poolDomain:                    {"v=DMARC1; p=quarantine"},
}

func notFound(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if name == poolDomain {
		return []*net.MX{{Host: serverHost + ".", Pref: 10}}, nil
	}
	return nil, notFound(name)
}

func (fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	if txt, ok := dnsTXT[name]; ok {
		return txt, nil
	}
	return nil, notFound(name)
}

func (fakeDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	if addr == serverIPv4 {
		return []string{serverHost + "."}, nil
	}
	return nil, notFound(addr)
}

func (fakeDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	if host == serverHost {
		return []string{serverIPv4}, nil
	}
	return nil, notFound(host)
}

// newPoolHarness is the application with three own_server mailboxes on one
// fake server, set up through the Connections screen as the mail server
// runbook has the owner do: the server, the mailboxes, email turned on, and
// the domain's preflight checked, tested and confirmed. All three are Ready.
// The owner does it the day before start, so the queue's daily schedules
// first run for the scenario, as they do in newHarness.
func newPoolHarness(t *testing.T, bs ...business) *harness {
	t.Helper()
	// Only the servers and their certificate: with no address, no version 1
	// mailbox is adopted and the pool holds just the owner's three.
	h := bootHarness(t, start.AddDate(0, 0, -1), func(h *harness) email.Config {
		return email.Config{IMAPAddr: h.mail.Config.IMAPAddr, SMTPAddr: h.mail.Config.SMTPAddr,
			OwnerName: h.mail.Config.OwnerName, RootCAs: h.mail.Config.RootCAs}
	}, bs...)

	h.postOK("/settings/connections/server", url.Values{"host": {serverHost}, "ipv4": {serverIPv4}})
	for _, address := range poolAddresses {
		password := "emailtest-" + address
		h.mail.AddMailbox(address, address, password)
		h.postOK("/settings/connections/mailboxes", url.Values{"way": {"own_server"}, "address": {address},
			"login": {address}, "password": {password},
			"imap_addr": {h.mail.Config.IMAPAddr}, "smtp_addr": {h.mail.Config.SMTPAddr}})
	}
	h.turnOnEmail()

	domain := "/settings/connections/domains/" + poolDomain
	h.postOK(domain+"/check", url.Values{"dkim_selector": {dkimKeyName}})
	h.runOnce()
	h.postOK(domain+"/test", url.Values{"to": {testTo}})
	if n := h.sentCount(); n != 1 {
		t.Fatalf("the SMTP server received %d messages after the preflight test, want the test", n)
	}
	h.postOK(domain+"/arrived", nil)

	if ready, err := h.pool().Sendable(h.ctx); err != nil || len(ready) != len(poolAddresses) {
		t.Fatalf("sendable mailboxes after the preflight = %+v, %v; want all %d", ready, err, len(poolAddresses))
	}
	h.clock.Advance(start.Sub(h.clock.Now()))
	return h
}

// bootHarness builds the application on a new data directory at time at,
// as newHarness does, with the fake resolver and the email Options prepare
// returns.
// prepare runs before the build, so it may also write the data directory.
// The owner profile and working hours are set; email is left as built.
func bootHarness(t *testing.T, at time.Time, prepare func(h *harness) email.Config, bs ...business) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{
		t:     t,
		ctx:   t.Context(),
		clock: clock.NewFake(at),
		mail:  emailtest.NewServers(t),
		cfg: config.Config{DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"), Addr: "127.0.0.1:7878"},
		places: &places{list: bs},
		models: poolModels(),
	}
	mapData := httptest.NewServer(h.places)
	t.Cleanup(mapData.Close)
	site := httptest.NewServer(http.HandlerFunc(serveSite))
	t.Cleanup(site.Close)
	mailConfig := prepare(h)
	h.opts = app.Options{Clock: h.clock, Model: h.models, Email: &mailConfig, OverpassURL: mapData.URL,
		NominatimURL: mapData.URL, SiteClient: siteClient(site), Resolver: fakeDNS{},
		Notify: []notify.Option{notify.WithRunner(noDesktop)}}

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
	return h
}

// poolModels answers forty calls of each task, enough for the trust
// scenario's thirty-odd sequences, and passes every fact check.
func poolModels() models {
	n := func(reply string) *llmtest.Fake { return llmtest.NewFake(slices.Repeat([]string{reply}, 40)...) }
	return models{"score": n(scoreReply), "draft": n(draftReply), "classify": n(interestedReply),
		"reply": n(replyDraft), "review": n(factCheckReply)}
}

const factCheckReply = `{"statements":[{"statement":"Your home page has no mobile layout.",` +
	`"evidence":"not_mobile: the home page has no viewport meta tag","matched":true}]}`

// turnOnEmail runs Test connection and Turn on email on the Channels screen.
func (h *harness) turnOnEmail() {
	h.t.Helper()
	h.postOK("/channels/email/test", nil)
	h.postOK("/channels/email/resume", nil)
	if s, err := h.app.Guard().ChannelState(h.ctx, "email"); err != nil || s.Status != "ok" {
		h.t.Fatalf("email channel = %+v, %v; want ok", s, err)
	}
}

// postOK posts a dashboard form and fails the test on an error answer.
func (h *harness) postOK(path string, form url.Values) {
	h.t.Helper()
	if resp := h.post(path, form); resp.StatusCode >= 400 {
		h.t.Fatalf("POST %s answered %s", path, resp.Status)
	}
}

func (h *harness) pool() *pool.Service {
	return pool.New(h.db(), h.settings(), h.actions(), notify.New(h.db(), h.clock, notify.WithRunner(noDesktop)),
		h.clock)
}

// mailbox returns the pool's mailbox at address.
func (h *harness) mailbox(address string) pool.Mailbox {
	h.t.Helper()
	all, err := h.pool().List(h.ctx)
	h.check(err, "listing mailboxes")
	for _, m := range all {
		if m.Address == address {
			return m
		}
	}
	h.t.Fatalf("no mailbox %s among %+v", address, all)
	return pool.Mailbox{}
}

// resume presses Resume on the Connections screen for the mailbox at address.
func (h *harness) resume(address string) {
	h.t.Helper()
	h.postOK("/settings/connections/mailboxes/"+strconv.FormatInt(h.mailbox(address).ID, 10)+"/resume", nil)
}

// outreach returns the messages the SMTP server received for leads, which
// leaves out the preflight test.
func (h *harness) outreach() []emailtest.RawMessage {
	return slices.DeleteFunc(h.mail.Sent(), func(m emailtest.RawMessage) bool { return slices.Contains(m.To, testTo) })
}

// runUntilOutreach advances the fake clock and runs the queue until the fake
// SMTP server holds n outreach messages, failing after a week of fake time.
// Unlike advanceDays, it waits for paced sends regardless of where NextSlot's
// random gap places them, and jumps straight to the next scheduled send.
func (h *harness) runUntilOutreach(n int) []emailtest.RawMessage {
	h.t.Helper()
	deadline := h.clock.Now().Add(7 * 24 * time.Hour)
	for !h.clock.Now().After(deadline) {
		if sent := h.outreach(); len(sent) >= n {
			return sent
		}
		step := h.nextOutreachStep()
		if h.clock.Now().Add(step).After(deadline) {
			break
		}
		h.advance(step)
	}
	h.t.Fatalf("the SMTP server received %d outreach messages in a week, want %d", len(h.outreach()), n)
	return nil
}

// nextOutreachStep returns how far to advance before the next sequence.tick:
// one tick when an approved message is ready to schedule, else straight to the
// earliest scheduled send (at least one tick).
func (h *harness) nextOutreachStep() time.Duration {
	h.t.Helper()
	var ready int
	err := h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM messages m
		LEFT JOIN enrollments e ON e.id = m.enrollment_id
		LEFT JOIN messages p ON p.enrollment_id = m.enrollment_id AND p.direction = 'out' AND p.step_no = m.step_no - 1
		WHERE m.direction = 'out' AND m.status = 'approved'
			AND (m.enrollment_id IS NULL OR (e.status = 'active' AND (m.step_no = 1 OR p.status = 'sent')))`).Scan(&ready)
	h.check(err, "checking approved messages")
	if ready > 0 {
		return tick
	}
	var next sql.NullInt64
	err = h.db().QueryRowContext(h.ctx, `SELECT MIN(m.scheduled_at) FROM messages m
		LEFT JOIN enrollments e ON e.id = m.enrollment_id
		WHERE m.direction = 'out' AND m.status = 'scheduled' AND (m.enrollment_id IS NULL OR e.status = 'active')`).Scan(&next)
	h.check(err, "checking next scheduled send")
	if next.Valid {
		return max(tick, store.FromMs(next.Int64).Sub(h.clock.Now()))
	}
	return tick
}

// sentFrom counts the messages to leads that each sender sent.
func (h *harness) sentFrom() map[string]int {
	counts := map[string]int{}
	for _, m := range h.outreach() {
		counts[m.From]++
	}
	return counts
}

// dentists returns n dentists, numbered from first, with hosts of their own.
func dentists(first, n int) []business {
	bs := make([]business, n)
	for i := range bs {
		id := int64(first + i)
		bs[i] = dentist(id, "dentist"+strconv.FormatInt(id, 10)+".example.net")
	}
	return bs
}

// deliveryReport delivers to the mailbox that sent raw the mail system's
// report that raw did not reach its recipient, with the RFC 3464 status and
// diagnostic given.
func (h *harness) deliveryReport(raw emailtest.RawMessage, status, diagnostic string) {
	h.t.Helper()
	m := parseMail(h.t, raw)
	// The report's own Message-ID comes from the one it quotes: reports
	// delivered at the same fake instant must still differ.
	id := m.Header.Get("Message-ID")
	h.mail.DeliverTo(raw.From, fmt.Sprintf(`From: Mail Delivery System <mailer-daemon@example.net>
To: %[1]s
Subject: Undelivered Mail Returned to Sender
Date: %[2]s
Message-ID: <report.%[3]s>
MIME-Version: 1.0
Content-Type: multipart/report; report-type=delivery-status; boundary="report"

--report
Content-Type: text/plain; charset=utf-8

Your message could not be delivered.

--report
Content-Type: message/delivery-status

Reporting-MTA: dns; mx.example.net

Final-Recipient: rfc822; %[4]s
Action: failed
Status: %[5]s
Diagnostic-Code: smtp; %[6]s

--report
Content-Type: text/rfc822-headers

From: %[1]s
To: %[4]s
Subject: %[7]s
Message-ID: %[8]s

--report--
`, raw.From, h.clock.Now().Format(time.RFC1123Z), strings.Trim(id, "<>"), raw.To[0], status, diagnostic,
		m.Header.Get("Subject"), id))
}

// oldClient is the lead a version 1 bot wrote to before the upgrade.
var oldClient = dentist(900, "oldclient.example.net")

const oldStepOneID = "<v1-step1@example.com>"

// writeVersionOneDatabase writes the database at path as a version 1 bot
// left it: the first migration only, the ramp started 30 days ago, and
// oldClient's step 1 sent two days ago from address.
func writeVersionOneDatabase(t *testing.T, path, address string) {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "store", "migrations", "0001_init.sql"))
	if err != nil {
		t.Fatalf("reading version 1's schema: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening the version 1 database: %v", err)
	}
	defer db.Close()
	rampStarted, err := json.Marshal(start.AddDate(0, 0, -30))
	if err != nil {
		t.Fatalf("encoding the ramp start: %v", err)
	}
	cursor, err := json.Marshal(start.Add(-time.Hour))
	if err != nil {
		t.Fatalf("encoding the inbox cursor: %v", err)
	}
	sentAt := store.Ms(start.AddDate(0, 0, -2))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{string(schema), nil},
		{`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL) STRICT`, nil},
		{`INSERT INTO schema_migrations (version, applied_at) VALUES (1, 0)`, nil},
		{`INSERT INTO settings (key, value_json, updated_at) VALUES ('ramp_started_at', ?, 0), ('inbox_cursor_at', ?, 0)`,
			[]any{string(rampStarted), string(cursor)}},
		{`INSERT INTO leads (id, kind, name, website, domain, country, city, segment, stage, score_reason, source,
			source_ref, created_at, updated_at)
		 VALUES (1, 'business', ?, ?, ?, 'US', 'Springfield', 'A', 'contacted', '', 'osm', 'node/900', 0, 0)`,
			[]any{oldClient.name, "http://" + oldClient.host + "/", oldClient.host}},
		{`INSERT INTO messages (id, lead_id, channel, direction, step_no, to_addr, from_addr, subject, body, status,
			sent_at, external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
		 VALUES (1, 1, 'email', 'out', 1, ?, ?, 'Your site on phones', 'Hello', 'sent', ?, ?, '', '', 0, '', '', ?)`,
			[]any{oldClient.address(), address, sentAt, oldStepOneID, sentAt}},
		{`INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at, external_id,
			fail_reason) VALUES (1, 'email', 'first_contact', ?, ?, ?, ?, '')`,
			[]any{oldClient.address(), sentAt, sentAt, oldStepOneID}},
	} {
		if _, err := db.ExecContext(t.Context(), q.sql, q.args...); err != nil {
			t.Fatalf("writing the version 1 database: %v", err)
		}
	}
}
