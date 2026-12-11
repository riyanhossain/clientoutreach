package sequence

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// sendKind is the job that sends one message.
const sendKind = "message.send"

// ownServerSpacing is how far apart the sends one tick makes from own_server
// mailboxes run, so one agent hands the owner's mail server at most 2
// messages a minute, under its provider's 5 (architecture-r9 §5.4).
const ownServerSpacing = 30 * time.Second

// sendPayload is message.send's payload.
type sendPayload struct {
	MessageID int64 `json:"message_id"`
}

// HandleTick runs sequence.tick, in order: it marks sent each message left
// sending whose send was confirmed, schedules the next approved message of
// every active enrolment and every approved reply, enqueues message.send for
// at most one due message per mailbox, and alerts the owner to each send
// whose outcome is unknown.
func (r *Runner) HandleTick(ctx context.Context, _ json.RawMessage) error {
	if err := r.markConfirmed(ctx); err != nil {
		return err
	}
	if err := r.schedule(ctx); err != nil {
		return err
	}
	if err := r.dispatch(ctx); err != nil {
		return err
	}
	return r.alertUnresolved(ctx)
}

// candidate is an approved message that may be scheduled: a reply, or the
// lowest-numbered approved step of an active enrolment, with the status and
// send time of the step before it.
type candidate struct {
	msg        message.Message // ID, LeadID, Channel, Action, EnrollmentID, StepNo and MailboxID
	campaignID int64
	prevStatus sql.NullString
	prevSentAt sql.NullInt64
}

const candidatesQuery = `
SELECT m.id, m.lead_id, m.channel, m.action, coalesce(m.enrollment_id, 0), coalesce(m.step_no, 0),
	coalesce(m.mailbox_id, 0), coalesce(e.campaign_id, 0), p.status, p.sent_at
FROM messages m
LEFT JOIN enrollments e ON e.id = m.enrollment_id
LEFT JOIN messages p ON p.enrollment_id = m.enrollment_id AND p.direction = 'out' AND p.step_no = m.step_no - 1
WHERE m.direction = 'out' AND m.status = 'approved' AND (m.enrollment_id IS NULL OR (e.status = 'active'
	AND m.step_no = (SELECT MIN(step_no) FROM messages
		WHERE enrollment_id = m.enrollment_id AND direction = 'out' AND status = 'approved')))
ORDER BY m.id`

