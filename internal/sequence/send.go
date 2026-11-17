package sequence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// maxFailures is how many definite send failures end a message.
const maxFailures = 3

// HandleSend runs message.send {message_id}: it re-reads the message's
// mailbox and the owner's name, asks the guard, records the intent, sends
// from that mailbox, and records the outcome. It returns an error only when
// nothing was sent, such as when the mailbox could not be re-read. Every
// outcome of the send itself returns nil, because the queue must never retry
// a send blindly: a definite failure is retried here an hour later, and an
// unknown outcome is left for the owner.
func (r *Runner) HandleSend(ctx context.Context, payload json.RawMessage) error {
	var p sendPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding message.send payload: %w", err))
	}
	m, err := r.messages.Get(ctx, p.MessageID)
	if err != nil {
		return err
	}
	if m.Status != message.StatusScheduled {
		return nil
	}
	if ok, err := r.enrolled(ctx, m); err != nil || !ok {
		return err
	}
	if err := r.refresher.RefreshMailbox(ctx, m.MailboxID); err != nil {
		return fmt.Errorf("re-reading mailbox %d before sending message %d: %w", m.MailboxID, m.ID, err)
	}
	// The refresh may have found a reply or the owner's own message, which
	// stops the enrolment.
	if ok, err := r.enrolled(ctx, m); err != nil || !ok {
		return err
	}
	// Read on every send, not once at startup, because the owner edits the
	// profile in the dashboard while the app runs. Failing here, before the
	// guard records an intent, leaves nothing for the owner to resolve.
	profile, err := r.settings.Profile(ctx)
	if err != nil {
		return fmt.Errorf("reading the owner profile before sending message %d: %w", m.ID, err)
	}
	s := safety.Send{Channel: m.Channel, Action: action(m), LeadID: m.LeadID, MessageID: m.ID,
		MailboxID: m.MailboxID, To: m.To}
	d, err := r.guard.Authorize(ctx, s)
	if err != nil {
		return err
	}
	if !d.Allowed {
		return r.refused(ctx, m, d)
	}
	ledgerID, err := r.guard.Begin(ctx, s)
	switch {
	case errors.Is(err, safety.ErrAlreadySent):
		// An earlier run recorded its intent and stopped before marking the
		// message. As sending, the tick no longer dispatches it, and the
		// guard shows the open intent to the owner.
		return r.messages.SetStatus(ctx, m.ID, message.StatusSending)
	case errors.Is(err, safety.ErrNotNow):
		return r.reslot(ctx, m)
	case err != nil:
		return err
	}
	return r.deliver(ctx, m, profile.Name, ledgerID)
}

// enrolled reports whether m's enrolment still lets it go out. A reply has
// no enrolment.
func (r *Runner) enrolled(ctx context.Context, m message.Message) (bool, error) {
	if m.EnrollmentID == 0 {
		return true, nil
	}
	en, err := r.campaigns.Enrollment(ctx, m.EnrollmentID)
	if err != nil {
		return false, err
	}
	return en.Status == "active", nil
}

// refused handles a send the guard refused. A refusal with a retry time,
// such as a full cap, the server-wide ramp (server_cap, or the fleet's
// fleet_server_cap) or the end of working hours, waits for it. A
// do-not-contact match, here or on the fleet's list, a contact another bot
// holds, or the lead's country ends the enrolment. A paused or removed
// mailbox is mailboxPaused's. A global pause or a stopped channel, which the
// owner lifts, leaves the message scheduled for a later tick.
func (r *Runner) refused(ctx context.Context, m message.Message, d safety.Decision) error {
	if !d.RetryAt.IsZero() {
		return r.setScheduled(ctx, m.ID, message.StatusScheduled, d.RetryAt)
	}
	switch d.Reason {
	case "suppressed", "suppressed_possible", "fleet_suppressed":
		return r.stop(ctx, m, "suppressed")
	case "fleet_held":
		return r.stop(ctx, m, "fleet_held")
	case "country_mode", "country_unknown":
		return r.stop(ctx, m, "country_mode")
	case "mailbox_paused":
		return r.mailboxPaused(ctx, m)
	}
	return nil
}

// stop ends m's enrolment for reason, which cancels its unsent steps. A
// reply has no enrolment, so only the reply is cancelled.
func (r *Runner) stop(ctx context.Context, m message.Message, reason string) error {
	if m.EnrollmentID != 0 {
		return r.campaigns.Stop(ctx, m.EnrollmentID, reason)
	}
	_, err := r.db.ExecContext(ctx, `UPDATE messages SET status = 'cancelled' WHERE id = ? AND status = 'scheduled'`, m.ID)
	if err != nil {
		return fmt.Errorf("cancelling message %d: %w", m.ID, err)
	}
	return nil
}

