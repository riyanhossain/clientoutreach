// Package message stores the messages table and holds what every drafted
// message shares: the fixed email footer and the rules a body must pass
// before it can reach the approval queue.
package message

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Directions of a message.
const (
	DirectionOut = "out"
	DirectionIn  = "in"
)

// Statuses of a message (architecture §4). Outbound messages move from
// StatusDraft onwards; inbound messages are always StatusReceived.
const (
	StatusDraft     = "draft"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusScheduled = "scheduled"
	StatusSending   = "sending"
	StatusSent      = "sent"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusReceived  = "received"
)

func validStatus(status string) bool {
	switch status {
	case StatusDraft, StatusApproved, StatusRejected, StatusScheduled, StatusSending,
		StatusSent, StatusFailed, StatusCancelled, StatusReceived:
		return true
	}
	return false
}

// Message is one row of the messages table. A zero EnrollmentID, MailboxID,
// StepNo, ScheduledAt or SentAt, and an empty OriginalBody, mean "not set"
// and are stored as NULL. Action is empty for every email, whose action is
// derived from the message as before.
type Message struct {
	ID, LeadID, EnrollmentID int64
	MailboxID                int64 // the mailbox it is sent from or arrived at
	Channel, Direction       string
	StepNo                   int
	To, From, Subject, Body  string
	OriginalBody, Status     string
	ScheduledAt, SentAt      time.Time
	ExternalID, InReplyTo    string
	PromptID                 string
	PromptVersion            int
	Model, Classification    string
	Action                   string // a browser action: "comment", "connect" or "message"
	BuiltOn                  string // step 1's evidence: a quote's id or a finding's code
	CreatedAt                time.Time
}

// Store reads and writes the messages table.
type Store struct {
	db  *sql.DB
	clk clock.Clock
}

// New returns a Store over db.
func New(db *sql.DB, c clock.Clock) *Store {
	return &Store{db: db, clk: c}
}

// execer is what Insert and InsertTx share: a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const columns = `id, lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr, subject,
	body, original_body, status, scheduled_at, sent_at, external_id, in_reply_to, prompt_id,
	prompt_version, model, classification, created_at, mailbox_id, action, built_on`

// Insert stores m as a new message created now and returns its id. m.ID and
// m.CreatedAt are ignored.
func (s *Store) Insert(ctx context.Context, m Message) (int64, error) {
	return s.insert(ctx, s.db, m)
}

// InsertTx is Insert inside the caller's transaction, so a message and the
// state change that created it commit together.
func (s *Store) InsertTx(ctx context.Context, tx *sql.Tx, m Message) (int64, error) {
	return s.insert(ctx, tx, m)
}

func (s *Store) insert(ctx context.Context, e execer, m Message) (int64, error) {
	res, err := e.ExecContext(ctx, `
INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr, from_addr, subject,
	body, original_body, status, scheduled_at, sent_at, external_id, in_reply_to, prompt_id,
	prompt_version, model, classification, created_at, mailbox_id, action, built_on)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.LeadID, nullInt(m.EnrollmentID), m.Channel, m.Direction, nullInt(int64(m.StepNo)),
		m.To, m.From, m.Subject, m.Body, nullString(m.OriginalBody), m.Status,
		nullTime(m.ScheduledAt), nullTime(m.SentAt), m.ExternalID, m.InReplyTo, m.PromptID,
		m.PromptVersion, m.Model, m.Classification, store.Ms(s.clk.Now()), nullInt(m.MailboxID), m.Action, m.BuiltOn)
	if err != nil {
		return 0, fmt.Errorf("inserting message: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("reading message id: %w", err)
	}
	return id, nil
}

// Get returns the message with id. A missing message is an error wrapping
// sql.ErrNoRows.
func (s *Store) Get(ctx context.Context, id int64) (Message, error) {
	m, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM messages WHERE id = ?`, id))
	if err != nil {
		return Message{}, fmt.Errorf("getting message %d: %w", id, err)
	}
	return m, nil
}

// Update writes every field of m except LeadID and CreatedAt to the message
// with m.ID. A missing message is an error wrapping sql.ErrNoRows.
func (s *Store) Update(ctx context.Context, m Message) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE messages SET enrollment_id = ?, channel = ?, direction = ?, step_no = ?, to_addr = ?,
	from_addr = ?, subject = ?, body = ?, original_body = ?, status = ?, scheduled_at = ?,
	sent_at = ?, external_id = ?, in_reply_to = ?, prompt_id = ?, prompt_version = ?, model = ?,
	classification = ?, mailbox_id = ?, action = ?, built_on = ?
WHERE id = ?`,
		nullInt(m.EnrollmentID), m.Channel, m.Direction, nullInt(int64(m.StepNo)), m.To, m.From,
		m.Subject, m.Body, nullString(m.OriginalBody), m.Status, nullTime(m.ScheduledAt),
		nullTime(m.SentAt), m.ExternalID, m.InReplyTo, m.PromptID, m.PromptVersion, m.Model,
		m.Classification, nullInt(m.MailboxID), m.Action, m.BuiltOn, m.ID)
	if err != nil {
		return fmt.Errorf("updating message %d: %w", m.ID, err)
	}
	return requireOneRow(res, m.ID)
}

