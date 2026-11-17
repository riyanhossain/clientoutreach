// Package pool is the register of the mailboxes a bot sends from
// (architecture-fleet §13): adding, removing, pausing and resuming them, and
// which of them may send now. A bot with one mailbox is a pool of one.
package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Mailbox is one row of the mailboxes table: an address the bot sends from
// and reads replies at. Its password is in the secrets store as
// "mailbox:<address>", never here. Zero times are unset.
type Mailbox struct {
	ID            int64
	Way           string // "gmail", "other" or "own_server"
	Address       string
	Login         string
	IMAPAddr      string // host:port with implicit TLS
	SMTPAddr      string // host:port with STARTTLS
	Domain        string // the address's domain, which an own_server mailbox's preflight checks
	CapPerDay     int    // first contacts a day once its ramp is done
	Status        string // "ok", "paused" or "removed"
	PauseReason   string // one of architecture-fleet §13.2's pause reasons while paused
	PausedAt      time.Time
	ResumedAt     time.Time
	RampStartedAt time.Time // set at its first confirmed send
	InboxCursorAt time.Time // the newest message the inbox has processed from it
	CreatedAt     time.Time
}

// Service reads and changes the pool.
type Service struct {
	db       *sql.DB
	settings *settings.Store
	log      *actionlog.Log
	notify   *notify.Notifier
	clock    clock.Clock
}

// New returns a Service over db.
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, n *notify.Notifier, c clock.Clock) *Service {
	return &Service{db: db, settings: st, log: l, notify: n, clock: c}
}

// columns are the mailboxes columns in Mailbox's field order. Unset times read
// as 0, which store.FromMs turns back into the zero time.
const columns = `id, way, address, login, imap_addr, smtp_addr, domain, cap_per_day, status, pause_reason,
	COALESCE(paused_at, 0), COALESCE(resumed_at, 0), COALESCE(ramp_started_at, 0), COALESCE(inbox_cursor_at, 0),
	created_at`

// List returns the pool, oldest first: every mailbox not removed.
func (s *Service) List(ctx context.Context) ([]Mailbox, error) {
	return s.query(ctx, `SELECT `+columns+` FROM mailboxes WHERE status != 'removed' ORDER BY id`)
}