// deliver marks m sending and sends it from its mailbox in fromName; the
// ledger holds its intent as ledgerID.
func (r *Runner) deliver(ctx context.Context, m message.Message, fromName string, ledgerID int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE messages SET status = 'sending' WHERE id = ? AND status = 'scheduled'`, m.ID)
	if err != nil {
		return fmt.Errorf("marking message %d sending: %w", m.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("marking message %d sending: %w", m.ID, err)
	}
	if n == 0 {
		// A stop cancelled the message after its enrolment was checked.
		return r.guard.Fail(ctx, ledgerID, "cancelled before sending")
	}
	o := channel.Outbound{MessageID: m.ID, MailboxID: m.MailboxID, To: m.To, Subject: m.Subject, Body: m.Body,
		FromName: fromName}
	if m.InReplyTo != "" {
		o.InReplyTo, o.References = m.InReplyTo, []string{m.InReplyTo}
	}
	externalID, err := r.sender.Send(ctx, o)
	switch {
	case err == nil:
		return r.sent(ctx, m, ledgerID, externalID)
	case errors.Is(err, channel.ErrNotSent):
		return r.notSent(ctx, m, ledgerID, err)
	}
	// The server may have accepted the message. The intent stays open and the
	// message sending; the next tick shows it to the owner, and nothing
	// retries it.
	slog.WarnContext(ctx, "send outcome unknown", "message_id", m.ID, "err", err)
	return nil
}

// sent records that m went out with externalID. The message and, for the
// last step, the enrolment change in one transaction; a first contact moves
// the lead to contacted.
func (r *Runner) sent(ctx context.Context, m message.Message, ledgerID int64, externalID string) error {
	if err := r.guard.Confirm(ctx, ledgerID, externalID); err != nil {
		return err
	}
	last, err := r.lastStep(ctx, m)
	if err != nil {
		return err
	}
	now := r.clock.Now()
	err = store.InTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE messages SET status = 'sent', sent_at = ?, external_id = ? WHERE id = ?`,
			store.Ms(now), externalID, m.ID)
		if err != nil || !last {
			return err
		}
		return complete(ctx, tx, m.EnrollmentID, now)
	})
	if err != nil {
		return fmt.Errorf("recording message %d as sent: %w", m.ID, err)
	}
	if action(m) != "first_contact" {
		return nil
	}
	return r.leads.SetStage(ctx, m.LeadID, leads.StageContacted, "first_contact")
}

// lastStep reports whether m is the last step of its campaign. A reply is
// not a step.
func (r *Runner) lastStep(ctx context.Context, m message.Message) (bool, error) {
	if m.EnrollmentID == 0 {
		return false, nil
	}
	en, err := r.campaigns.Enrollment(ctx, m.EnrollmentID)
	if err != nil {
		return false, err
	}
	offsets, err := r.offsets(ctx, en.CampaignID)
	if err != nil {
		return false, err
	}
	_, more := offsets[m.StepNo+1]
	return !more, nil
}

// notSent records that the server definitely did not accept m. A rejected
// login also pauses m's mailbox, and only it, until the owner resumes it. The
// message tries again an hour later until its third failure ends the
// enrolment.
func (r *Runner) notSent(ctx context.Context, m message.Message, ledgerID int64, sendErr error) error {
	if err := r.guard.Fail(ctx, ledgerID, sendErr.Error()); err != nil {
		return err
	}
	if errors.Is(sendErr, email.ErrAuth) {
		if err := r.pool.Pause(ctx, m.MailboxID, "login_rejected"); err != nil {
			return err
		}
	}
	failures, err := r.failures(ctx, m)
	if err != nil {
		return err
	}
	if failures < maxFailures {
		return r.setScheduled(ctx, m.ID, message.StatusSending, r.clock.Now().Add(time.Hour))
	}
	if err := r.messages.SetStatus(ctx, m.ID, message.StatusFailed); err != nil {
		return err
	}
	return r.stop(ctx, m, "send_failed")
}

// failures counts m's definite send failures. The ledger reuses one row per
// message, so only the action log keeps every send.failed.
func (r *Runner) failures(ctx context.Context, m message.Message) (int, error) {
	entries, err := r.log.List(ctx, actionlog.Filter{Types: []string{actionlog.SendFailed}, LeadID: m.LeadID})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		// Detail comes back from JSON, so the id is a float64.
		if id, _ := e.Detail["message_id"].(float64); int64(id) == m.ID {
			n++
		}
	}
	return n, nil
}
