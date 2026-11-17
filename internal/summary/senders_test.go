package summary_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// addMailbox puts address in the pool by way and returns its id.
func (e *env) addMailbox(t *testing.T, way, address string) int64 {
	t.Helper()
	id, err := e.pool.Add(t.Context(), pool.Mailbox{Way: way, Address: address, Login: address,
		IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"})
	if err != nil {
		t.Fatalf("adding %s: %v", address, err)
	}
	return id
}

func TestSummarySendersCountsMailboxes(t *testing.T) {
	e := newEnv(t)
	e.set(t, "mail_server", settings.MailServer{Host: "mail.example.com", IPv4: "203.0.113.10"})
	e.addMailbox(t, "gmail", "new@example.com") // no send yet: at the foot of its ramp
	warm := e.addMailbox(t, "other", "warm@example.com")
	e.exec(t, `UPDATE mailboxes SET ramp_started_at = ? WHERE id = ?`, store.Ms(t0.AddDate(0, 0, -30)), warm)
	paused := e.addMailbox(t, "other", "paused@example.com")
	if err := e.pool.Pause(t.Context(), paused, "bounces"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	removed := e.addMailbox(t, "other", "removed@example.com")
	if err := e.pool.Remove(t.Context(), removed); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	e.addMailbox(t, "own_server", "server@example.net") // its domain has no preflight yet

	got := e.now(t).Senders

	if got.Healthy != 1 || got.Ramping != 1 || got.Paused != 1 {
		t.Errorf("Senders = %+v, want 1 healthy, 1 ramping, 1 paused", got)
	}
}

func TestSummaryNeedsYouCountsSpotChecks(t *testing.T) {
	e := newEnv(t)
	l := e.lead(t, "Example Dental", "example.com", "contacted", yesterday)
	for _, status := range []string{"pending", "pending", "approved"} {
		e.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
			VALUES ('spot_check', ?, 0, ?, '', ?)`, l, status, store.Ms(yesterday))
	}
	e.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, snoozed_until, created_at)
		VALUES ('spot_check', ?, 0, 'snoozed', '', ?, ?)`, l, store.Ms(t0.Add(-time.Minute)), store.Ms(yesterday))

	if got := e.now(t).NeedsYou.SpotChecks; got != 3 {
		t.Errorf("NeedsYou.SpotChecks = %d, want 3: two pending and one whose snooze is over", got)
	}
}

func TestSummarySetupCountsAPoolMailboxWithItsPassword(t *testing.T) {
	e := newEnv(t)
	e.addMailbox(t, "other", "first@example.com")
	if got := e.now(t).Setup.Sender; got {
		t.Error("Setup.Sender = true for a mailbox without a kept password")
	}

	e.addMailbox(t, "other", "second@example.com")
	if err := e.store.Set(secrets.Name("mailbox:second@example.com"), "example"); err != nil {
		t.Fatalf("setting the password: %v", err)
	}

	if got := e.now(t).Setup.Sender; !got {
		t.Error("Setup.Sender = false, want true once a mailbox in the pool keeps its password")
	}
}
