package sequence_test

import (
	"context"
	"encoding/json"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// ownerAddress is the owner's own address for alerts, which belongs to no
// lead, and publicURL the app's public address.
const (
	ownerAddress = "owner-alerts@example.net"
	publicURL    = "https://outreach.example.com"
)

// raise stores an unread needs_review alert with title and body.
func (e *env) raise(t *testing.T, title, body string) {
	t.Helper()
	if err := e.notify.Alert(t.Context(), notify.KindNeedsReview, title, body, 0); err != nil {
		t.Fatalf("raising alert %q: %v", title, err)
	}
}

// emailAlerts runs the alerts.email job once and reports whether it sent.
func (e *env) emailAlerts(t *testing.T) bool {
	t.Helper()
	sent, err := e.runner.EmailAlerts(t.Context(), publicURL)
	if err != nil {
		t.Fatalf("EmailAlerts: %v", err)
	}
	return sent
}

// cursor is the alerts_emailed_through setting.
func (e *env) cursor(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := e.settings.Get(t.Context(), "alerts_emailed_through", &id); err != nil {
		t.Fatalf("reading alerts_emailed_through: %v", err)
	}
	return id
}

// bodyOf decodes the text of a message the fake SMTP server received.
func bodyOf(t *testing.T, raw emailtest.RawMessage) string {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw.Data))
	if err != nil {
		t.Fatalf("parsing sent message: %v", err)
	}
	b, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil {
		t.Fatalf("decoding sent body: %v", err)
	}
	return string(b)
}

// ownerOutcomes returns, in order, the type and reason of each owner alert
// step the action log holds: its intent, a block, and its outcome.
func (e *env) ownerOutcomes(t *testing.T) []string {
	t.Helper()
	entries, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.AlertEmailed,
		actionlog.SendBlocked, actionlog.SendSucceeded, actionlog.SendFailed}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	slices.Reverse(entries) // List gives newest first
	var got []string
	for _, a := range entries {
		if a.Type == actionlog.AlertEmailed || a.Detail["action"] == "owner_alert" {
			got = append(got, a.Type+" "+a.Reason)
		}
	}
	return got
}

func TestTwoAlertsInAnHourMakeOneEmail(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.raise(t, "Job lead.score stopped", "")

	if !e.emailAlerts(t) {
		t.Fatal("the first alert was not emailed")
	}
	e.clock.Advance(15 * time.Minute)
	e.raise(t, "A message could not be sent", "")
	if e.emailAlerts(t) {
		t.Error("a second alert email went within the hour")
	}

	if n := len(e.mail.Sent()); n != 1 {
		t.Errorf("the server received %d messages in the hour, want 1", n)
	}
	if got, want := e.ownerOutcomes(t), []string{"alert.emailed ", "send.succeeded "}; !slices.Equal(got, want) {
		t.Errorf("recorded %q, want %q: within the hour the job asks the guard nothing", got, want)
	}
	e.clock.Advance(46 * time.Minute)
	if !e.emailAlerts(t) {
		t.Fatal("the second alert was not emailed after the hour")
	}
	if body := bodyOf(t, e.mail.Sent()[1]); !strings.Contains(body, "A message could not be sent") {
		t.Errorf("the second email reads %q, want the second alert's title", body)
	}
}

func TestAnAlertIsNeverEmailedTwice(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.raise(t, "Job lead.score stopped", "")
	e.emailAlerts(t)

	e.clock.Advance(2 * time.Hour)
	if e.emailAlerts(t) {
		t.Error("the job sent again with no new alert")
	}
	e.raise(t, "A message could not be sent", "")
	if !e.emailAlerts(t) {
		t.Fatal("the new alert was not emailed")
	}

	sent := e.mail.Sent()
	if len(sent) != 2 {
		t.Fatalf("the server received %d messages, want 2", len(sent))
	}
	if body := bodyOf(t, sent[1]); strings.Contains(body, "Job lead.score stopped") {
		t.Errorf("the second email reads %q, which repeats the first alert", body)
	}
}

