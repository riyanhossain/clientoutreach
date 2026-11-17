package pool_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// start is the fake clock's time when a fixture is made.
var start = time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

type fixture struct {
	db       *sql.DB
	clock    *clock.Fake
	settings *settings.Store
	notify   *notify.Notifier
	pool     *pool.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(start)
	st := settings.New(db)
	// No desktop notification leaves a test.
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	return fixture{db: db, clock: c, settings: st, notify: n, pool: pool.New(db, st, actionlog.New(db, c), n, c)}
}

// gmail is a Gmail mailbox that Add accepts.
func gmail(address string) pool.Mailbox {
	return pool.Mailbox{Way: "gmail", Address: address, Login: address,
		IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"}
}

// ownServer is an own_server mailbox that Add accepts once setMailServer ran.
func ownServer(address string) pool.Mailbox {
	return pool.Mailbox{Way: "own_server", Address: address, Login: address,
		IMAPAddr: "mail.example.com:993", SMTPAddr: "mail.example.com:587"}
}

// setMailServer saves the owner's mail server, which own_server mailboxes need.
func (f fixture) setMailServer(t *testing.T) {
	t.Helper()
	srv := settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.10"}
	if err := f.settings.Set(t.Context(), "mail_server", srv); err != nil {
		t.Fatalf("Set mail_server: %v", err)
	}
}

func (f fixture) add(t *testing.T, m pool.Mailbox) int64 {
	t.Helper()
	id, err := f.pool.Add(t.Context(), m)
	if err != nil {
		t.Fatalf("Add(%s): %v", m.Address, err)
	}
	return id
}

func (f fixture) get(t *testing.T, id int64) pool.Mailbox {
	t.Helper()
	m, err := f.pool.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	return m
}

// ids lists the ids of ms, in order.
func ids(ms []pool.Mailbox) []int64 {
	var out []int64
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

// actions lists the recorded actions oldest first, as "type" or "type reason".
func (f fixture) actions(t *testing.T) []string {
	t.Helper()
	rows, err := f.db.QueryContext(t.Context(), `SELECT trim(type || ' ' || reason) FROM actions ORDER BY id`)
	if err != nil {
		t.Fatalf("reading actions: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatalf("scanning action: %v", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading actions: %v", err)
	}
	return out
}