// Get returns mailbox id, removed or not, or an error wrapping sql.ErrNoRows
// when there is none.
func (s *Service) Get(ctx context.Context, id int64) (Mailbox, error) {
	m, err := scanMailbox(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM mailboxes WHERE id = ?`, id))
	if err != nil {
		return Mailbox{}, fmt.Errorf("reading mailbox %d: %w", id, err)
	}
	return m, nil
}

// Add puts m in the pool and returns its id. Its way, address, login and
// servers must pass settings.Mailbox.Validate, and an own_server mailbox needs
// the owner's mail server set first. A zero CapPerDay takes the way's default;
// any other must be 1 to 50. Add sets the domain, status and times itself, so
// a new mailbox always starts at the bottom of its own ramp.
func (s *Service) Add(ctx context.Context, m Mailbox) (int64, error) {
	if err := (settings.Mailbox{Way: m.Way, Address: m.Address, Login: m.Login,
		IMAPAddr: m.IMAPAddr, SMTPAddr: m.SMTPAddr}).Validate(); err != nil {
		return 0, err
	}
	if m.Way == "own_server" {
		var srv settings.MailServer
		if err := s.settings.Get(ctx, "mail_server", &srv); err != nil {
			return 0, err
		}
		if srv.Validate() != nil {
			return 0, errors.New("Set up your mail server first: its name and IPv4 address.")
		}
	}
	if m.CapPerDay == 0 {
		m.CapPerDay = defaultCapPerDay(m.Way)
	}
	if m.CapPerDay < 1 || m.CapPerDay > 50 {
		return 0, errors.New("A mailbox sends between 1 and 50 first messages a day.")
	}
	m.RampStartedAt, m.InboxCursorAt = time.Time{}, time.Time{}

	var id int64
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		id, err = s.insert(ctx, tx, m)
		return err
	})
	return id, err
}

// Remove takes mailbox id out of the pool. Its row stays, marked removed, so
// the messages it sent keep their mailbox; removing it again does nothing.
func (s *Service) Remove(ctx context.Context, id int64) error {
	_, err := s.change(ctx, id, actionlog.Entry{Type: actionlog.MailboxRemoved},
		`UPDATE mailboxes SET status = 'removed' WHERE id = ? AND status != 'removed'`, id)
	return err
}

// defaultCapPerDay is a way's cap_per_day when Add is given none
// (architecture-fleet §13.1).
func defaultCapPerDay(way string) int {
	if way == "own_server" {
		return 30
	}
	return 20
}

// insert writes m as a new ok mailbox and records mailbox.added, both in tx.
func (s *Service) insert(ctx context.Context, tx *sql.Tx, m Mailbox) (int64, error) {
	domain := strings.ToLower(m.Address[strings.LastIndexByte(m.Address, '@')+1:])
	res, err := tx.ExecContext(ctx, `INSERT INTO mailboxes (way, address, login, imap_addr, smtp_addr, domain,
		cap_per_day, status, pause_reason, ramp_started_at, inbox_cursor_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'ok', '', ?, ?, ?)`,
		m.Way, m.Address, m.Login, m.IMAPAddr, m.SMTPAddr, domain, m.CapPerDay,
		nullTime(m.RampStartedAt), nullTime(m.InboxCursorAt), store.Ms(s.clock.Now()))
	if err != nil {
		return 0, fmt.Errorf("adding mailbox: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("adding mailbox: reading its id: %w", err)
	}
	_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.MailboxAdded, Channel: "email",
		Detail: map[string]any{"mailbox_id": id, "way": m.Way}})
	return id, err
}

// change runs query, an UPDATE of mailbox id that matches no row when the
// mailbox is already as wanted, and records e with it when a row changed. It
// reports whether one did; a missing mailbox is an error wrapping
// sql.ErrNoRows.
func (s *Service) change(ctx context.Context, id int64, e actionlog.Entry, query string, args ...any) (bool, error) {
	changed := false
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("updating mailbox %d: %w", id, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("updating mailbox %d: %w", id, err)
		}
		if n == 0 {
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mailboxes WHERE id = ?)`, id).Scan(&exists); err != nil {
				return fmt.Errorf("reading mailbox %d: %w", id, err)
			}
			if !exists {
				return fmt.Errorf("mailbox %d: %w", id, sql.ErrNoRows)
			}
			return nil
		}
		changed = true
		e.Channel, e.Detail = "email", map[string]any{"mailbox_id": id}
		_, err = s.log.RecordTx(ctx, tx, e)
		return err
	})
	return changed, err
}

// query returns the mailboxes a SELECT of columns finds.
func (s *Service) query(ctx context.Context, q string, args ...any) ([]Mailbox, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing mailboxes: %w", err)
	}
	defer rows.Close()
	var out []Mailbox
	for rows.Next() {
		m, err := scanMailbox(rows)
		if err != nil {
			return nil, fmt.Errorf("listing mailboxes: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing mailboxes: %w", err)
	}
	return out, nil
}

func scanMailbox(row interface{ Scan(dest ...any) error }) (Mailbox, error) {
	var m Mailbox
	var pausedAt, resumedAt, rampStartedAt, cursorAt, createdAt int64
	err := row.Scan(&m.ID, &m.Way, &m.Address, &m.Login, &m.IMAPAddr, &m.SMTPAddr, &m.Domain, &m.CapPerDay,
		&m.Status, &m.PauseReason, &pausedAt, &resumedAt, &rampStartedAt, &cursorAt, &createdAt)
	if err != nil {
		return Mailbox{}, err
	}
	m.PausedAt, m.ResumedAt = store.FromMs(pausedAt), store.FromMs(resumedAt)
	m.RampStartedAt, m.InboxCursorAt, m.CreatedAt = store.FromMs(rampStartedAt), store.FromMs(cursorAt), store.FromMs(createdAt)
	return m, nil
}

// nullTime stores an unset time as NULL, so the column keeps its meaning.
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.Ms(t)
}
