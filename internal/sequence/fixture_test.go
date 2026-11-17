package sequence_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// t0 is Monday 16 November 2026 at 10:00 UTC, inside the test working hours.
var t0 = at(16, 10, 0)

// at returns a time in November 2026 in UTC. The 16th is a Monday.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, time.UTC)
}

// fakeRefresher stands in for the inbox. Each RefreshMailbox notes the
// mailbox, runs onRefresh, as processing a newly read reply would, then
// returns err.
type fakeRefresher struct {
	calls     int
	mailboxes []int64 // the mailbox each call read, in order
	err       error
	onRefresh func()
}

func (f *fakeRefresher) RefreshMailbox(_ context.Context, id int64) error {
	f.calls++
	f.mailboxes = append(f.mailboxes, id)
	if f.onRefresh != nil {
		f.onRefresh()
	}
	return f.err
}

// env is a sequence runner over a fresh database, with the real packages
// around it, a pool whose mailboxes are on fake servers, and a fake inbox.
type env struct {
	db         *sql.DB
	clock      *clock.Fake
	settings   *settings.Store
	log        *actionlog.Log
	notify     *notify.Notifier
	leads      *leads.Service
	messages   *message.Store
	pool       *pool.Service
	secrets    *secrets.Store
	guard      *safety.Guard
	campaigns  *campaign.Service
	jobs       *jobs.Queue
	mail       *emailtest.Servers
	refresher  *fakeRefresher
	runner     *sequence.Runner
	campaignID int64
	variantID  int64
}

// newEnv returns an env whose clock starts at t0.
func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvAt(t, t0)
}

// newEnvAt returns an env whose clock starts at now, with working hours
// 09:00–17:00 UTC Monday to Friday, the countries seeded, the email channel
// on, a pool of one (mailbox 1, the fake servers' first mailbox), both
// handlers and the five-minute tick registered on the queue, and an active
// three-step campaign (days 0, 4 and 10).
func newEnvAt(t *testing.T, now time.Time) *env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(now)
	st := settings.New(db)
	l := actionlog.New(db, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening the secrets store: %v", err)
	}
	e := &env{db: db, clock: c, settings: st, log: l, notify: n, leads: leads.New(db, l, c),
		messages: message.New(db, c), pool: pool.New(db, st, l, n, c), secrets: sec, jobs: jobs.New(db, c, l),
		mail: emailtest.NewServers(t), refresher: &fakeRefresher{}}
	e.build()
	e.jobs.Register("sequence.tick", e.runner.HandleTick)
	e.jobs.Register("message.send", e.runner.HandleSend)
	e.jobs.Schedule("sequence.tick", "sequence.tick", 5*time.Minute)

	ctx := t.Context()
	if id := e.addMailbox(t, e.mail.Config); id != 1 {
		t.Fatalf("the first mailbox has id %d, want 1", id)
	}
	if err := st.SeedCountries(ctx); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	e.setWorkingHours(t, "UTC")
	if err := e.guard.ResumeChannel(ctx, "email"); err != nil {
		t.Fatalf("turning the email channel on: %v", err)
	}
	saved, err := e.campaigns.Save(ctx, campaign.Campaign{Name: "Dentists", Segment: "A", Source: "manual",
		Channel: "email", Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active"}, nil, nil)
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	_, _, variants, err := e.campaigns.Get(ctx, saved.ID)
	if err != nil {
		t.Fatalf("reading campaign: %v", err)
	}
	e.campaignID, e.variantID = saved.ID, variants[0].ID
	return e
}

// build makes e's guard, counting email per mailbox of e's pool with a
// seeded gap factor and opts, and the campaigns and runner over it, sending
// through the fake servers.
func (e *env) build(opts ...safety.Option) {
	opts = append(opts, safety.WithRand(rand.New(rand.NewPCG(1, 2))), safety.WithPool(e.pool))
	e.guard = safety.New(e.db, e.settings, e.log, e.notify, e.clock, opts...)
	e.campaigns = campaign.New(e.db, e.settings, e.leads, e.guard, e.log, e.clock)
	cfg := e.mail.Config
	cfg.Clock, cfg.Pool, cfg.Secrets = e.clock, e.pool, e.secrets
	e.runner = sequence.New(e.db, e.settings, e.messages, e.campaigns, e.leads, e.guard, email.New(cfg), e.jobs,
		e.notify, e.log, e.clock, e.refresher, e.pool)
}

// setWorkingHours sets 09:00–17:00 Monday to Friday in the time zone tz.
func (e *env) setWorkingHours(t *testing.T, tz string) {
	t.Helper()
	e.set(t, "working_hours", settings.WorkingHours{Timezone: tz, StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}})
}