// SetStatus changes a message's status. A status not in architecture §4's
// list is rejected before anything is written.
func (s *Store) SetStatus(ctx context.Context, id int64, status string) error {
	if !validStatus(status) {
		return fmt.Errorf("setting message %d status: unknown status %q", id, status)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE messages SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return fmt.Errorf("setting message %d status: %w", id, err)
	}
	return requireOneRow(res, id)
}

func requireOneRow(res sql.Result, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting updated messages: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("message %d: %w", id, sql.ErrNoRows)
	}
	return nil
}

// ListByLead returns a lead's messages, oldest first.
func (s *Store) ListByLead(ctx context.Context, leadID int64) ([]Message, error) {
	return s.list(ctx, `SELECT `+columns+` FROM messages WHERE lead_id = ? ORDER BY created_at, id`, leadID)
}

// ListByEnrollment returns an enrolment's messages in step order.
func (s *Store) ListByEnrollment(ctx context.Context, enrollmentID int64) ([]Message, error) {
	return s.list(ctx, `SELECT `+columns+` FROM messages WHERE enrollment_id = ? ORDER BY step_no, id`,
		enrollmentID)
}

// ListByStatus returns at most limit messages with status, the earliest
// scheduled_at first.
func (s *Store) ListByStatus(ctx context.Context, status string, limit int) ([]Message, error) {
	return s.list(ctx,
		`SELECT `+columns+` FROM messages WHERE status = ? ORDER BY scheduled_at, id LIMIT ?`,
		status, limit)
}

// FindByExternalID returns the message the channel knows by externalID. An
// empty externalID matches nothing, since every unsent message has one.
func (s *Store) FindByExternalID(ctx context.Context, externalID string) (Message, bool, error) {
	if externalID == "" {
		return Message{}, false, nil
	}
	m, err := scan(s.db.QueryRowContext(ctx,
		`SELECT `+columns+` FROM messages WHERE external_id = ? ORDER BY id LIMIT 1`, externalID))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil {
		return Message{}, false, fmt.Errorf("finding message by external id: %w", err)
	}
	return m, true, nil
}

func (s *Store) list(ctx context.Context, query string, args ...any) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()

	var ms []Message
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning message: %w", err)
		}
		ms = append(ms, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading messages: %w", err)
	}
	return ms, nil
}

// scanner is a *sql.Row or *sql.Rows.
type scanner interface{ Scan(dest ...any) error }

// scan reads one row in the order of columns. Its error is returned as is,
// so callers can test for sql.ErrNoRows and add their own context.
func scan(row scanner) (Message, error) {
	var (
		m                    Message
		enrollmentID, stepNo sql.NullInt64
		mailboxID            sql.NullInt64
		originalBody         sql.NullString
		scheduledAt, sentAt  sql.NullInt64
		createdAt            int64
	)
	err := row.Scan(&m.ID, &m.LeadID, &enrollmentID, &m.Channel, &m.Direction, &stepNo, &m.To,
		&m.From, &m.Subject, &m.Body, &originalBody, &m.Status, &scheduledAt, &sentAt,
		&m.ExternalID, &m.InReplyTo, &m.PromptID, &m.PromptVersion, &m.Model, &m.Classification,
		&createdAt, &mailboxID, &m.Action, &m.BuiltOn)
	if err != nil {
		return Message{}, err
	}
	m.EnrollmentID = enrollmentID.Int64
	m.MailboxID = mailboxID.Int64
	m.StepNo = int(stepNo.Int64)
	m.OriginalBody = originalBody.String
	m.ScheduledAt = store.FromMs(scheduledAt.Int64)
	m.SentAt = store.FromMs(sentAt.Int64)
	m.CreatedAt = store.FromMs(createdAt)
	return m, nil
}

// nullInt, nullString and nullTime store "not set" as NULL, so a nullable
// column keeps meaning "absent" rather than holding a zero.
func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.Ms(t)
}
