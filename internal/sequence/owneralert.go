package sequence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// alertEmailGap is the least time between two alert emails; the guard holds
// owner_alert to the same hour.
const alertEmailGap = time.Hour

// titleMaxRunes caps one alert's title in the email.
const titleMaxRunes = 200

// localAddress is the app's address on a computer, where there is no public
// address, as in the sign-in's setup link.
const localAddress = "http://127.0.0.1:7878"

// SendOwnerAlert emails subject and body to the owner's own address to from
// the agent's first sendable mailbox, through the one path every message
// takes (invariant 1): the guard authorizes it with action owner_alert,
// Begin records alert.emailed, the mailbox sends it, and Confirm or Fail
// records the outcome. It reports false, with no error, when no mailbox can
// send or the guard refuses, which Authorize has recorded; a paused mailbox
// sends nothing, an alert included (invariant 16). A failed or unknown
// outcome is an error.
func (r *Runner) SendOwnerAlert(ctx context.Context, to, subject, body string) (bool, error) {
	mailboxes, err := r.pool.Sendable(ctx)
	if err != nil || len(mailboxes) == 0 {
		return false, err
	}
	s := safety.Send{Channel: "email", Action: "owner_alert", MailboxID: mailboxes[0].ID, To: to}
	d, err := r.guard.Authorize(ctx, s)
	if err != nil || !d.Allowed {
		return false, err
	}
	id, err := r.guard.Begin(ctx, s)
	if err != nil {
		return false, err
	}
	externalID, err := r.sender.Send(ctx, channel.Outbound{MailboxID: s.MailboxID, To: to, Subject: subject, Body: body})
	switch {
	case err == nil:
		return true, r.guard.Confirm(ctx, id, externalID)
	case errors.Is(err, channel.ErrNotSent):
		if err := r.guard.Fail(ctx, id, err.Error()); err != nil {
			return false, err
		}
	}
	return false, fmt.Errorf("sending the alert email from mailbox %d: %w", s.MailboxID, err)
}

// EmailAlerts runs the alerts.email job once (architecture-r9 §9.4). It
// emails the owner, at the alert_email setting, the titles of the unread
// alerts above the alerts_emailed_through setting with a link to Needs you
// at publicURL, and then moves that setting to the newest of them. It does
// nothing, and moves nothing, with no address, no such alert, an alert email
// in the last hour, or no mailbox that can send: the alerts stay unread on
// the screens and go in the next email. It reports whether it sent.
func (r *Runner) EmailAlerts(ctx context.Context, publicURL string) (bool, error) {
	var to string
	var through int64
	if err := r.settings.Get(ctx, "alert_email", &to); err != nil || to == "" {
		return false, err
	}
	if err := r.settings.Get(ctx, "alerts_emailed_through", &through); err != nil {
		return false, err
	}
	alerts, err := r.notify.List(ctx, true)
	if err != nil {
		return false, err
	}
	var titles []string
	newest := through
	for _, a := range alerts {
		if a.ID > through {
			titles, newest = append(titles, a.Title), max(newest, a.ID)
		}
	}
	if len(titles) == 0 {
		return false, nil
	}
	recent, err := r.alertEmailedSince(ctx, r.clock.Now().Add(-alertEmailGap))
	if err != nil || recent {
		return false, err
	}
	subject, body := alertEmail(titles, publicURL)
	sent, err := r.SendOwnerAlert(ctx, to, subject, body)
	if err != nil || !sent {
		return false, err
	}
	return true, r.settings.Set(ctx, "alerts_emailed_through", newest)
}

// alertEmailedSince reports whether an alert email was begun at or after
// since, sent or not.
func (r *Runner) alertEmailedSince(ctx context.Context, since time.Time) (bool, error) {
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM actions WHERE type = ? AND at >= ?)`,
		actionlog.AlertEmailed, store.Ms(since)).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("reading the last alert email: %w", err)
	}
	return found, nil
}

// alertEmail is the owner's alert email: how many alerts wait, their titles
// and a link to Needs you. It holds no alert's body, so no lead's address and
// no message text, and no opt-out line, since it goes to the owner.
func alertEmail(titles []string, publicURL string) (subject, body string) {
	if publicURL == "" {
		publicURL = localAddress
	}
	count := fmt.Sprintf("%d alerts", len(titles))
	if len(titles) == 1 {
		count = "1 alert"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Your outreach agent has %s for you:\n\n", count)
	for _, t := range titles {
		b.WriteString("- " + oneLine(t) + "\n")
	}
	fmt.Fprintf(&b, "\nSee them on Needs you: %s/needs\n", strings.TrimSuffix(publicURL, "/"))
	return "Outreach: " + count + " for you", b.String()
}

// oneLine is title on one line of at most titleMaxRunes. A title can hold a
// lead's name, which is outside text: a line break in it could pass for a
// line the agent wrote.
func oneLine(title string) string {
	title = strings.Join(strings.FieldsFunc(title, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if r := []rune(title); len(r) > titleMaxRunes {
		title = string(r[:titleMaxRunes-1]) + "…"
	}
	return title
}