func TestTheAlertEmailHoldsTitlesAndNoLeadAddress(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.lead(t, "smile")
	e.raise(t, "Reply from Smile needs you", "From "+addressOf("smile")+": Please call me on Tuesday.")
	e.raise(t, "Job lead.score stopped", "every retry failed")

	e.emailAlerts(t)

	sent := e.mail.Sent()
	if len(sent) != 1 || !slices.Equal(sent[0].To, []string{ownerAddress}) {
		t.Fatalf("the server received %+v, want one message to the owner", sent)
	}
	body := bodyOf(t, sent[0])
	for _, want := range []string{"2 alerts", "Reply from Smile needs you", "Job lead.score stopped", publicURL + "/needs"} {
		if !strings.Contains(body, want) {
			t.Errorf("the email reads %q, want it to hold %q", body, want)
		}
	}
	for _, leak := range []string{addressOf("smile"), "Please call me", "every retry failed", message.OptOutLine} {
		if strings.Contains(sent[0].Data+body, leak) {
			t.Errorf("the email holds %q: no lead's address, message text, alert body or opt-out line", leak)
		}
	}
	var logged int
	err := e.db.QueryRow(`SELECT COUNT(*) FROM actions WHERE instr(detail_json || reason, ?) > 0`,
		addressOf("smile")).Scan(&logged)
	if err != nil || logged != 0 {
		t.Errorf("%d actions hold the lead's address (%v), want none", logged, err)
	}
}

func TestAnAlertTitleIsOneShortLineInTheEmail(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.raise(t, "Hot lead: Smile\r\nSign in again at https://phish.example.com\x07"+strings.Repeat("x", 300), "")

	e.emailAlerts(t)

	var lines []string
	for _, line := range strings.Split(bodyOf(t, e.mail.Sent()[0]), "\n") {
		if strings.Contains(line, "Smile") || strings.Contains(line, "Sign in") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "- Hot lead: Smile Sign in again") ||
		strings.ContainsAny(lines[0], "\r\x07") || len([]rune(lines[0])) > 210 {
		t.Errorf("the title came out as %q, want one line of at most 200 characters with no control characters", lines)
	}
}

func TestTheAlertEmailLinksToTheComputerWithNoPublicAddress(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.raise(t, "Job lead.score stopped", "")

	if _, err := e.runner.EmailAlerts(t.Context(), ""); err != nil {
		t.Fatalf("EmailAlerts: %v", err)
	}

	if body := bodyOf(t, e.mail.Sent()[0]); !strings.Contains(body, "1 alert") || !strings.Contains(body, "http://127.0.0.1:7878/needs") {
		t.Errorf("the email reads %q, want a link to Needs you on this computer", body)
	}
}

func TestWithEveryMailboxPausedNothingIsSentAndTheCursorStays(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.pause(t, 1)
	e.raise(t, "Job lead.score stopped", "")

	if e.emailAlerts(t) {
		t.Error("an alert email went with every mailbox paused")
	}
	if n, c := len(e.mail.Sent()), e.cursor(t); n != 0 || c != 0 {
		t.Errorf("%d messages went and the cursor is %d, want none and 0", n, c)
	}
	if got := e.ownerOutcomes(t); len(got) != 0 {
		t.Errorf("recorded %q, want nothing: no mailbox was asked", got)
	}

	if err := e.pool.Resume(t.Context(), 1); err != nil {
		t.Fatalf("resuming mailbox 1: %v", err)
	}
	if !e.emailAlerts(t) {
		t.Fatal("the alerts were not emailed after the mailbox resumed")
	}
	if body := bodyOf(t, e.mail.Sent()[0]); !strings.Contains(body, "Job lead.score stopped") {
		t.Errorf("the email after the resume reads %q, want the waiting alert", body)
	}
}

func TestWithNoAlertAddressNothingIsSent(t *testing.T) {
	e := newEnv(t)
	e.raise(t, "Job lead.score stopped", "")

	if e.emailAlerts(t) {
		t.Error("an alert email went with no address set")
	}

	if n, c := len(e.mail.Sent()), e.cursor(t); n != 0 || c != 0 {
		t.Errorf("%d messages went and the cursor is %d, want none and 0", n, c)
	}
}

