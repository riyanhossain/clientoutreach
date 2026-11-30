package summary_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/summary"
)

// t0 is Monday 16 November 2026 at 10:00 UTC; the owner's day began at
// midnight UTC.
var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

// yesterday is late on the owner's previous day.
var yesterday = t0.Add(-11 * time.Hour)

// env is a seeded instance database and the packages a summary reads.
type env struct {
	db       *sql.DB
	clock    *clock.Fake
	settings *settings.Store
	guard    *safety.Guard
	pool     *pool.Service
	notify   *notify.Notifier
	secrets  config.Secrets // version 1's secrets file
	store    *secrets.Store // the keys and passwords set on screen
	leads    int            // how many leads were added, for unique source refs
}

// newEnv returns an empty instance whose working hours, and so whose day,
// follow UTC. Desktop notifications are discarded.
func newEnv(t *testing.T) *env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	p := pool.New(db, st, actionlog.New(db, c), n, c)
	e := &env{db: db, clock: c, settings: st, notify: n, store: sec, pool: p,
		guard: safety.New(db, st, actionlog.New(db, c), n, c, safety.WithPool(p))}
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}})
	return e
}

func (e *env) set(t *testing.T, key string, value any) {
	t.Helper()
	if err := e.settings.Set(t.Context(), key, value); err != nil {
		t.Fatalf("setting %s: %v", key, err)
	}
}

// now builds the summary over the env as it stands, once the pool has
// adopted version 1's mailbox as the instance does at start.
func (e *env) now(t *testing.T) fleetclient.Summary {
	t.Helper()
	if err := e.pool.Adopt(t.Context(), e.secrets); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	s, err := summary.New(e.db, e.settings, e.guard, e.clock, e.secrets, e.store).Now(t.Context())
	if err != nil {
		t.Fatalf("Now: %v", err)
	}
	return s
}

func (e *env) exec(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	res, err := e.db.Exec(query, args...)
	if err != nil {
		t.Fatalf("seeding: %v\n%s", err, query)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}
	return id
}

// lead adds a lead at stage, found at at, and returns its id.
func (e *env) lead(t *testing.T, name, domain, stage string, at time.Time) int64 {
	t.Helper()
	e.leads++
	return e.exec(t, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage, score_reason,
		source, source_ref, created_at, updated_at) VALUES ('business', ?, ?, ?, 'US', 'Austin', 'A', ?, '',
		'manual', ?, ?, ?)`, name, "https://"+domain, domain, stage, e.leads, store.Ms(at), store.Ms(at))
}

// message adds a message for lead and returns its id. An inbound message
// carries a reply class.
func (e *env) message(t *testing.T, lead int64, direction, status, from, class string, at time.Time) int64 {
	t.Helper()
	return e.exec(t, `INSERT INTO messages (lead_id, channel, direction, to_addr, from_addr, subject, body,
		status, external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
		VALUES (?, 'email', ?, 'owner@example.org', ?, 'Hello', 'A message body', ?, '', '', '', 0, '', ?, ?)`,
		lead, direction, from, status, class, store.Ms(at))
}

// send adds a ledger entry for a new outbound message to lead: confirmed at
// confirmed, or still open when confirmed is zero.
func (e *env) send(t *testing.T, lead int64, intent, confirmed time.Time) {
	t.Helper()
	msg := e.message(t, lead, "out", "sent", "owner@example.org", "", intent)
	var confirmedAt any
	if !confirmed.IsZero() {
		confirmedAt = store.Ms(confirmed)
	}
	e.exec(t, `INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at,
		external_id, fail_reason) VALUES (?, 'email', 'first_contact', 'info@example.com', ?, ?, '', '')`,
		msg, store.Ms(intent), confirmedAt)
}

// action records an action of type typ at at with reason.
func (e *env) action(t *testing.T, typ, channel, reason, detail string, at time.Time) {
	t.Helper()
	e.exec(t, `INSERT INTO actions (at, type, channel, prompt_id, prompt_version, model, result, reason,
		duration_ms, cost_micros, detail_json) VALUES (?, ?, ?, '', 0, '', 'failed', ?, 0, 0, ?)`,
		store.Ms(at), typ, channel, reason, detail)
}

func (e *env) setClock(at time.Time) {
	c := clock.NewFake(at)
	e.clock = c
	e.pool = pool.New(e.db, e.settings, actionlog.New(e.db, c), e.notify, c)
	e.guard = safety.New(e.db, e.settings, actionlog.New(e.db, c), e.notify, c, safety.WithPool(e.pool))
}

func (e *env) insertPost(t *testing.T, weekOf, status, body string, scheduled time.Time) int64 {
	t.Helper()
	var decided any
	if status != "draft" {
		decided = store.Ms(scheduled)
	}
	return e.exec(t, `INSERT INTO posts (week_of, body, status, scheduled_at, missing_json, prompt_id,
		prompt_version, model, created_at, decided_at) VALUES (?, ?, ?, ?, '[]', 'post_batch', 1, 'example/draft', ?, ?)`,
		weekOf, body, status, store.Ms(scheduled), store.Ms(yesterday), decided)
}

func (e *env) insertPostTarget(t *testing.T, postID int64, network, status, externalID, targetURL string, updated time.Time) int64 {
	t.Helper()
	var published any
	if status == "published" {
		published = store.Ms(updated)
	}
	return e.exec(t, `INSERT INTO post_targets (post_id, network, status, external_id, url, error, published_at, updated_at)
		VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		postID, network, status, externalID, targetURL, published, store.Ms(updated))
}

func (e *env) postLedger(t *testing.T, targetID int64, network string, intent, confirmed, failed time.Time, externalID string) {
	t.Helper()
	var confirmedAt, failedAt any
	if !confirmed.IsZero() {
		confirmedAt = store.Ms(confirmed)
	}
	if !failed.IsZero() {
		failedAt = store.Ms(failed)
	}
	e.exec(t, `INSERT INTO send_ledger (post_target_id, channel, action, to_addr, intent_at, confirmed_at, failed_at,
		external_id, fail_reason) VALUES (?, ?, 'post', ?, ?, ?, ?, ?, '')`,
		targetID, network, network, store.Ms(intent), confirmedAt, failedAt, externalID)
}
