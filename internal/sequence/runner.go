// Package sequence schedules approved messages and sends them: paced through
// the working day, never in a burst, never twice, and never after the lead
// has replied. It is the only caller of a channel.Sender.
package sequence

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Refresher reads mailbox id of the pool now, so a reply that arrived there
// since the last poll stops its enrolment before the next message goes out
// from it. The inbox implements it.
type Refresher interface {
	RefreshMailbox(ctx context.Context, id int64) error
}

// Runner runs the sequence.tick and message.send jobs.
type Runner struct {
	db        *sql.DB
	settings  *settings.Store
	messages  *message.Store
	campaigns *campaign.Service
	leads     *leads.Service
	guard     *safety.Guard
	sender    channel.Sender            // email's, the default
	senders   map[string]channel.Sender // every sender by its channel's name, email's included
	jobs      *jobs.Queue
	notify    *notify.Notifier
	log       *actionlog.Log
	clock     clock.Clock
	refresher Refresher
	pool      *pool.Service
}

// Option changes how a Runner is built.
type Option func(*Runner)

// WithSender makes the runner send each message whose channel is s's name
// through s: a browser channel, in a fleet.
func WithSender(s channel.Sender) Option {
	return func(r *Runner) { r.senders[s.Name()] = s }
}

// New returns a Runner that sends email through s from the mailboxes of p,
// which g must count (safety.WithPool), and re-reads each mailbox with r
// before sending from it.
func New(db *sql.DB, st *settings.Store, ms *message.Store, cs *campaign.Service, ld *leads.Service,
	g *safety.Guard, s channel.Sender, q *jobs.Queue, n *notify.Notifier, l *actionlog.Log, c clock.Clock,
	r Refresher, p *pool.Service, opts ...Option) *Runner {
	run := &Runner{db: db, settings: st, messages: ms, campaigns: cs, leads: ld, guard: g, sender: s,
		senders: map[string]channel.Sender{s.Name(): s}, jobs: q, notify: n, log: l, clock: c, refresher: r, pool: p}
	for _, opt := range opts {
		opt(run)
	}
	return run
}

// action names m's send for the guard's caps and pacing: a browser
// message's own action when it has one, else a reply has no enrolment, and an
// enrolment's first step is its first contact.
func action(m message.Message) string {
	switch {
	case m.Action != "":
		return m.Action
	case m.EnrollmentID == 0:
		return "reply"
	case m.StepNo == 1:
		return "first_contact"
	}
	return "follow_up"
}

// setScheduled schedules message id at t if its status is still from.
// message.Store.Update would write the whole row from an earlier read, so a
// message that a stop cancelled meanwhile could come back; this leaves it.
func (r *Runner) setScheduled(ctx context.Context, id int64, from string, t time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE messages SET status = 'scheduled', scheduled_at = ?
		WHERE id = ? AND status = ?`, store.Ms(t), id, from)
	if err != nil {
		return fmt.Errorf("scheduling message %d: %w", id, err)
	}
	return nil
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// complete marks enrolment id completed, unless something stopped it first.
// campaign has no method for this; like approval, sequence writes the
// status in SQL so it can share the caller's transaction.
func complete(ctx context.Context, e execer, id int64, now time.Time) error {
	_, err := e.ExecContext(ctx, `UPDATE enrollments SET status = 'completed', updated_at = ?
		WHERE id = ? AND status = 'active'`, store.Ms(now), id)
	if err != nil {
		return fmt.Errorf("completing enrolment %d: %w", id, err)
	}
	return nil
}

// offsets returns the day offset of each of campaignID's steps by number.
// They are read when needed, so an edit to the campaign applies to steps not
// yet scheduled.
func (r *Runner) offsets(ctx context.Context, campaignID int64) (map[int]int, error) {
	_, steps, _, err := r.campaigns.Get(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	offsets := make(map[int]int, len(steps))
	for _, s := range steps {
		offsets[s.StepNo] = s.OffsetDays
	}
	return offsets, nil
}
