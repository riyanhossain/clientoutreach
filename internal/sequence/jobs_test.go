package sequence_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// ownServerMailbox adds address to the pool as a mailbox on the owner's own
// mail server and returns its id.
func (e *env) ownServerMailbox(t *testing.T, address string) int64 {
	t.Helper()
	id := e.newMailbox(t, address)
	e.exec(t, `UPDATE mailboxes SET way = 'own_server' WHERE id = ?`, id)
	return id
}

// sendRunAt returns when each queued message.send job runs, by message id.
func (e *env) sendRunAt(t *testing.T) map[int64]time.Time {
	t.Helper()
	runAt := map[int64]time.Time{}
	for _, id := range e.queuedSends(t) {
		var ms int64
		err := e.db.QueryRowContext(t.Context(), `SELECT run_at FROM jobs WHERE kind = 'message.send'
			AND json_extract(payload_json, '$.message_id') = ?`, id).Scan(&ms)
		if err != nil {
			t.Fatalf("reading the run time of message %d's send: %v", id, err)
		}
		runAt[id] = store.FromMs(ms)
	}
	return runAt
}

func TestTheTickTakesRepliesThenFollowUpsThenFirstContacts(t *testing.T) {
	e := newEnv(t)
	second, third := e.newMailbox(t, "second@example.org"), e.newMailbox(t, "third@example.org")
	first := e.approvedSequence(t, "alpha").steps[0]
	followed := e.approvedSequence(t, "beta")
	e.onMailbox(t, second, followed.steps...)
	e.markSent(t, followed.steps[0], t0.Add(-5*24*time.Hour))
	followUp := followed.steps[1]
	olderReply := e.approvedReply(t, e.lead(t, "gamma"), "gamma", "<in-1@example.com>")
	e.onMailbox(t, third, olderReply)
	newerReply := e.approvedReply(t, e.lead(t, "delta"), "delta", "<in-2@example.com>")
	e.schedule(t, first, t0.Add(-3*time.Hour)) // all but the follow-up on mailbox 1
	e.schedule(t, followUp, t0.Add(-2*time.Hour))
	e.schedule(t, olderReply, t0.Add(-time.Hour))
	e.schedule(t, newerReply, t0.Add(-30*time.Minute))

	e.tick(t)

	// Mailbox 1's newer reply goes before its older first contact.
	if got, want := e.queuedSends(t), []int64{olderReply, newerReply, followUp}; !slices.Equal(got, want) {
		t.Errorf("enqueued sends for %v, want %v: replies oldest first, then the follow-up", got, want)
	}
	if m := e.message(t, first); m.ScheduledAt.Before(e.clock.Now()) {
		t.Errorf("the first contact is scheduled at %v, want re-slotted no earlier than now", m.ScheduledAt)
	}
}

func TestOwnServerSendJobsOfOneTickRunThirtySecondsApart(t *testing.T) {
	e := newEnv(t)
	var own, other []int64
	for i, name := range []string{"alpha", "beta", "gamma"} {
		id := e.approvedSequence(t, name).steps[0]
		e.onMailbox(t, e.ownServerMailbox(t, name+"@send.example.net"), id)
		e.schedule(t, id, t0.Add(-time.Duration(i+1)*time.Minute))
		own = append(own, id)
	}
	other = append(other, e.approvedSequence(t, "delta").steps[0]) // on mailbox 1, another provider's
	e.schedule(t, other[0], t0.Add(-time.Hour))

	e.tick(t)

	runAt := e.sendRunAt(t)
	// Oldest first: gamma, beta, alpha.
	for i, id := range []int64{own[2], own[1], own[0]} {
		if want := t0.Add(time.Duration(i) * 30 * time.Second); !runAt[id].Equal(want) {
			t.Errorf("own_server message %d's send runs at %v, want %v", id, runAt[id], want)
		}
	}
	if !runAt[other[0]].Equal(t0) {
		t.Errorf("the other mailbox's send runs at %v, want now (%v): only the own server is spaced", runAt[other[0]], t0)
	}
}

func TestAConfirmedMessageLeftSendingIsMarkedSent(t *testing.T) {
	e := newEnv(t)
	confirmed, unknown := e.approvedSequence(t, "alpha"), e.approvedSequence(t, "beta")
	for _, s := range []sequenceIDs{confirmed, unknown} {
		e.schedule(t, s.steps[0], t0)
	}
	// Both sends began, and alpha's server confirmed it; then the write that
	// marks the message sent failed, and both were left sending.
	begin := func(s sequenceIDs, name string) int64 {
		t.Helper()
		id, err := e.guard.Begin(t.Context(), safety.Send{Channel: "email", Action: "first_contact", LeadID: s.leadID,
			MessageID: s.steps[0], MailboxID: 1, To: addressOf(name)})
		if err != nil {
			t.Fatalf("Begin(%s): %v", name, err)
		}
		e.exec(t, `UPDATE messages SET status = 'sending' WHERE id = ?`, s.steps[0])
		return id
	}
	ledgerID := begin(confirmed, "alpha")
	if err := e.guard.Confirm(t.Context(), ledgerID, "<sent-1@example.com>"); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	e.clock.Advance(90 * time.Second)
	begin(unknown, "beta")
	e.clock.Advance(5 * time.Minute)

	e.tick(t)

	m := e.message(t, confirmed.steps[0])
	if m.Status != message.StatusSent || !m.SentAt.Equal(t0) || m.ExternalID != "<sent-1@example.com>" {
		t.Errorf("the confirmed message is %s, sent at %v as %q; want sent at %v as <sent-1@example.com>",
			m.Status, m.SentAt, m.ExternalID, t0)
	}
	if stage := e.leadStage(t, confirmed.leadID); stage != leads.StageContacted {
		t.Errorf("the lead is %s, want contacted", stage)
	}
	if next := e.message(t, confirmed.steps[1]); next.Status != message.StatusScheduled {
		t.Errorf("step 2 is %s, want scheduled from the send", next.Status)
	}
	if m := e.message(t, unknown.steps[0]); m.Status != message.StatusSending {
		t.Errorf("the unconfirmed message is %s, want still sending: its outcome is the owner's to resolve", m.Status)
	}
}
