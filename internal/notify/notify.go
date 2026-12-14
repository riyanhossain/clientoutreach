// Package notify records alerts for the dashboard and shows them as desktop
// notifications.
package notify

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os/exec"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Kind says why the owner is being alerted.
type Kind string

// The reasons the owner is alerted (PRD §7.5).
const (
	KindHotLead        Kind = "hot_lead"
	KindChannelStopped Kind = "channel_stopped"
	KindNotRunning     Kind = "not_running"
	KindBudgetReached  Kind = "budget_reached"
	KindNeedsReview    Kind = "needs_review"
)

// listLimit caps List so the dashboard page stays small.
const listLimit = 200

// Alert is one row of the alerts table. LeadID is 0 and ReadAt is the zero
// time when the alert has no lead or has not been read.
type Alert struct {
	ID     int64
	At     time.Time
	Kind   Kind
	Title  string
	Body   string
	LeadID int64
	ReadAt time.Time
}

type runner func(name string, args ...string) error

// Option changes how a Notifier is built.
type Option func(*Notifier)

// WithRunner replaces the function that runs the desktop notification
// command, so tests can capture the call instead of starting a process.
func WithRunner(run func(name string, args ...string) error) Option {
	return func(n *Notifier) { n.run = run }
}

// Notifier stores alerts and shows them as desktop notifications.
type Notifier struct {
	db  *sql.DB
	clk clock.Clock
	run runner
}

// New returns a Notifier that stores alerts in db.
func New(db *sql.DB, c clock.Clock, opts ...Option) *Notifier {
	n := &Notifier{db: db, clk: c, run: runCommand}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

func runCommand(name string, args ...string) error {
	return exec.Command(name, args...).Run()
}

// Alert stores an alert and shows a desktop notification. It does nothing if
// an unread alert with the same kind, lead and title exists, so a repeating
// condition does not pile up. A desktop failure is logged, not returned: the
// stored row is what the owner relies on.
func (n *Notifier) Alert(ctx context.Context, k Kind, title, body string, leadID int64) error {
	// The check and the insert are one statement so they cannot interleave
	// with another Alert. lead_id IS ? matches NULL, which = would not.
	res, err := n.db.ExecContext(ctx, `
INSERT INTO alerts (at, kind, title, body, lead_id)
SELECT ?, ?, ?, ?, ?
WHERE NOT EXISTS (
    SELECT 1 FROM alerts WHERE kind = ? AND title = ? AND lead_id IS ? AND read_at IS NULL
)`, store.Ms(n.clk.Now()), string(k), title, body, nullableLead(leadID),
		string(k), title, nullableLead(leadID))
	return n.shown(ctx, k, title, body, res, err)
}

// AlertDaily is Alert for an alert with no lead, except that it also does
// nothing when an alert with the same kind and title was stored in the last
// 24 hours, read or not: reading it must not raise it again the same day.
func (n *Notifier) AlertDaily(ctx context.Context, k Kind, title, body string) error {
	now := n.clk.Now()
	res, err := n.db.ExecContext(ctx, `
INSERT INTO alerts (at, kind, title, body, lead_id)
SELECT ?, ?, ?, ?, NULL
WHERE NOT EXISTS (
    SELECT 1 FROM alerts WHERE kind = ? AND title = ? AND lead_id IS NULL AND (read_at IS NULL OR at > ?)
)`, store.Ms(now), string(k), title, body, string(k), title, store.Ms(now.Add(-24*time.Hour)))
	return n.shown(ctx, k, title, body, res, err)
}

// shown finishes an alert's insert: when it stored a row, it shows the
// desktop notification. A desktop failure is logged, not returned.
func (n *Notifier) shown(ctx context.Context, k Kind, title, body string, res sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("storing alert: %w", err)
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting stored alerts: %w", err)
	}
	if inserted == 0 {
		return nil
	}
	if err := show(n.run, title, body); err != nil {
		slog.WarnContext(ctx, "desktop notification failed", "kind", string(k), "err", err)
	}
	return nil
}

// nullableLead stores "no lead" as NULL so the column keeps its meaning.
func nullableLead(leadID int64) any {
	if leadID == 0 {
		return nil
	}
	return leadID
}

// List returns alerts newest first, at most 200. With unreadOnly it skips the
// ones already read.
func (n *Notifier) List(ctx context.Context, unreadOnly bool) ([]Alert, error) {
	rows, err := n.db.QueryContext(ctx, `
SELECT id, at, kind, title, body, lead_id, read_at
FROM alerts
WHERE NOT ? OR read_at IS NULL
ORDER BY at DESC, id DESC
LIMIT ?`, unreadOnly, listLimit)
	if err != nil {
		return nil, fmt.Errorf("listing alerts: %w", err)
	}
	defer rows.Close()

	var alerts []Alert
	for rows.Next() {
		var (
			a      Alert
			at     int64
			kind   string
			leadID sql.NullInt64
			readAt sql.NullInt64
		)
		if err := rows.Scan(&a.ID, &at, &kind, &a.Title, &a.Body, &leadID, &readAt); err != nil {
			return nil, fmt.Errorf("scanning alert: %w", err)
		}
		a.At = store.FromMs(at)
		a.Kind = Kind(kind)
		a.LeadID = leadID.Int64
		a.ReadAt = store.FromMs(readAt.Int64)
		alerts = append(alerts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading alerts: %w", err)
	}
	return alerts, nil
}

// MarkRead marks an alert read. An alert that is already read keeps its
// original read time.
func (n *Notifier) MarkRead(ctx context.Context, id int64) error {
	_, err := n.db.ExecContext(ctx,
		`UPDATE alerts SET read_at = ? WHERE id = ? AND read_at IS NULL`,
		store.Ms(n.clk.Now()), id)
	if err != nil {
		return fmt.Errorf("marking alert %d read: %w", id, err)
	}
	return nil
}

// UnreadCount returns how many alerts have not been read.
func (n *Notifier) UnreadCount(ctx context.Context) (int, error) {
	var count int
	err := n.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE read_at IS NULL`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting unread alerts: %w", err)
	}
	return count, nil
}