func (r *Runner) schedule(ctx context.Context) error {
	cands, err := r.candidates(ctx)
	if err != nil {
		return err
	}
	for _, c := range cands {
		if err := r.scheduleOne(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

// candidates reads every candidate before any is scheduled: the pool has one
// connection, so the rows must be closed before the next query.
func (r *Runner) candidates(ctx context.Context) ([]candidate, error) {
	rows, err := r.db.QueryContext(ctx, candidatesQuery)
	if err != nil {
		return nil, fmt.Errorf("listing approved messages: %w", err)
	}
	defer rows.Close()
	var cands []candidate
	for rows.Next() {
		var c candidate
		err := rows.Scan(&c.msg.ID, &c.msg.LeadID, &c.msg.Channel, &c.msg.Action, &c.msg.EnrollmentID, &c.msg.StepNo,
			&c.msg.MailboxID, &c.campaignID, &c.prevStatus, &c.prevSentAt)
		if err != nil {
			return nil, fmt.Errorf("listing approved messages: %w", err)
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing approved messages: %w", err)
	}
	return cands, nil
}

// scheduleOne schedules a reply or a first step, once it has a mailbox, at
// that mailbox's next slot, and a later step, once the step before it is
// sent, the difference in their day offsets after that send. A later step
// already has its mailbox: its first step's. A message on a browser network
// has no enrolment and no mailbox, and takes its channel's next slot.
func (r *Runner) scheduleOne(ctx context.Context, c candidate) error {
	m := c.msg
	if m.EnrollmentID == 0 || m.StepNo == 1 {
		if m.Channel == "email" {
			mailboxID, ok, err := r.mailboxFor(ctx, m)
			if err != nil || !ok {
				return err
			}
			m.MailboxID = mailboxID
		}
		t, err := r.nextSlot(ctx, m)
		if err != nil {
			return err
		}
		return r.setScheduled(ctx, m.ID, message.StatusApproved, t)
	}
	if c.prevStatus.String != message.StatusSent {
		return nil
	}
	offsets, err := r.offsets(ctx, c.campaignID)
	if err != nil {
		return err
	}
	offset, ok := offsets[m.StepNo]
	if !ok {
		// The owner cut the campaign short after approving this sequence.
		return complete(ctx, r.db, m.EnrollmentID, r.clock.Now())
	}
	t, err := r.laterStepTime(ctx, store.FromMs(c.prevSentAt.Int64), offset-offsets[m.StepNo-1])
	if err != nil {
		return err
	}
	return r.setScheduled(ctx, m.ID, message.StatusApproved, t)
}

// laterStepTime returns the time days calendar days after sentAt, at the same
// local time in the owner's time zone so a daylight saving change does not
// shift it, moved to the start of the next working window if it falls
// outside one.
func (r *Runner) laterStepTime(ctx context.Context, sentAt time.Time, days int) (time.Time, error) {
	w, loc, err := r.workingHours(ctx)
	if err != nil {
		return time.Time{}, err
	}
	t := sentAt.In(loc).AddDate(0, 0, days)
	y, mo, d := t.Date()
	for i := range 8 {
		start := time.Date(y, mo, d+i, w.StartHour, 0, 0, 0, loc)
		end := time.Date(y, mo, d+i, w.EndHour, 0, 0, 0, loc)
		if !slices.Contains(w.Weekdays, start.Weekday()) || !t.Before(end) {
			continue
		}
		if t.Before(start) {
			return start, nil
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("working hours have no valid weekday in %v", w.Weekdays)
}

// workingHours returns the owner's working hours and their time zone.
func (r *Runner) workingHours(ctx context.Context) (settings.WorkingHours, *time.Location, error) {
	w, err := r.settings.WorkingHours(ctx)
	if err != nil {
		return settings.WorkingHours{}, nil, err
	}
	loc, err := time.LoadLocation(w.Timezone)
	if err != nil {
		return settings.WorkingHours{}, nil, fmt.Errorf("loading the working hours time zone: %w", err)
	}
	return w, loc, nil
}

const dueQuery = `
SELECT m.id, m.channel, m.action, coalesce(m.enrollment_id, 0), coalesce(m.step_no, 0), coalesce(m.mailbox_id, 0),
	coalesce(b.way = 'own_server', 0)
FROM messages m LEFT JOIN enrollments e ON e.id = m.enrollment_id LEFT JOIN mailboxes b ON b.id = m.mailbox_id
WHERE m.direction = 'out' AND m.status = 'scheduled' AND m.scheduled_at <= ?
	AND (m.enrollment_id IS NULL OR e.status = 'active')
ORDER BY m.scheduled_at, m.id`

// dueMessage is a scheduled message due now, and whether its mailbox is on
// the owner's own mail server.
type dueMessage struct {
	message.Message
	ownServer bool
}

// dispatch enqueues message.send for the first due message of each mailbox,
// in the order of due, and gives every other due message a new slot, so
// messages that fell due while the computer slept go out one at a time per
// mailbox at the normal pace. The sends from own_server mailboxes run
// ownServerSpacing apart.
func (r *Runner) dispatch(ctx context.Context) error {
	due, err := r.due(ctx)
	if err != nil {
		return err
	}
	type sender struct {
		channel   string
		mailboxID int64
	}
	taken := map[sender]bool{}
	now, own := r.clock.Now(), 0
	for _, m := range due {
		from := sender{m.Channel, m.MailboxID}
		if taken[from] {
			if err := r.reslot(ctx, m.Message); err != nil {
				return err
			}
			continue
		}
		taken[from] = true
		opts := []jobs.Option{jobs.DedupeKey(fmt.Sprintf("send:%d", m.ID))}
		if m.ownServer {
			opts = append(opts, jobs.RunAt(now.Add(time.Duration(own)*ownServerSpacing)))
			own++
		}
		if _, err := r.jobs.Enqueue(ctx, sendKind, sendPayload{MessageID: m.ID}, opts...); err != nil {
			return err
		}
	}
	return nil
}

// due returns the scheduled messages due now: replies, then follow-ups,
// then first contacts and the rest, each oldest first, so a day the mail
// server's ceiling cuts short serves the people already in a conversation
// (architecture-r9 §8.2). A message whose enrolment is no longer active is
// left out, so it cannot take its mailbox's one send of the tick.
func (r *Runner) due(ctx context.Context) ([]dueMessage, error) {
	rows, err := r.db.QueryContext(ctx, dueQuery, store.Ms(r.clock.Now()))
	if err != nil {
		return nil, fmt.Errorf("listing due messages: %w", err)
	}
	defer rows.Close()
	var due []dueMessage
	for rows.Next() {
		var m dueMessage
		if err := rows.Scan(&m.ID, &m.Channel, &m.Action, &m.EnrollmentID, &m.StepNo, &m.MailboxID,
			&m.ownServer); err != nil {
			return nil, fmt.Errorf("listing due messages: %w", err)
		}
		due = append(due, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing due messages: %w", err)
	}
	slices.SortStableFunc(due, func(a, b dueMessage) int { return dueRank(a.Message) - dueRank(b.Message) })
	return due, nil
}

// dueRank is m's place in a tick's order: replies, follow-ups, the rest.
func dueRank(m message.Message) int {
	switch action(m) {
	case "reply":
		return 0
	case "follow_up":
		return 1
	}
	return 2
}

// reslot moves scheduled message m to its next slot.
func (r *Runner) reslot(ctx context.Context, m message.Message) error {
	t, err := r.nextSlot(ctx, m)
	if err != nil {
		return err
	}
	return r.setScheduled(ctx, m.ID, message.StatusScheduled, t)
}

// nextSlot is the guard's next slot for m's action: from its mailbox for an
// email, and on a browser network, which has no mailbox, from its channel.
func (r *Runner) nextSlot(ctx context.Context, m message.Message) (time.Time, error) {
	if m.Channel != "email" {
		return r.guard.NextSlot(ctx, m.Channel, action(m))
	}
	return r.guard.NextSlotFor(ctx, m.MailboxID, action(m))
}

// alertUnresolved raises a needs_review alert for each send whose outcome is
// unknown: for an email or a browser action naming the lead, one per lead
// while unread; for a post naming the network and never a lead, one per
// ledger row while unread.
// Such a send is never retried.
func (r *Runner) alertUnresolved(ctx context.Context) error {
	entries, err := r.guard.Unresolved(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.PostTargetID != 0 {
			// The row id is in the title because alerts without a lead are
			// de-duplicated by title alone.
			title := fmt.Sprintf("A post may or may not have gone out (#%d)", e.ID)
			body := fmt.Sprintf("A post to %s was interrupted before Postiz confirmed it. "+
				"It will not be retried: check the network, then mark it published or not on the Channels screen.",
				e.Channel)
			if err := r.notify.Alert(ctx, notify.KindNeedsReview, title, body, 0); err != nil {
				return err
			}
			continue
		}
		m, err := r.messages.Get(ctx, e.MessageID)
		if err != nil {
			return err
		}
		l, err := r.leads.Get(ctx, m.LeadID)
		if err != nil {
			return err
		}
		body := fmt.Sprintf("The %s to %s was interrupted before the mail server confirmed it. "+
			"It will not be retried: check the sent mail, then mark it sent or not sent on the Channels screen.",
			strings.ReplaceAll(e.Action, "_", " "), l.Name)
		if e.Channel != "email" {
			body = fmt.Sprintf("The %s to %s on %s was interrupted before the network confirmed it. "+
				"It will not be retried: check %s, then mark it sent or not sent on the Channels screen.",
				e.Action, l.Name, e.Channel, e.Channel)
		}
		err = r.notify.Alert(ctx, notify.KindNeedsReview, "A send may or may not have gone out", body, m.LeadID)
		if err != nil {
			return err
		}
	}
	return nil
}
