package safety_test

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// t0 is Monday 16 November 2026 at 10:00 UTC, inside the test working hours.
var t0 = at(16, 10, 0)

// to is the published address of a lead that env.lead stores at example.com.
const to = "info@example.com"

// at returns a time in November 2026 in UTC. The 16th is a Monday.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, time.UTC)
}

// env is a guard over a fresh database, with the packages around it.
type env struct {
	db       *sql.DB
	clock    *clock.Fake
	settings *settings.Store
	log      *actionlog.Log
	notify   *notify.Notifier
	leads    *leads.Service
	messages *message.Store
	pool     *pool.Service
	guard    *safety.Guard
}

// newEnv returns an env whose clock starts at t0.
func newEnv(t *testing.T, opts ...safety.Option) env {
	t.Helper()
	return newEnvAt(t, t0, opts...)
}

// newEnvAt returns an env whose clock starts at now, with working hours
// 09:00–17:00 UTC Monday to Friday, the target countries seeded and the email
// channel on. Desktop notifications are discarded.
func newEnvAt(t *testing.T, now time.Time, opts ...safety.Option) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(now)
	st := settings.New(db)
	l := actionlog.New(db, c)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	e := env{db: db, clock: c, settings: st, log: l, notify: n, leads: leads.New(db, l, c),
		messages: message.New(db, c), pool: pool.New(db, st, l, n, c), guard: safety.New(db, st, l, n, c, opts...)}
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}})
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	e.resume(t, "email")
	return e
}

// newPoolEnv returns an env whose guard counts email per mailbox of the
// env's pool, with the owner's mail server set so own_server mailboxes can
// join.
func newPoolEnv(t *testing.T, opts ...safety.Option) env {
	t.Helper()
	return newPoolEnvAt(t, t0, opts...)
}

func newPoolEnvAt(t *testing.T, now time.Time, opts ...safety.Option) env {
	t.Helper()
	e := newEnvAt(t, now)
	e.guard = safety.New(e.db, e.settings, e.log, e.notify, e.clock, append(opts, safety.WithPool(e.pool))...)
	e.set(t, "mail_server", settings.MailServer{Host: "mail.example.com", IPv4: "192.0.2.10"})
	return e
}

// addMailbox adds address to the pool as a way mailbox with capPerDay, or
// the way's default when it is 0, and returns its id. Its ramp has not
// started.
func (e env) addMailbox(t *testing.T, way, address string, capPerDay int) int64 {
	t.Helper()
	id, err := e.pool.Add(t.Context(), pool.Mailbox{Way: way, Address: address, Login: address,
		IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587", CapPerDay: capPerDay})
	if err != nil {
		t.Fatalf("adding mailbox %s: %v", address, err)
	}
	return id
}

// setRampStart makes mailbox id's ramp start at when, as its first confirmed
// send would.
func (e env) setRampStart(t *testing.T, id int64, when time.Time) {
	t.Helper()
	_, err := e.db.ExecContext(t.Context(), `UPDATE mailboxes SET ramp_started_at = ? WHERE id = ?`, store.Ms(when), id)
	if err != nil {
		t.Fatalf("setting the ramp start of mailbox %d: %v", id, err)
	}
}

// passPreflight records that domain passed its DNS check and that the owner
// confirmed its test message arrived, which makes its own_server mailboxes
// Ready.
func (e env) passPreflight(t *testing.T, domain string) {
	t.Helper()
	now := store.Ms(e.clock.Now())
	_, err := e.db.ExecContext(t.Context(), `INSERT INTO mail_domains
		(domain, dkim_selector, checked_at, dns_ok, result_json, test_sent_at, test_passed_at)
		VALUES (?, 'outreach', ?, 1, '{}', ?, ?)`, domain, now, now, now)
	if err != nil {
		t.Fatalf("passing the preflight of %s: %v", domain, err)
	}
}

func (e env) mailbox(t *testing.T, id int64) pool.Mailbox {
	t.Helper()
	m, err := e.pool.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	return m
}

// mailSend is e.send of an email to the published address `to` from mailbox
// mailboxID.
func (e env) mailSend(t *testing.T, l leads.Lead, mailboxID int64, action string) safety.Send {
	t.Helper()
	s := e.send(t, l, "email", action, to)
	s.MailboxID = mailboxID
	return s
}

func (e env) set(t *testing.T, key string, value any) {
	t.Helper()
	if err := e.settings.Set(t.Context(), key, value); err != nil {
		t.Fatalf("setting %s: %v", key, err)
	}
}

// setCap makes perDay the only cap, so every other channel and action has 0.
func (e env) setCap(t *testing.T, channel, action string, perDay int) {
	t.Helper()
	e.set(t, "caps", []settings.Cap{{Channel: channel, Action: action, PerDay: perDay}})
}

func (e env) resume(t *testing.T, channel string) {
	t.Helper()
	if err := e.guard.ResumeChannel(t.Context(), channel); err != nil {
		t.Fatalf("ResumeChannel(%s): %v", channel, err)
	}
}

func (e env) advanceTo(t *testing.T, when time.Time) {
	t.Helper()
	if when.Before(e.clock.Now()) {
		t.Fatalf("cannot move the clock back from %v to %v", e.clock.Now(), when)
	}
	e.clock.Advance(when.Sub(e.clock.Now()))
}

// lead stores a business called name at https://domain in country, with the
// published address info@domain.
func (e env) lead(t *testing.T, name, domain, country string) leads.Lead {
	t.Helper()
	return e.upsert(t, leads.NewLead{Kind: "business", Name: name, Website: "https://" + domain, Country: country,
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "info@" + domain, Published: true}}})
}

