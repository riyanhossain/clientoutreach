package inbox_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

func TestInboxRecordsSignals(t *testing.T) {
	b := &fakeBrowser{items: []channel.Inbound{
		{ExternalID: "urn:li:comment:1", From: alexHandle, Body: "Happy to talk about it.", InReplyTo: alexPostURN,
			ReceivedAt: t0.Add(-2 * time.Hour), Signal: "comment_reply"},
		{ExternalID: "urn:li:invitation:2", From: alexHandle, ReceivedAt: t0.Add(-time.Hour), Signal: "connection_accepted"},
		{ExternalID: "urn:li:comment:3", From: "in/someone-else", Body: "Not one of ours.",
			ReceivedAt: t0.Add(-30 * time.Minute), Signal: "comment_reply"},
		{From: alexHandle, Body: "No id to keep it once.", ReceivedAt: t0.Add(-45 * time.Minute), Signal: "comment_reply"},
	}}
	e, alex := browserEnv(t, b, &sharedList{})

	e.browserPoll(t)
	e.browserPoll(t)

	got := e.signalsOf(t, alex)
	if len(got) != 2 {
		t.Fatalf("%d signals for the lead, want 2: %+v", len(got), got)
	}
	reply, accepted := got[0], got[1]
	if reply.Kind != "comment_reply" || reply.Channel != "linkedin" || reply.ExternalID != "urn:li:comment:1" ||
		reply.Text != "Happy to talk about it." || !reply.At.Equal(t0.Add(-2*time.Hour)) {
		t.Errorf("first signal = %+v, want the comment reply", reply)
	}
	if accepted.Kind != "connection_accepted" || accepted.ExternalID != "urn:li:invitation:2" {
		t.Errorf("second signal = %+v, want the accepted request", accepted)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM signals`); n != 2 {
		t.Errorf("%d signals in all, want 2: an item with no id or from someone the bot doesn't know is skipped, "+
			"and a repeat records nothing", n)
	}
	if c := e.cursor(t, "linkedin"); !c.Equal(t0.Add(-30 * time.Minute)) {
		t.Errorf("cursor = %v, want the newest item's time %v", c, t0.Add(-30*time.Minute))
	}
	if want := []time.Time{{}, t0.Add(-30 * time.Minute)}; !slices.EqualFunc(b.since, want, time.Time.Equal) {
		t.Errorf("reads were from %v, want %v", b.since, want)
	}
}

func TestBrowserCursorStaysWhenAnItemFails(t *testing.T) {
	b := &fakeBrowser{items: []channel.Inbound{
		{ExternalID: "urn:li:comment:1", From: alexHandle, Body: "Happy to talk.", ReceivedAt: t0.Add(-2 * time.Hour),
			Signal: "comment_reply"},
		// No signal has this kind, so recording it fails.
		{ExternalID: "urn:li:activity:2", From: alexHandle, ReceivedAt: t0.Add(-time.Hour), Signal: "post"},
	}}
	e, _ := browserEnv(t, b, &sharedList{})

	if err := e.inbox.HandleBrowserPoll(t.Context(), nil); err == nil {
		t.Fatal("inbox.browser succeeded, want the failed item's error")
	}

	if c := e.cursor(t, "linkedin"); !c.IsZero() {
		t.Errorf("cursor = %v, want unset until every item is recorded", c)
	}
}

func TestBrowserPollSkipsADisabledChannel(t *testing.T) {
	b := &fakeBrowser{}
	e := newEnv(t)
	e.withBrowser(t, b, &sharedList{})

	e.browserPoll(t)

	if len(b.since) != 0 {
		t.Errorf("LinkedIn was read %d times while off, want none", len(b.since))
	}
}

func TestStopInACommentReplyIsHonoured(t *testing.T) {
	fl := &sharedList{}
	b := &fakeBrowser{items: []channel.Inbound{{ExternalID: "urn:li:comment:1", From: alexHandle,
		Body: "Please do not contact me.", InReplyTo: alexPostURN, ReceivedAt: t0.Add(-time.Hour), Signal: "comment_reply"}}}
	e, alex := browserEnv(t, b, fl)

	e.browserPoll(t)

	if got := e.signalsOf(t, alex); len(got) != 0 {
		t.Errorf("signals = %+v, want none: a stop is never a reason to connect", got)
	}
	if s := e.stage(t, alex); s != leads.StageDoNotContact {
		t.Errorf("lead stage = %q, want do_not_contact", s)
	}
	want := fleetclient.Suppression{Kind: "handle", Value: alexHandle, Reason: "stop"}
	if !slices.Contains(fl.suppressions, want) {
		t.Errorf("shared with the fleet: %+v, want %+v", fl.suppressions, want)
	}
}

// linkedInMessage is a message from Alex on LinkedIn.
func linkedInMessage(body string) channel.Inbound {
	return channel.Inbound{ExternalID: "urn:li:msg:1", From: alexHandle, Body: body, ReceivedAt: t0.Add(-time.Hour)}
}

func TestStopOnLinkedInSuppressesTheHandleForEveryBot(t *testing.T) {
	fl := &sharedList{}
	b := &fakeBrowser{items: []channel.Inbound{linkedInMessage("Please remove me from your list.")}}
	e, alex := browserEnv(t, b, fl)

	e.browserPoll(t)
	m := e.stored(t, "urn:li:msg:1")
	if err := e.classify(t, m.ID); err != nil {
		t.Fatalf("inbox.classify: %v", err)
	}

	if m.Channel != "linkedin" || m.Direction != message.DirectionIn || m.LeadID != alex || m.From != alexHandle ||
		m.Body != "Please remove me from your list." {
		t.Errorf("stored message = %+v, want Alex's, inbound on linkedin", m)
	}
	if got := e.stored(t, "urn:li:msg:1").Classification; got != "stop" {
		t.Errorf("class = %q, want stop", got)
	}
	if s := e.stage(t, alex); s != leads.StageDoNotContact {
		t.Errorf("lead stage = %q, want do_not_contact", s)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = 'handle' AND value = ?`, alexHandle); n != 1 {
		t.Errorf("%d local handle suppressions, want 1", n)
	}
	want := fleetclient.Suppression{Kind: "handle", Value: alexHandle, Reason: "stop"}
	if !slices.Contains(fl.suppressions, want) {
		t.Errorf("shared with the fleet: %+v, want %+v", fl.suppressions, want)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = ? AND channel = 'linkedin' AND lead_id = ?`,
		actionlog.ReplyReceived, alex); n != 1 {
		t.Errorf("%d reply.received actions on linkedin, want 1 for the fleet's claim", n)
	}
}

func TestAnswerableLinkedInMessageRecordsAMessageSignal(t *testing.T) {
	for _, class := range []string{"interested", "question", "not_now", "other"} {
		t.Run(class, func(t *testing.T) {
			b := &fakeBrowser{items: []channel.Inbound{linkedInMessage("Could you tell me more?")}}
			e, alex := browserEnv(t, b, &sharedList{}, classReply(class))

			e.browserPoll(t)
			if err := e.classify(t, e.stored(t, "urn:li:msg:1").ID); err != nil {
				t.Fatalf("inbox.classify: %v", err)
			}

			got := e.signalsOf(t, alex)
			if len(got) != 1 || got[0].Kind != "message" || got[0].ExternalID != "urn:li:msg:1" ||
				got[0].Text != "Could you tell me more?" {
				t.Errorf("signals = %+v, want one message signal for drafting to answer", got)
			}
			if drafts, _ := e.replyDrafts(t, alex); len(drafts) != 0 {
				t.Errorf("%d email reply drafts, want none", len(drafts))
			}
		})
	}
}

func TestOwnersOwnMessageMarksTheLeadHandled(t *testing.T) {
	b := &fakeBrowser{items: []channel.Inbound{
		{ExternalID: "urn:li:msg:bot", From: alexHandle, ReceivedAt: t0.Add(-2 * time.Hour), FromOwner: true},
		{ExternalID: "urn:li:msg:owner", From: alexHandle, ReceivedAt: t0.Add(-time.Hour), FromOwner: true},
	}}
	e, alex := browserEnv(t, b, &sharedList{})
	e.insert(t, message.Message{LeadID: alex, Channel: "linkedin", Direction: message.DirectionOut, Action: "message",
		To: alexHandle, Body: "Thanks for connecting.", Status: message.StatusSent, SentAt: t0.Add(-2 * time.Hour),
		ExternalID: "urn:li:msg:bot"})
	waiting := e.insert(t, message.Message{LeadID: alex, Channel: "linkedin", Direction: message.DirectionOut,
		Action: "message", To: alexHandle, Body: "A follow-up.", Status: message.StatusScheduled,
		ScheduledAt: t0.Add(time.Hour)})

	e.browserPoll(t)

	owner := e.stored(t, "urn:li:msg:owner")
	if owner.LeadID != alex || owner.Channel != "linkedin" || owner.Direction != message.DirectionOut ||
		owner.Status != message.StatusSent || owner.Classification != "owner" || owner.Body != "" {
		t.Errorf("owner's message = %+v, want recorded as the owner's, without text", owner)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE external_id = 'urn:li:msg:bot'`); n != 1 {
		t.Errorf("%d rows for the bot's own message, want 1: it is not the owner's", n)
	}
	m, err := e.messages.Get(t.Context(), waiting)
	if err != nil {
		t.Fatalf("reading the waiting message: %v", err)
	}
	if m.Status != message.StatusCancelled {
		t.Errorf("the bot's waiting message is %q, want cancelled: the owner has the lead", m.Status)
	}
}

func TestEmailSendsAndReadsUnchanged(t *testing.T) {
	b := &fakeBrowser{}
	e, _ := browserEnv(t, b, &sharedList{})
	s := e.contacted(t, "smile")
	e.replyFrom(s.address, "smile", "reply.smile@example.net", "Sounds good.")

	e.refresh(t)
	e.browserPoll(t)

	m := e.stored(t, "reply.smile@example.net")
	if m.Channel != "email" || m.MailboxID != 1 || m.LeadID != s.lead || m.Direction != message.DirectionIn {
		t.Errorf("reply = %+v, want the lead's email at mailbox 1", m)
	}
	if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "replied" {
		t.Errorf("enrolment is %s (%s), want stopped (replied)", status, reason)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE direction = 'in'`); n != 1 || len(b.since) != 1 {
		t.Errorf("%d inbound messages after reading LinkedIn %d times, want 1 after 1", n, len(b.since))
	}
}
