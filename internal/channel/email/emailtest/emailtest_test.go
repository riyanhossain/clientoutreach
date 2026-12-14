package emailtest_test

import (
	"crypto/tls"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

func send(t *testing.T, srv *emailtest.Servers) error {
	t.Helper()
	_, err := email.New(srv.Config).Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."})
	return err
}

// A test that ends straight after NewServers stops the servers while they
// are still starting; under -race, that once caught the IMAP server's
// shutdown racing its start.
func TestServersStartAndStopImmediately(t *testing.T) {
	for i := range 50 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			emailtest.NewServers(t)
		})
	}
}

func TestRejectRecipientAppliesToTheNextSendOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RejectRecipient()

	first, second := send(t, srv), send(t, srv)

	if first == nil || second != nil {
		t.Errorf("sends returned %v, then %v; want a refusal, then success", first, second)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want 1", n)
	}
}

func TestDropAfterDataAppliesToTheNextSendOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DropAfterData()

	first, second := send(t, srv), send(t, srv)

	if first == nil || second != nil {
		t.Errorf("sends returned %v, then %v; want a dropped connection, then success", first, second)
	}
	if n := len(srv.Sent()); n != 2 {
		t.Errorf("server received %d messages, want 2: the dropped one arrived too", n)
	}
}

func TestFakeServerHoldsThreeMailboxes(t *testing.T) {
	srv := emailtest.NewServers(t)
	mailboxes := []email.Config{
		srv.Config,
		srv.AddMailbox("second@example.org", "second-login@example.org", "second-password"),
		srv.AddMailbox("third@example.net", "third-login@example.net", "third-password"),
	}
	at := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	for i, m := range mailboxes {
		srv.DeliverTo(m.Address, "Date: "+at.Format(time.RFC1123Z)+"\nFrom: lead@example.com\n"+
			// Addressed to all three, so only the separate inboxes keep each mailbox to its own copy.
			"To: outreach@example.com, second@example.org, third@example.net\n"+
			"Message-ID: <reply-"+strconv.Itoa(i)+"@example.com>\n\nHello.")
	}

	for i, m := range mailboxes {
		ch := email.New(m)
		if _, err := ch.Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."}); err != nil {
			t.Errorf("mailbox %d: Send: %v", i, err)
		}
		got, err := ch.Fetch(t.Context(), at.Add(-time.Hour))
		if err != nil || len(got) != 1 || got[0].ExternalID != "reply-"+strconv.Itoa(i)+"@example.com" {
			t.Errorf("mailbox %d: Fetch = %+v, %v; want only reply-%d@example.com", i, got, err, i)
		}
	}
	var senders [][2]string
	for _, m := range srv.Sent() {
		senders = append(senders, [2]string{m.Login, m.From})
	}
	want := [][2]string{{mailboxes[0].Login, mailboxes[0].Address}, {mailboxes[1].Login, mailboxes[1].Address},
		{mailboxes[2].Login, mailboxes[2].Address}}
	if !slices.Equal(senders, want) {
		t.Errorf("sent as (login, envelope sender) %q, want %q", senders, want)
	}
}

func TestFakeServerRefusesAnotherMailboxsPassword(t *testing.T) {
	srv := emailtest.NewServers(t)
	second := srv.AddMailbox("second@example.org", "second-login@example.org", "second-password")
	second.AppPassword = srv.Config.AppPassword
	ch := email.New(second)

	_, sendErr := ch.Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."})
	_, fetchErr := ch.Fetch(t.Context(), time.Time{})

	if !errors.Is(sendErr, email.ErrAuth) || !errors.Is(fetchErr, email.ErrAuth) {
		t.Errorf("Send err = %v, Fetch err = %v; want both to wrap ErrAuth", sendErr, fetchErr)
	}
}

func TestFakeServerSendsOnlyAsTheLoginsOwnAddresses(t *testing.T) {
	srv := emailtest.NewServers(t)
	second := srv.AddMailbox("second@example.org", "second-login@example.org", "second-password")
	second.Address = srv.Config.Address

	_, err := email.New(second).Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."})

	if !errors.Is(err, channel.ErrNotSent) || len(srv.Sent()) != 0 {
		t.Errorf("Send as another login's address: err = %v, %d sent; want a refusal, nothing sent", err, len(srv.Sent()))
	}
}

func TestFakeServerGivesALoginSeveralAddresses(t *testing.T) {
	srv := emailtest.NewServers(t)
	alias := srv.AddMailbox("alias@example.com", srv.Config.Login, srv.Config.AppPassword)

	_, err := email.New(alias).Send(t.Context(), channel.Outbound{To: "lead@example.com", Subject: "Hi", Body: "Hello."})

	if sent := srv.Sent(); err != nil || len(sent) != 1 || sent[0].From != "alias@example.com" || sent[0].Login != srv.Config.Login {
		t.Errorf("Send from an alias of the first login: err = %v, sent %+v; want one message from alias@example.com", err, sent)
	}
}

// appendTo signs in to srv's IMAP server as its first mailbox and appends a
// message to folder.
func appendTo(t *testing.T, srv *emailtest.Servers, folder string) error {
	t.Helper()
	conn, err := tls.Dial("tcp", srv.Config.IMAPAddr, &tls.Config{RootCAs: srv.Config.RootCAs})
	if err != nil {
		t.Fatalf("imap connect: %v", err)
	}
	cl := imapclient.New(conn, nil)
	t.Cleanup(func() { _ = cl.Close() })
	if err := cl.Login(srv.Config.Login, srv.Config.AppPassword).Wait(); err != nil {
		t.Fatalf("imap login: %v", err)
	}
	msg := []byte("From: outreach@example.com\r\nTo: lead@example.com\r\nSubject: Hi\r\n\r\nHello.\r\n")
	cmd := cl.Append(folder, int64(len(msg)), nil)
	if _, err := cmd.Write(msg); err != nil {
		t.Fatalf("imap append write: %v", err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatalf("imap append close: %v", err)
	}
	_, err = cmd.Wait()
	return err
}

func TestTheFakeRefusesAnAppendOutsideSent(t *testing.T) {
	srv := emailtest.NewServers(t)

	for _, folder := range []string{"INBOX", "[Gmail]/Spam"} {
		if err := appendTo(t, srv, folder); err == nil {
			t.Errorf("APPEND to %s succeeded, want a refusal", folder)
		}
	}
	if err := appendTo(t, srv, "[Gmail]/Sent Mail"); err != nil {
		t.Errorf("APPEND to the sent folder: %v, want it accepted", err)
	}
	if got := srv.SentFolder(srv.Config.Address); len(got) != 1 {
		t.Errorf("Sent folder holds %d messages, want only the one appended there", len(got))
	}
}

func TestRefuseAppendAppliesToTheNextAppendOnly(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RefuseAppend()

	first, second := appendTo(t, srv, "[Gmail]/Sent Mail"), appendTo(t, srv, "[Gmail]/Sent Mail")

	if first == nil || second != nil {
		t.Errorf("appends returned %v, then %v; want a refusal, then success", first, second)
	}
}