func (e *env) set(t *testing.T, key string, value any) {
	t.Helper()
	if err := e.settings.Set(t.Context(), key, value); err != nil {
		t.Fatalf("setting %s: %v", key, err)
	}
}

// addressOf is the published address of the lead called name.
func addressOf(name string) string { return "info@" + name + ".example.com" }

// lead stores a qualified Segment A business in the US called name, with
// its published address, and returns its id.
func (e *env) lead(t *testing.T, name string) int64 {
	t.Helper()
	domain := name + ".example.com"
	now := store.Ms(e.clock.Now())
	id := e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score,
		score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', ?, ?, ?, 'US', '', 'A', 'qualified', 80, '', 'manual', ?, ?, ?)`,
		name, "https://"+domain, domain, name, now, now)
	e.exec(t, `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
		VALUES (?, 'email', 'email', ?, ?, 1)`, id, addressOf(name), addressOf(name))
	return id
}

// sequenceIDs names one approved sequence's rows.
type sequenceIDs struct {
	leadID, enrollmentID int64
	steps                []int64 // message ids, step 1 first
}

// approvedSequence stores a lead called name enrolled in the campaign as
// approval leaves an approved sequence: the enrolment active and one
// approved message per step.
func (e *env) approvedSequence(t *testing.T, name string) sequenceIDs {
	t.Helper()
	s := sequenceIDs{leadID: e.lead(t, name)}
	now := store.Ms(e.clock.Now())
	s.enrollmentID = e.exec(t, `INSERT INTO enrollments
		(lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at)
		VALUES (?, ?, ?, 'active', '', ?, ?)`, s.leadID, e.campaignID, e.variantID, now, now)
	for step := 1; step <= 3; step++ {
		id, err := e.messages.Insert(t.Context(), message.Message{LeadID: s.leadID, EnrollmentID: s.enrollmentID,
			Channel: "email", Direction: message.DirectionOut, StepNo: step, To: addressOf(name),
			From: "outreach@example.com", Subject: fmt.Sprintf("Step %d for %s", step, name),
			Body: "A short note about your site.", Status: message.StatusApproved})
		if err != nil {
			t.Fatalf("inserting step %d: %v", step, err)
		}
		s.steps = append(s.steps, id)
	}
	return s
}

// approvedReply stores an approved reply, with no enrolment, to the lead
// called name, answering the inbound message with Message-ID inboundID.
func (e *env) approvedReply(t *testing.T, leadID int64, name, inboundID string) int64 {
	t.Helper()
	id, err := e.messages.Insert(t.Context(), message.Message{LeadID: leadID, Channel: "email",
		Direction: message.DirectionOut, To: addressOf(name), From: "outreach@example.com",
		Subject: "Re: Your site", Body: "Thanks for getting back to me.", Status: message.StatusApproved,
		InReplyTo: inboundID})
	if err != nil {
		t.Fatalf("inserting reply: %v", err)
	}
	return id
}

// schedule puts message id in scheduled at at, as an earlier tick would: on
// mailbox 1 unless it already has a mailbox.
func (e *env) schedule(t *testing.T, id int64, at time.Time) {
	t.Helper()
	e.exec(t, `UPDATE messages SET status = 'scheduled', scheduled_at = ?, mailbox_id = COALESCE(mailbox_id, 1)
		WHERE id = ?`, store.Ms(at), id)
}

