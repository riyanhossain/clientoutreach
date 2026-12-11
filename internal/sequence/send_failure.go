package sequence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// maxFailures is how many definite send failures end a message, and how many
// failures to reach a mailbox's server in a row pause the mailbox.
const maxFailures = 3

// busyReason is the ledger's reason for a send refused because another
// holder had the browser environment. It is no failure of the message's own,
// so it never counts towards maxFailures.
const busyReason = "environment_busy"

// notSent records that the server definitely did not accept m, and acts on
// why (architecture-r9 §8.3):
//   - the recipient refused for good is a bounce;
//   - a rejected login, a refused sender or an unreachable server is the
//     mailbox's failure, not m's (mailboxFailed);
//   - anything else, such as the recipient refused for now, is m's: it tries
//     again an hour later until its third failure ends the enrolment and
//     alerts the owner. A challenge or an unrecognised page, which stopped the
//     browser account for every bot that shares it (R6-4), also stops m's
//     channel, with one alert, until the owner turns it on again.
func (r *Runner) notSent(ctx context.Context, m message.Message, ledgerID int64, sendErr error) error {
	switch {
	case errors.Is(sendErr, channel.ErrRecipientRefused):
		return r.bounced(ctx, m, ledgerID, sendErr)
	case errors.Is(sendErr, email.ErrAuth):
		return r.mailboxFailed(ctx, m, ledgerID, sendErr, "login_rejected")
	case errors.Is(sendErr, channel.ErrSenderRefused):
		return r.mailboxFailed(ctx, m, ledgerID, sendErr, "sender_refused")
	case errors.Is(sendErr, channel.ErrUnreachable):
		return r.mailboxFailed(ctx, m, ledgerID, sendErr, "server_unreachable")
	}
	if err := r.guard.Fail(ctx, ledgerID, sendErr.Error()); err != nil {
		return err
	}
	var ref *fleetclient.Refusal
	if errors.As(sendErr, &ref) && (ref.Reason == "challenge" || ref.Reason == "page_changed") {
		reason := "the fleet stopped the account (" + ref.Reason + "): sign in again through the fleet"
		if err := r.guard.StopChannel(ctx, m.Channel, reason); err != nil {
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
	if err := r.stop(ctx, m, "send_failed"); err != nil {
		return err
	}
	return r.alertFailed(ctx, m)
}

// bounced records that the server refused m's recipient for good, as a
// bounce report would: the address is suppressed, m fails, its enrolment
// stops as bounced, and its mailbox's health counts it. Nothing retries it.
func (r *Runner) bounced(ctx context.Context, m message.Message, ledgerID int64, sendErr error) error {
	if err := r.guard.Fail(ctx, ledgerID, sendErr.Error()); err != nil {
		return err
	}
	err := r.guard.Suppress(ctx, safety.Suppression{Kind: "email", Value: m.To, Reason: "bounce",
		LeadID: m.LeadID, SourceMessageID: m.ID})
	if err != nil {
		return err
	}
	if err := r.messages.SetStatus(ctx, m.ID, message.StatusFailed); err != nil {
		return err
	}
	if err := r.stop(ctx, m, "bounced"); err != nil {
		return err
	}
	_, err = r.pool.Record(ctx, pool.Event{MailboxID: m.MailboxID, Kind: "bounce", MessageID: m.ID})
	return err
}

// mailboxFailed records a failure of m's mailbox, for pause reason reason,
// which failures never counts against m: m waits an hour. A rejected login or
// a refused sender pauses the mailbox, and only it, until the owner resumes
// it; an unreachable server pauses it at the third failure in a row.
func (r *Runner) mailboxFailed(ctx context.Context, m message.Message, ledgerID int64, sendErr error,
	reason string) error {
	if err := r.guard.Fail(ctx, ledgerID, reason+": "+sendErr.Error()); err != nil {
		return err
	}
	pause := reason != "server_unreachable"
	if !pause {
		n, err := r.unreachable(ctx, m.MailboxID)
		if err != nil {
			return err
		}
		pause = n >= maxFailures
	}
	if pause {
		if err := r.pool.Pause(ctx, m.MailboxID, reason); err != nil {
			return err
		}
	}
	return r.setScheduled(ctx, m.ID, message.StatusSending, r.clock.Now().Add(time.Hour))
}

// counted reports whether a send failed for reason counts towards
// maxFailures: a busy environment and mailboxFailed's reasons do not.
func counted(reason string) bool {
	prefix, _, _ := strings.Cut(reason, ":")
	switch prefix {
	case busyReason, "login_rejected", "sender_refused", "server_unreachable":
		return false
	}
	return true
}

// failures counts m's definite send failures that count. The ledger reuses
// one row per message, so only the action log keeps every send.failed.
func (r *Runner) failures(ctx context.Context, m message.Message) (int, error) {
	entries, err := r.log.List(ctx, actionlog.Filter{Types: []string{actionlog.SendFailed}, LeadID: m.LeadID})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		// Detail comes back from JSON, so the id is a float64.
		if id, _ := e.Detail["message_id"].(float64); int64(id) == m.ID && counted(e.Reason) {
			n++
		}
	}
	return n, nil
}

// unreachable counts mailbox id's failures to reach its server in a row, from
// the action log: those since its last confirmed send, or since the owner
// last resumed it if that is later.
// shortcut: a failure counts against the mailbox its message is on now, so a
// first contact moved off a paused mailbox brings its failures along; the
// action log names no mailbox.
func (r *Runner) unreachable(ctx context.Context, id int64) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM actions a
		JOIN messages m ON m.id = json_extract(a.detail_json, '$.message_id')
		WHERE a.type = ? AND a.reason GLOB 'server_unreachable:*' AND m.mailbox_id = ?
			AND a.at >= max((SELECT COALESCE(MAX(confirmed_at), 0) FROM send_ledger WHERE mailbox_id = ?),
				(SELECT COALESCE(resumed_at, 0) FROM mailboxes WHERE id = ?))`,
		actionlog.SendFailed, id, id, id).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting the failures to reach mailbox %d's server: %w", id, err)
	}
	return n, nil
}

// alertFailed tells the owner that m, whose third failure ended it, will not
// be tried again.
func (r *Runner) alertFailed(ctx context.Context, m message.Message) error {
	l, err := r.leads.Get(ctx, m.LeadID)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("The %s to %s could not be sent after %d tries and will not be tried again.",
		strings.ReplaceAll(action(m), "_", " "), l.Name, maxFailures)
	return r.notify.Alert(ctx, notify.KindNeedsReview, "A message could not be sent", body, m.LeadID)
}