func (e env) upsert(t *testing.T, n leads.NewLead) leads.Lead {
	t.Helper()
	n.Source, n.SourceRef = "test", fmt.Sprintf("%s|%s|%s", n.Name, n.Website, n.Country)
	l, _, err := e.leads.Upsert(t.Context(), n)
	if err != nil {
		t.Fatalf("storing lead %q: %v", n.Name, err)
	}
	return l
}

// send stores a scheduled outbound message to the address or handle `to`
// for lead l, and returns it as a Send.
func (e env) send(t *testing.T, l leads.Lead, channel, action, to string) safety.Send {
	t.Helper()
	id, err := e.messages.Insert(t.Context(), message.Message{LeadID: l.ID, Channel: channel, Direction: "out",
		To: to, From: "outreach@example.com", Subject: "Hello", Body: "Hello", Status: "scheduled"})
	if err != nil {
		t.Fatalf("storing message: %v", err)
	}
	return safety.Send{Channel: channel, Action: action, LeadID: l.ID, MessageID: id, To: to}
}

func (e env) authorize(t *testing.T, s safety.Send) safety.Decision {
	t.Helper()
	d, err := e.guard.Authorize(t.Context(), s)
	if err != nil {
		t.Fatalf("Authorize(%+v): %v", s, err)
	}
	return d
}

func (e env) begin(t *testing.T, s safety.Send) int64 {
	t.Helper()
	id, err := e.guard.Begin(t.Context(), s)
	if err != nil {
		t.Fatalf("Begin(%+v): %v", s, err)
	}
	return id
}

func (e env) confirm(t *testing.T, ledgerID int64, externalID string) {
	t.Helper()
	if err := e.guard.Confirm(t.Context(), ledgerID, externalID); err != nil {
		t.Fatalf("Confirm(%d): %v", ledgerID, err)
	}
}

func (e env) fail(t *testing.T, ledgerID int64, reason string) {
	t.Helper()
	if err := e.guard.Fail(t.Context(), ledgerID, reason); err != nil {
		t.Fatalf("Fail(%d): %v", ledgerID, err)
	}
}

func (e env) suppress(t *testing.T, s safety.Suppression) {
	t.Helper()
	if err := e.guard.Suppress(t.Context(), s); err != nil {
		t.Fatalf("Suppress(%+v): %v", s, err)
	}
}

func (e env) suppressed(t *testing.T, l leads.Lead, to string) safety.Match {
	t.Helper()
	m, err := e.guard.Suppressed(t.Context(), l.ID, to)
	if err != nil {
		t.Fatalf("Suppressed(%d, %q): %v", l.ID, to, err)
	}
	return m
}

func (e env) nextSlot(t *testing.T, channel, action string) time.Time {
	t.Helper()
	slot, err := e.guard.NextSlot(t.Context(), channel, action)
	if err != nil {
		t.Fatalf("NextSlot(%s, %s): %v", channel, action, err)
	}
	return slot
}

func (e env) channelState(t *testing.T, channel string) safety.State {
	t.Helper()
	st, err := e.guard.ChannelState(t.Context(), channel)
	if err != nil {
		t.Fatalf("ChannelState(%s): %v", channel, err)
	}
	return st
}

func (e env) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	got, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing %s actions: %v", typ, err)
	}
	return got
}

func (e env) alerts(t *testing.T) []notify.Alert {
	t.Helper()
	got, err := e.notify.List(t.Context(), false)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	return got
}

func (e env) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	// table is a constant from the calling test, never input.
	if err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}

// checkBlocked fails t unless the action log holds exactly one send.blocked
// action, skipped, for lead leadID on email with reason.
func checkBlocked(t *testing.T, e env, leadID int64, reason string) {
	t.Helper()
	blocked := e.actions(t, actionlog.SendBlocked)
	if len(blocked) != 1 || blocked[0].Reason != reason || blocked[0].LeadID != leadID ||
		blocked[0].Channel != "email" || blocked[0].Result != actionlog.ResultSkipped {
		t.Errorf("send.blocked actions = %+v, want one skipped for lead %d with reason %q", blocked, leadID, reason)
	}
}

// checkReason fails t unless d refuses with reason, or allows when reason is
// empty.
func checkReason(t *testing.T, d safety.Decision, reason string) {
	t.Helper()
	if d.Allowed != (reason == "") || d.Reason != reason {
		t.Errorf("decision = %+v, want reason %q", d, reason)
	}
}
