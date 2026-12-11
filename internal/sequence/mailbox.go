package sequence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// mailboxFor puts m, a reply or a first step about to be scheduled, on the
// mailbox it goes from (architecture-fleet §13.3) and returns that mailbox,
// or reports false when no mailbox can take it yet, so it waits for the next
// tick:
//   - a first step takes the sendable mailbox with the most first-contact
//     room today, and every message of its enrolment goes with it;
//   - a reply keeps the mailbox it has, the one the lead's message arrived
//     at, or else takes its conversation's: the mailbox of the latest
//     message sent to the lead, or the oldest sendable one if none was.
func (r *Runner) mailboxFor(ctx context.Context, m message.Message) (int64, bool, error) {
	var id int64
	var ok bool
	var err error
	switch {
	case m.EnrollmentID != 0:
		id, ok, err = r.roomiest(ctx)
	case m.MailboxID != 0:
		return m.MailboxID, true, nil
	default:
		id, ok, err = r.conversation(ctx, m.LeadID)
	}
	if err != nil || !ok {
		return 0, false, err
	}
	return id, true, r.stamp(ctx, m, id)
}

// roomiest returns the sendable mailbox with the most first-contact room
// today: its cap for today, less the first steps it sent today and those
// scheduled on it. Counting the scheduled ones spreads the sequences of one
// tick, which have sent nothing yet. Of equal mailboxes the oldest wins. It
// reports false when no mailbox is sendable.
func (r *Runner) roomiest(ctx context.Context) (int64, bool, error) {
	mailboxes, err := r.pool.Sendable(ctx)
	if err != nil {
		return 0, false, err
	}
	now := r.clock.Now()
	_, loc, err := r.workingHours(ctx)
	if err != nil {
		return 0, false, err
	}
	y, mo, d := now.In(loc).Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, loc)
	var best int64
	bestRoom := 0
	for _, mb := range mailboxes {
		limit, _, err := r.guard.MailboxCap(ctx, mb.ID, "first_contact", now)
		if err != nil {
			return 0, false, err
		}
		var taken int
		err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages
			WHERE mailbox_id = ? AND direction = 'out' AND step_no = 1
				AND (status = 'scheduled' OR (status = 'sent' AND sent_at >= ?))`,
			mb.ID, store.Ms(midnight)).Scan(&taken)
		if err != nil {
			return 0, false, fmt.Errorf("counting the first contacts of mailbox %d: %w", mb.ID, err)
		}
		if room := limit - taken; best == 0 || room > bestRoom {
			best, bestRoom = mb.ID, room
		}
	}
	return best, best != 0, nil
}

// conversation returns the mailbox of the latest message sent to lead
// leadID, else the oldest sendable mailbox, and reports false when there is
// neither.
func (r *Runner) conversation(ctx context.Context, leadID int64) (int64, bool, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `SELECT mailbox_id FROM messages
		WHERE lead_id = ? AND direction = 'out' AND status = 'sent' AND mailbox_id IS NOT NULL
		ORDER BY sent_at DESC, id DESC LIMIT 1`, leadID).Scan(&id)
	switch {
	case err == nil:
		return id, true, nil
	case !errors.Is(err, sql.ErrNoRows):
		return 0, false, fmt.Errorf("reading the mailbox of lead %d's conversation: %w", leadID, err)
	}
	mailboxes, err := r.pool.Sendable(ctx)
	if err != nil || len(mailboxes) == 0 {
		return 0, false, err
	}
	return mailboxes[0].ID, true, nil
}

// stamp puts m on mailbox id: a reply alone, and a first step with every
// message of its enrolment, so the whole conversation goes from one mailbox.
// message.Store.Update would write the whole row from an earlier read, so,
// like setScheduled, stamp changes only messages still approved or
// scheduled, and only their mailbox: a stop that cancelled them meanwhile
// stays as it is (architecture §3.1).
func (r *Runner) stamp(ctx context.Context, m message.Message, id int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE messages SET mailbox_id = ?
		WHERE (id = ? OR enrollment_id = ?) AND direction = 'out' AND status IN ('approved', 'scheduled')`,
		id, m.ID, m.EnrollmentID)
	if err != nil {
		return fmt.Errorf("putting message %d on mailbox %d: %w", m.ID, id, err)
	}
	return nil
}

// mailboxPaused handles a send the guard refused because its mailbox is
// paused or removed. A first step has reached no one, so it moves to the
// sendable mailbox with the most room, or waits for one. A follow-up or a
// reply belongs to its mailbox's conversation: it waits for the owner to
// resume the mailbox, and a removed mailbox ends it.
func (r *Runner) mailboxPaused(ctx context.Context, m message.Message) error {
	if action(m) == "first_contact" {
		id, ok, err := r.mailboxFor(ctx, m)
		if err != nil || !ok {
			return err
		}
		m.MailboxID = id
		return r.reslot(ctx, m)
	}
	mb, err := r.pool.Get(ctx, m.MailboxID)
	if err != nil || mb.Status != "removed" {
		return err
	}
	return r.stop(ctx, m, "mailbox_removed")
}

// heldByPause reports whether m's mailbox is paused and the guard already
// refused m for this pause. Then m is handled as that refusal was, without
// asking the guard again, so a message held by a pause writes one
// send.blocked and not one on every tick.
func (r *Runner) heldByPause(ctx context.Context, m message.Message) (bool, error) {
	mb, err := r.pool.Get(ctx, m.MailboxID)
	if err != nil || mb.Status != "paused" {
		return false, err
	}
	entries, err := r.log.List(ctx, actionlog.Filter{Types: []string{actionlog.SendBlocked}, LeadID: m.LeadID,
		Since: mb.PausedAt})
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		// Detail comes back from JSON, so the id is a float64.
		if id, _ := e.Detail["message_id"].(float64); int64(id) == m.ID && e.Reason == "mailbox_paused" {
			return true, r.mailboxPaused(ctx, m)
		}
	}
	return false, nil
}
