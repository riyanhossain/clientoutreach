package sequence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// HandleSend runs message.send {message_id}: it re-reads the message's
// mailbox and the owner's name, asks the guard, records the intent, sends
// from that mailbox, and records the outcome. A message on a browser network
// has no mailbox: it goes through the sender named by its channel, with its
// action and the lead's handle there. It returns an error only when nothing
// was sent, such as when the mailbox could not be re-read. Every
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
	sender, ok := r.senders[m.Channel]
	if !ok {
		return fmt.Errorf("sending message %d: this bot has no %s channel", m.ID, m.Channel)
	}
	if ok, err := r.enrolled(ctx, m); err != nil || !ok {
		return err
	}
	// Only a mailbox is re-read here; inbox.browser reads a browser network.
	if m.Channel == "email" {
		if ok, err := r.reread(ctx, m); err != nil || !ok {
			return err
		}
	}
	o, err := r.outbound(ctx, m)
	if err != nil {
		return err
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
	return r.deliver(ctx, m, sender, o, ledgerID)
}

// reread re-reads m's mailbox and reports whether m may still go: the
// refresh may have found a reply or the owner's own message, which stops the
// enrolment. A message its paused mailbox already holds is left to
// heldByPause, with no re-read.
func (r *Runner) reread(ctx context.Context, m message.Message) (bool, error) {
	if held, err := r.heldByPause(ctx, m); err != nil || held {
		return false, err
	}
	if err := r.refresher.RefreshMailbox(ctx, m.MailboxID); err != nil {
		return false, fmt.Errorf("re-reading mailbox %d before sending message %d: %w", m.MailboxID, m.ID, err)
	}
	return r.enrolled(ctx, m)
}

// outbound is m as its channel sends it. An email goes in the owner's name,
// read on every send, not once at startup, because the owner edits the
// profile in the dashboard while the app runs. A browser message carries its
// action and the lead's handle on its channel. Failing here, before the guard
// records an intent, leaves nothing for the owner to resolve.
func (r *Runner) outbound(ctx context.Context, m message.Message) (channel.Outbound, error) {
	o := channel.Outbound{MessageID: m.ID, MailboxID: m.MailboxID, To: m.To, Subject: m.Subject, Body: m.Body}
	if m.Channel != "email" {
		o.Action = action(m)
		ids, err := r.leads.Identities(ctx, m.LeadID)
		for _, id := range ids {
			if id.Channel == m.Channel && id.Kind == "handle" {
				o.Handle = id.Normalized
				break
			}
		}
		return o, err
	}
	profile, err := r.settings.Profile(ctx)
	if err != nil {
		return o, fmt.Errorf("reading the owner profile before sending message %d: %w", m.ID, err)
	}
	o.FromName = profile.Name
	if m.InReplyTo != "" {
		o.InReplyTo, o.References = m.InReplyTo, []string{m.InReplyTo}
	}
	return o, nil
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
// fleet_server_cap), a full account cap (fleet_account_cap) or the end of
// working hours, waits for it. A do-not-contact match, here or on the fleet's
// list, a contact another bot holds, or the lead's country ends the
// enrolment. A browser message its signals don't allow (no_signal) is
// cancelled. A paused or removed mailbox is mailboxPaused's. A global pause, a
// stopped channel, or a stopped or not live browser account, which the owner
// lifts, leaves the message scheduled for a later tick.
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
	case "no_signal":
		return r.stop(ctx, m, "no_signal")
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

// deliver marks m sending and sends it as o through sender; the ledger holds
// its intent as ledgerID.
func (r *Runner) deliver(ctx context.Context, m message.Message, sender channel.Sender, o channel.Outbound,
	ledgerID int64) error {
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
	externalID, err := sender.Send(ctx, o)
	switch {
	case err == nil:
		return r.sent(ctx, m, ledgerID, externalID)
	case errors.Is(err, browser.ErrBusy):
		return r.busy(ctx, m, ledgerID, err)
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
// last step, the enrolment change in one transaction; a first contact or a
// browser action moves the lead to contacted.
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
	if m.Channel != "email" {
		// A lead already further along, such as one who wrote back, stays there.
		err := r.leads.SetStage(ctx, m.LeadID, leads.StageContacted, action(m))
		if errors.Is(err, leads.ErrIllegalStage) {
			return nil
		}
		return err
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

// busy records that m's browser environment was in another holder's turn:
// nothing went out, so the ledger row fails, for Begin to reuse, and m waits
// for the refusal's retry time, or the next tick without one.
func (r *Runner) busy(ctx context.Context, m message.Message, ledgerID int64, sendErr error) error {
	if err := r.guard.Fail(ctx, ledgerID, busyReason); err != nil {
		return err
	}
	ref := &fleetclient.Refusal{RetryAt: r.clock.Now()}
	errors.As(sendErr, &ref)
	return r.setScheduled(ctx, m.ID, message.StatusSending, ref.RetryAt)
}
