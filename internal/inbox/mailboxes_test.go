package inbox_test

import (
	"net"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// salesAddress is the second mailbox the pool tests add.
const salesAddress = "sales@example.com"

// replyAt delivers to the mailbox at address a reply from the lead s to the
// bot's first message to name, with Message-ID id.
func (e *env) replyAt(address string, s seeded, name, id, body string) {
	e.deliverTo(address, "From: "+s.address+"\nTo: "+address+"\nMessage-ID: <"+id+">\nIn-Reply-To: <"+firstID(name)+
		">\nSubject: Re: Quick idea", body)
}

// refusal is a delivery report from a receiving server that turned the bot's
// first message to name away as spam, naming the sender's address ip.
func refusal(name, ip string) (header, body string) {
	header = "From: MAILER-DAEMON@mx.example.net (Mail Delivery System)\nTo: outreach@example.com\n" +
		"Message-ID: <refusal." + name + "@mx.example.net>\nSubject: Undelivered Mail Returned to Sender\n" +
		"Auto-Submitted: auto-replied\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=\"report\""
	body = "--report\nContent-Type: text/plain\n\nYour message was refused.\n" +
		"--report\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mx.example.net\n\n" +
		"Final-Recipient: rfc822; " + emailOf(name) + "\nAction: failed\nStatus: 5.7.1\n" +
		"Diagnostic-Code: smtp; 550 5.7.1 Client host [" + ip + "] blocked as likely unsolicited mail\n" +
		"--report\nContent-Type: text/rfc822-headers\n\nMessage-ID: <" + firstID(name) + ">\n" +
		"From: Example Owner <outreach@example.com>\nTo: " + emailOf(name) + "\nSubject: Quick idea\n--report--"
	return header, body
}

func (e *env) mailbox(t *testing.T, id int64) pool.Mailbox {
	t.Helper()
	m, err := e.pool.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("reading mailbox %d: %v", id, err)
	}
	return m
}

func TestRepliesReadFromEveryMailbox(t *testing.T) {
	e := newEnv(t)
	sales := e.addMailbox(t, salesAddress)
	first := e.contacted(t, "acme")
	second := e.contactedFrom(t, sales, "globex", "https://globex.example.com", emailOf("globex"))
	e.replyFrom(first.address, "acme", "reply.acme@example.net", "Tell me more.")
	e.replyAt(salesAddress, second, "globex", "reply.globex@example.net", "Sounds interesting.")

	e.refresh(t)

	for _, want := range []struct {
		id      string
		lead    int64
		mailbox int64
	}{{"reply.acme@example.net", first.lead, 1}, {"reply.globex@example.net", second.lead, sales}} {
		got := e.stored(t, want.id)
		if got.LeadID != want.lead || got.MailboxID != want.mailbox {
			t.Errorf("reply %s: lead %d, mailbox %d; want lead %d, mailbox %d", want.id, got.LeadID, got.MailboxID,
				want.lead, want.mailbox)
		}
	}
}

func TestOneMailboxFailingToConnectDoesNotStopTheOthers(t *testing.T) {
	e := newEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	broken, err := e.pool.Add(t.Context(), pool.Mailbox{Way: "other", Address: "broken@example.com",
		Login: "broken@example.com", IMAPAddr: closed, SMTPAddr: closed})
	if err != nil {
		t.Fatalf("adding the broken mailbox: %v", err)
	}
	if err := e.secrets.Set(secrets.Name("mailbox:broken@example.com"), "emailtest-password"); err != nil {
		t.Fatalf("keeping a password: %v", err)
	}
	sales := e.addMailbox(t, salesAddress)
	s := e.contactedFrom(t, sales, "globex", "https://globex.example.com", emailOf("globex"))
	e.replyAt(salesAddress, s, "globex", "reply.globex@example.net", "Sounds interesting.")

	if err := e.inbox.Refresh(t.Context()); err == nil {
		t.Error("Refresh succeeded with a mailbox that cannot be reached, want its error")
	}

	e.stored(t, "reply.globex@example.net")
	if got := e.mailbox(t, sales).InboxCursorAt; !got.Equal(t0) {
		t.Errorf("mailbox %d cursor = %v, want %v", sales, got, t0)
	}
	if got := e.mailbox(t, broken).InboxCursorAt; !got.IsZero() {
		t.Errorf("unreachable mailbox's cursor = %v, want unset", got)
	}
}