// markSent records message id as sent at at, as an earlier send would:
// from mailbox 1 unless it already has a mailbox.
func (e *env) markSent(t *testing.T, id int64, at time.Time) {
	t.Helper()
	e.exec(t, `UPDATE messages SET status = 'sent', sent_at = ?, external_id = ?,
		mailbox_id = COALESCE(mailbox_id, 1) WHERE id = ?`, store.Ms(at), fmt.Sprintf("earlier.%d@example.com", id), id)
}

// tick runs one sequence.tick and fails the test on error.
func (e *env) tick(t *testing.T) {
	t.Helper()
	if err := e.runner.HandleTick(t.Context(), json.RawMessage("null")); err != nil {
		t.Fatalf("sequence.tick: %v", err)
	}
}

// send runs one message.send for message id and returns its error.
func (e *env) send(t *testing.T, id int64) error {
	t.Helper()
	return e.runner.HandleSend(t.Context(), json.RawMessage(fmt.Sprintf(`{"message_id":%d}`, id)))
}

// mustSend runs one message.send for message id and fails the test on error.
func (e *env) mustSend(t *testing.T, id int64) {
	t.Helper()
	if err := e.send(t, id); err != nil {
		t.Fatalf("message.send %d: %v", id, err)
	}
}

// runQueue runs every due schedule and job once.
func (e *env) runQueue(t *testing.T) {
	t.Helper()
	if _, err := e.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("running the queue: %v", err)
	}
}

// queuedSends returns the message ids of the queued message.send jobs.
func (e *env) queuedSends(t *testing.T) []int64 {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(),
		`SELECT payload_json FROM jobs WHERE kind = 'message.send' AND status = 'queued' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing message.send jobs: %v", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			t.Fatalf("reading message.send job: %v", err)
		}
		var p struct {
			MessageID int64 `json:"message_id"`
		}
		if err := json.Unmarshal([]byte(payload), &p); err != nil {
			t.Fatalf("decoding message.send payload %s: %v", payload, err)
		}
		ids = append(ids, p.MessageID)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing message.send jobs: %v", err)
	}
	return ids
}

func (e *env) message(t *testing.T, id int64) message.Message {
	t.Helper()
	m, err := e.messages.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading message %d: %v", id, err)
	}
	return m
}

func (e *env) enrollment(t *testing.T, id int64) campaign.Enrollment {
	t.Helper()
	en, err := e.campaigns.Enrollment(t.Context(), id)
	if err != nil {
		t.Fatalf("reading enrolment %d: %v", id, err)
	}
	return en
}

func (e *env) leadStage(t *testing.T, id int64) leads.Stage {
	t.Helper()
	l, err := e.leads.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading lead %d: %v", id, err)
	}
	return l.Stage
}

// alerts returns the unread alerts of kind k.
func (e *env) alerts(t *testing.T, k notify.Kind) []notify.Alert {
	t.Helper()
	all, err := e.notify.List(t.Context(), true)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	var out []notify.Alert
	for _, a := range all {
		if a.Kind == k {
			out = append(out, a)
		}
	}
	return out
}

// exec runs a statement and returns the last inserted id.
func (e *env) exec(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	res, err := e.db.ExecContext(t.Context(), query, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading inserted id: %v", err)
	}
	return id
}

// header returns header key of a message the fake SMTP server received.
func header(t *testing.T, raw emailtest.RawMessage, key string) string {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw.Data))
	if err != nil {
		t.Fatalf("parsing sent message: %v", err)
	}
	return m.Header.Get(key)
}

// sentAt returns the Date header of a message the fake SMTP server
// received: the fake clock's time when the channel composed it.
func sentAt(t *testing.T, raw emailtest.RawMessage) time.Time {
	t.Helper()
	d, err := mail.ParseDate(header(t, raw, "Date"))
	if err != nil {
		t.Fatalf("parsing Date header: %v", err)
	}
	return d
}