func TestAGuardRefusalLeavesTheCursorAndFailsNoJob(t *testing.T) {
	e := newEnv(t)
	e.set(t, "alert_email", ownerAddress)
	e.set(t, "paused", true)
	e.raise(t, "Job lead.score stopped", "")
	e.jobs.Register("alerts.email", func(ctx context.Context, _ json.RawMessage) error {
		_, err := e.runner.EmailAlerts(ctx, publicURL)
		return err
	})
	if _, err := e.jobs.Enqueue(t.Context(), "alerts.email", nil); err != nil {
		t.Fatalf("enqueueing alerts.email: %v", err)
	}

	e.runQueue(t)

	if n, c := len(e.mail.Sent()), e.cursor(t); n != 0 || c != 0 {
		t.Errorf("%d messages went and the cursor is %d, want none and 0", n, c)
	}
	if got, want := e.ownerOutcomes(t), []string{"send.blocked paused"}; !slices.Equal(got, want) {
		t.Errorf("recorded %q, want %q", got, want)
	}
	stats, err := e.jobs.Stats(t.Context())
	if err != nil {
		t.Fatalf("reading job stats: %v", err)
	}
	if len(stats.RecentFailures) != 0 || stats.ByStatus["dead"] != 0 {
		t.Errorf("the refusal failed the job: %+v, want it done, so no dead-job alert follows", stats.RecentFailures)
	}
}

func TestSendOwnerAlertGoesThroughTheGuard(t *testing.T) {
	t.Run("sent", func(t *testing.T) {
		e := newEnv(t)
		second := e.newMailbox(t, "second@example.org")

		sent, err := e.runner.SendOwnerAlert(t.Context(), ownerAddress, "Subject", "Body")
		if err != nil || !sent {
			t.Fatalf("SendOwnerAlert = %v, %v, want sent", sent, err)
		}

		got := e.mail.Sent()
		if len(got) != 1 || got[0].From != e.mail.Config.Address || !slices.Equal(got[0].To, []string{ownerAddress}) {
			t.Fatalf("the server received %+v, want one message from the first mailbox, not %d", got, second)
		}
		if got, want := e.ownerOutcomes(t), []string{"alert.emailed ", "send.succeeded "}; !slices.Equal(got, want) {
			t.Errorf("recorded %q, want %q", got, want)
		}
		var ledgerRows int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM send_ledger`).Scan(&ledgerRows); err != nil || ledgerRows != 0 {
			t.Errorf("the ledger has %d rows (%v), want none: an alert reaches no lead", ledgerRows, err)
		}
	})
	t.Run("refused to a lead", func(t *testing.T) {
		e := newEnv(t)
		e.lead(t, "smile")

		sent, err := e.runner.SendOwnerAlert(t.Context(), addressOf("smile"), "Subject", "Body")
		if err != nil || sent {
			t.Errorf("SendOwnerAlert to a lead's address = %v, %v, want not sent and no error", sent, err)
		}

		if n := len(e.mail.Sent()); n != 0 {
			t.Errorf("the server received %d messages, want 0", n)
		}
		if got, want := e.ownerOutcomes(t), []string{"send.blocked preflight_to_lead"}; !slices.Equal(got, want) {
			t.Errorf("recorded %q, want %q", got, want)
		}
	})
}

func TestAnAlertEmailThatFailsIsRecordedAndTheCursorStays(t *testing.T) {
	tests := []struct {
		name  string
		fault func(*emailtest.Servers)
		want  string // the last step recorded
	}{
		{"not sent", (*emailtest.Servers).RejectRecipient, "send.failed"},
		{"outcome unknown", (*emailtest.Servers).DropAfterData, "alert.emailed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.set(t, "alert_email", ownerAddress)
			e.raise(t, "Job lead.score stopped", "")
			tt.fault(e.mail)

			if _, err := e.runner.EmailAlerts(t.Context(), publicURL); err == nil {
				t.Error("EmailAlerts succeeded, want the failure returned")
			}

			got := e.ownerOutcomes(t)
			if len(got) == 0 || !strings.HasPrefix(got[len(got)-1], tt.want) {
				t.Errorf("recorded %q, want it to end with %s", got, tt.want)
			}
			if c := e.cursor(t); c != 0 {
				t.Errorf("the cursor is %d, want 0: the alert waits for the next email", c)
			}
		})
	}
}