func TestEachMailboxOwnCursor(t *testing.T) {
	e := newEnv(t)
	sales := e.addMailbox(t, salesAddress)
	first := e.contacted(t, "acme")
	second := e.contactedFrom(t, sales, "globex", "https://globex.example.com", emailOf("globex"))
	if err := e.pool.SetInboxCursor(t.Context(), 1, t0); err != nil {
		t.Fatalf("setting mailbox 1's cursor: %v", err)
	}
	e.clock.Advance(-3 * 24 * time.Hour)
	e.replyFrom(first.address, "acme", "old.acme@example.net", "Before mailbox 1's cursor.")
	e.replyAt(salesAddress, second, "globex", "old.globex@example.net", "Inside mailbox 2's first week.")
	e.clock.Advance(3 * 24 * time.Hour)

	e.refresh(t)

	if _, ok, _ := e.messages.FindByExternalID(t.Context(), "old.acme@example.net"); ok {
		t.Error("mailbox 1 read a message from before its cursor less one day")
	}
	e.stored(t, "old.globex@example.net")
	if got := e.mailbox(t, 1).InboxCursorAt; !got.Equal(t0) {
		t.Errorf("mailbox 1 cursor = %v, want %v (unchanged)", got, t0)
	}
	if got, want := e.mailbox(t, sales).InboxCursorAt, t0.Add(-3*24*time.Hour); !got.Equal(want) {
		t.Errorf("mailbox %d cursor = %v, want %v", sales, got, want)
	}
}

func TestRefreshMailboxReadsOnlyThatMailbox(t *testing.T) {
	e := newEnv(t)
	sales := e.addMailbox(t, salesAddress)
	first := e.contacted(t, "acme")
	second := e.contactedFrom(t, sales, "globex", "https://globex.example.com", emailOf("globex"))
	e.replyFrom(first.address, "acme", "reply.acme@example.net", "Tell me more.")
	e.replyAt(salesAddress, second, "globex", "reply.globex@example.net", "Sounds interesting.")

	if err := e.inbox.RefreshMailbox(t.Context(), sales); err != nil {
		t.Fatalf("RefreshMailbox: %v", err)
	}

	e.stored(t, "reply.globex@example.net")
	if _, ok, _ := e.messages.FindByExternalID(t.Context(), "reply.acme@example.net"); ok {
		t.Error("RefreshMailbox read another mailbox")
	}
	if got := e.mailbox(t, 1).InboxCursorAt; !got.IsZero() {
		t.Errorf("mailbox 1 cursor = %v, want unset", got)
	}
}

func TestBounceCountsAgainstSender(t *testing.T) {
	e := newEnv(t)
	sales := e.addMailbox(t, salesAddress)
	s := e.contactedFrom(t, sales, "acme", "https://acme.example.com", emailOf("acme"))
	// The report reaches mailbox 1, so only the sent message can name the
	// mailbox it counts against.
	e.deliver("From: MAILER-DAEMON@mail.example.net\nTo: outreach@example.com\nMessage-ID: <bounce@mail.example.net>\n"+
		"In-Reply-To: <"+firstID("acme")+">\nSubject: Delivery Status Notification (Failure)", "Address not found.")

	e.refresh(t)
	e.clock.Advance(time.Hour)
	e.refresh(t) // the overlap reads the report again

	if status, reason := e.enrollment(t, s.enrollment); status != "stopped" || reason != "bounced" {
		t.Errorf("enrolment = %s (%s), want stopped (bounced)", status, reason)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM mailbox_events WHERE kind = 'bounce' AND mailbox_id = ? AND message_id = ?`,
		sales, s.step1); n != 1 {
		t.Errorf("%d bounces recorded against mailbox %d for message %d, want 1", n, sales, s.step1)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM mailbox_events`); n != 1 {
		t.Errorf("%d mailbox events, want 1", n)
	}
}

