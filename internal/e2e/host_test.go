package e2e

import (
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// A paused agent keeps running: it reads a reply and an opt-out, shares the
// opt-out, and sends nothing until it is resumed (architecture-web §6.3).
func TestPausedAgentStillReadsRepliesAndOptOuts(t *testing.T) {
	t.Parallel()
	bs := dentists(601, 2)
	keen, gone := bs[0], bs[1]
	h := newHarness(t, bs...)
	h.findAndDraft(5)
	if n := h.approveAll(); n != 2 {
		t.Fatalf("%d approval items were pending, want 2", n)
	}
	sent := h.runUntilSent(2)

	h.check(h.host.Pause(h.ctx, h.id), "pausing the agent")
	h.mail.Deliver(replyTo(h, sentTo(t, sent, keen), keen, "Yes, this sounds useful. Could we talk next week?"))
	h.mail.Deliver(replyTo(h, sentTo(t, sent, gone), gone, "Please remove me from your list."))
	h.advance(tick)

	if stage := h.leadAt(keen.host).Stage; stage != leads.StagePositive {
		t.Errorf("the keen lead's stage while paused = %s, want positive", stage)
	}
	if stage := h.leadAt(gone.host).Stage; stage != leads.StageDoNotContact {
		t.Errorf("the opted-out lead's stage while paused = %s, want do_not_contact", stage)
	}
	res, err := h.cfg.Registry.Check(h.ctx, fleetclient.CheckRequest{To: gone.address()})
	if err != nil || res.Allowed || res.Reason != "suppressed" {
		t.Errorf("the shared list's answer for the opt-out = %+v, %v; want suppressed", res, err)
	}

	h.approveAll()
	h.advanceDays(2)
	if n := h.sentCount(); n != 2 {
		t.Errorf("the SMTP server received %d messages while paused, want the 2 sent before", n)
	}
	var blocked int
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM actions
		WHERE type = 'send.blocked' AND reason = 'paused'`).Scan(&blocked), "counting blocked sends")
	if blocked == 0 {
		t.Error("no send was refused for the pause")
	}

	h.check(h.host.Resume(h.ctx, h.id), "resuming the agent")
	if got := h.runUntilSent(3)[2].To; !slices.Equal(got, []string{keen.address()}) {
		t.Errorf("after the resume the agent wrote to %v, want the keen lead's answer to %s", got, keen.address())
	}
}

// sentTo returns the message in sent that went to b.
func sentTo(t *testing.T, sent []emailtest.RawMessage, b business) emailtest.RawMessage {
	t.Helper()
	for _, m := range sent {
		if slices.Contains(m.To, b.address()) {
			return m
		}
	}
	t.Fatalf("no message went to %s", b.address())
	return emailtest.RawMessage{}
}