func TestBounceOfUnstampedMessageCountsAgainstArrivalMailbox(t *testing.T) {
	e := newEnv(t)
	sales := e.addMailbox(t, salesAddress)
	s := e.contactedFrom(t, 0, "acme", "https://acme.example.com", emailOf("acme"))
	e.deliverTo(salesAddress, "From: MAILER-DAEMON@mail.example.net\nTo: "+salesAddress+
		"\nMessage-ID: <bounce@mail.example.net>\nIn-Reply-To: <"+firstID("acme")+
		">\nSubject: Delivery Status Notification (Failure)", "Address not found.")

	e.refresh(t)

	if n := e.count(t, `SELECT COUNT(*) FROM mailbox_events WHERE kind = 'bounce' AND mailbox_id = ? AND message_id = ?`,
		sales, s.step1); n != 1 {
		t.Errorf("%d bounces recorded against mailbox %d, want 1", n, sales)
	}
}

func TestRefusalNamingServerIsMarked(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ip          string
		namesServer bool
	}{
		{"names the server", "198.51.100.7", true},
		{"names another address", "192.0.2.25", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			srv := settings.MailServer{Host: "mail.example.com", IPv4: "198.51.100.7"}
			err := e.settings.Set(t.Context(), "mail_server", srv)
			if err != nil {
				t.Fatalf("setting the mail server: %v", err)
			}
			s := e.contacted(t, "acme")
			e.deliver(refusal("acme", tc.ip))

			e.refresh(t)

			var kind string
			var namesServer bool
			err = e.db.QueryRowContext(t.Context(), `SELECT kind, names_server FROM mailbox_events
				WHERE mailbox_id = 1 AND message_id = ?`, s.step1).Scan(&kind, &namesServer)
			if err != nil {
				t.Fatalf("reading the mailbox event: %v", err)
			}
			if kind != "refusal" || namesServer != tc.namesServer {
				t.Errorf("event = %s, names_server %v; want refusal, names_server %v", kind, namesServer, tc.namesServer)
			}
			if got := e.mailbox(t, 1); got.Status != "paused" {
				t.Errorf("mailbox 1 status = %s, want paused", got.Status)
			}
		})
	}
}

func TestStopPauseReturnsReviewAll(t *testing.T) {
	e := newEnv(t)
	names := []string{"acme", "globex", "initech", "umbrella", "hooli"}
	var replies []int64
	for _, name := range names {
		_, reply := e.received(t, name, "Please unsubscribe me.")
		replies = append(replies, reply.ID)
	}
	if _, err := e.db.ExecContext(t.Context(), `UPDATE campaigns SET trust = 'trusted'`); err != nil {
		t.Fatalf("trusting campaigns: %v", err)
	}

	for _, id := range replies[:4] {
		if err := e.classify(t, id); err != nil {
			t.Fatalf("classifying reply %d: %v", id, err)
		}
	}
	if n := e.count(t, `SELECT COUNT(*) FROM campaigns WHERE trust = 'trusted'`); n != len(names) {
		t.Fatalf("%d campaigns trusted after four stop requests, want %d", n, len(names))
	}
	if err := e.classify(t, replies[4]); err != nil {
		t.Fatalf("classifying the fifth reply: %v", err)
	}

	if got := e.mailbox(t, 1); got.Status != "paused" || got.PauseReason != "stop_requests" {
		t.Errorf("mailbox 1 = %s (%s), want paused (stop_requests)", got.Status, got.PauseReason)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM mailbox_events WHERE kind = 'stop' AND mailbox_id = 1`); n != 5 {
		t.Errorf("%d stop requests recorded, want 5", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM campaigns WHERE trust = 'review_all'`); n != len(names) {
		t.Errorf("%d campaigns back to review all, want %d", n, len(names))
	}
}

func TestReplyDraftUsesArrivalMailbox(t *testing.T) {
	e := newEnv(t, classReply("interested"), draftReply(callDraft))
	sales := e.addMailbox(t, salesAddress)
	s := e.contacted(t, "acme") // the sequence went out from mailbox 1
	e.replyAt(salesAddress, s, "acme", "reply.acme@example.net", "Yes, let's talk.")
	e.refresh(t)

	if err := e.classify(t, e.stored(t, "reply.acme@example.net").ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	drafts, _ := e.replyDrafts(t, s.lead)
	if len(drafts) != 1 {
		t.Fatalf("%d reply drafts, want 1", len(drafts))
	}
	if drafts[0].MailboxID != sales || drafts[0].From != salesAddress {
		t.Errorf("draft mailbox %d from %s, want mailbox %d from %s", drafts[0].MailboxID, drafts[0].From, sales,
			salesAddress)
	}
}
