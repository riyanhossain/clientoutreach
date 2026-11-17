package email_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

// mailAt builds a plain message received at date; header holds the other
// header lines, one per line.
func mailAt(date time.Time, header, body string) string {
	return "Date: " + date.Format(time.RFC1123Z) + "\n" + header + "\n\n" + body
}

func fetch(t *testing.T, cfg email.Config, since time.Time) []channel.Inbound {
	t.Helper()
	got, err := email.New(cfg).Fetch(t.Context(), since)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	return got
}

// sameInbound compares messages field by field, with times compared as
// instants: IMAP returns a received time in the server's zone.
func sameInbound(got, want []channel.Inbound) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		g, w := got[i], want[i]
		if !g.ReceivedAt.Equal(w.ReceivedAt) {
			return false
		}
		g.ReceivedAt, w.ReceivedAt = time.Time{}, time.Time{}
		if fmt.Sprintf("%+v", g) != fmt.Sprintf("%+v", w) {
			return false
		}
	}
	return true
}

func ids(in []channel.Inbound) []string {
	out := make([]string, len(in))
	for i, m := range in {
		out[i] = m.ExternalID
	}
	return out
}

func TestFetchReturnsOnlyMailAddressedToAlias(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.Deliver(mailAt(t0, "From: Lead <lead@example.com>\nTo: outreach@example.com\nMessage-ID: <reply@example.com>\n"+
		"In-Reply-To: <outreach.first@example.com>\nReferences: <outreach.first@example.com>\nSubject: Re: Quick idea", "Sounds good."))
	srv.Deliver(mailAt(t0, "From: friend@example.com\nTo: owner@example.com\nMessage-ID: <private@example.com>\nSubject: Dinner", "Private."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	want := []channel.Inbound{{
		ExternalID: "reply@example.com",
		From:       "lead@example.com",
		To:         "outreach@example.com",
		Subject:    "Re: Quick idea",
		Body:       "Sounds good.",
		InReplyTo:  "outreach.first@example.com",
		References: []string{"outreach.first@example.com"},
		ReceivedAt: t0,
	}}
	if !sameInbound(got, want) {
		t.Errorf("Fetch = %+v\nwant     %+v", got, want)
	}
}

func TestFetchFindsTheAliasInToCcOrDeliveredTo(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.Deliver(mailAt(t0, "From: a@example.com\nTo: someone@example.com, Outreach <OUTREACH@example.com>\nMessage-ID: <to@example.com>", "To."))
	srv.Deliver(mailAt(t0, "From: b@example.com\nTo: someone@example.com\nCc: outreach@example.com\nMessage-ID: <cc@example.com>", "Cc."))
	srv.Deliver(mailAt(t0, "From: c@example.com\nTo: undisclosed-recipients:;\nDelivered-To: outreach@example.com\nMessage-ID: <delivered@example.com>", "Bcc."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if want := []string{"to@example.com", "cc@example.com", "delivered@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("Fetch returned %q, want %q", ids(got), want)
	}
}

func TestFetchIgnoresLookalikeAddresses(t *testing.T) {
	srv := emailtest.NewServers(t)
	// IMAP SEARCH matches substrings, so the server finds this one too.
	srv.Deliver(mailAt(t0, "From: a@example.com\nTo: teamoutreach@example.com\nMessage-ID: <lookalike@example.com>", "Not ours."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if len(got) != 0 {
		t.Errorf("Fetch returned %q, want nothing", ids(got))
	}
}

func TestFetchReturnsOnlyMailReceivedSince(t *testing.T) {
	srv := emailtest.NewServers(t)
	for _, at := range []time.Time{t0.Add(-24 * time.Hour), t0.Add(-time.Hour), t0, t0.Add(time.Hour)} {
		srv.Deliver(mailAt(at, "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <"+at.Format("150405-02")+"@example.com>", "Hi."))
	}

	got := fetch(t, srv.Config, t0)

	if want := []string{"100000-16@example.com", "110000-16@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("Fetch returned %q, want %q", ids(got), want)
	}
}

func TestFetchSentReturnsOwnerRepliesInBotThreadsWithoutBody(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	var asked [][]string
	cfg.IsBotThread = func(_ context.Context, messageIDs []string) bool {
		asked = append(asked, messageIDs)
		return slices.Contains(messageIDs, "outreach.first@example.com")
	}
	srv.DeliverToSent(mailAt(t0, "From: owner@example.com\nTo: lead@example.com\nMessage-ID: <owner-reply@example.com>\n"+
		"In-Reply-To: <lead-reply@example.com>\nReferences: <outreach.first@example.com> <lead-reply@example.com>\nSubject: Re: Quick idea",
		"Happy to talk tomorrow. Private owner text."))
	srv.DeliverToSent(mailAt(t0, "From: owner@example.com\nTo: friend@example.com\nMessage-ID: <owner-other@example.com>\n"+
		"In-Reply-To: <friend@example.com>\nSubject: Re: Dinner", "See you at eight."))

	got := fetch(t, cfg, t0.Add(-time.Hour))

	want := []channel.Inbound{{
		ExternalID: "owner-reply@example.com",
		From:       "owner@example.com",
		To:         "lead@example.com",
		Subject:    "Re: Quick idea",
		InReplyTo:  "lead-reply@example.com",
		References: []string{"outreach.first@example.com", "lead-reply@example.com"},
		ReceivedAt: t0,
		FromOwner:  true,
	}}
	if !sameInbound(got, want) {
		t.Errorf("Fetch = %+v\nwant     %+v", got, want)
	}
	wantAsked := [][]string{
		{"lead-reply@example.com", "outreach.first@example.com", "lead-reply@example.com"},
		{"friend@example.com"},
	}
	if fmt.Sprint(asked) != fmt.Sprint(wantAsked) {
		t.Errorf("IsBotThread asked about %q, want %q", asked, wantAsked)
	}
}

func TestFetchWithoutIsBotThreadReadsNoSentMail(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DeliverToSent(mailAt(t0, "From: owner@example.com\nTo: lead@example.com\nMessage-ID: <owner-reply@example.com>\n"+
		"In-Reply-To: <outreach.first@example.com>", "Owner text."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if len(got) != 0 {
		t.Errorf("Fetch returned %q, want nothing", ids(got))
	}
}

func TestFetchSkipsTheBotsOwnSends(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.IsBotThread = func(context.Context, []string) bool { return true }
	own := "From: Example Owner <outreach@example.com>\nTo: outreach@example.com\nMessage-ID: <outreach.second@example.com>\n" +
		"In-Reply-To: <outreach.first@example.com>"
	srv.Deliver(mailAt(t0, own, "Following up."))
	srv.DeliverToSent(mailAt(t0, own, "Following up."))

	got := fetch(t, cfg, t0.Add(-time.Hour))

	if len(got) != 0 {
		t.Errorf("Fetch returned %q, want nothing", ids(got))
	}
}

func TestFetchLeavesMailboxUnchanged(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.IsBotThread = func(context.Context, []string) bool { return true }
	srv.Deliver(mailAt(t0, "From: lead@example.com\nTo: outreach@example.com\nMessage-ID: <reply@example.com>", "Yes."))
	srv.Deliver(mailAt(t0, "From: friend@example.com\nTo: owner@example.com\nMessage-ID: <private@example.com>", "Private."))
	srv.DeliverToSent(mailAt(t0, "From: owner@example.com\nTo: lead@example.com\nMessage-ID: <owner-reply@example.com>\n"+
		"In-Reply-To: <reply@example.com>", "Owner text."))
	before := mailboxState(t, cfg)

	if got := fetch(t, cfg, t0.Add(-time.Hour)); len(got) != 2 {
		t.Fatalf("Fetch returned %q, want the reply and the owner's message", ids(got))
	}

	if after := mailboxState(t, cfg); after != before {
		t.Errorf("mailboxes changed:\nbefore %s\nafter  %s", before, after)
	}
}

// mailboxState lists every mailbox's message count and each message's UID
// and flags, reading read-only like the channel.
func mailboxState(t *testing.T, cfg email.Config) string {
	t.Helper()
	conn, err := tls.Dial("tcp", cfg.IMAPAddr, &tls.Config{RootCAs: cfg.RootCAs, ServerName: "127.0.0.1"})
	if err != nil {
		t.Fatalf("dial imap: %v", err)
	}
	c := imapclient.New(conn, nil)
	defer c.Close()
	if err := c.Login(cfg.Login, cfg.AppPassword).Wait(); err != nil {
		t.Fatalf("login: %v", err)
	}
	boxes, err := c.List("", "*", nil).Collect()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var b strings.Builder
	for _, box := range boxes {
		sel, err := c.Select(box.Mailbox, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			t.Fatalf("examine %s: %v", box.Mailbox, err)
		}
		fmt.Fprintf(&b, "%s(%d):", box.Mailbox, sel.NumMessages)
		all := imap.SeqSet{{Start: 1, Stop: 0}} // 1:*
		msgs, err := c.Fetch(all, &imap.FetchOptions{UID: true, Flags: true}).Collect()
		if err != nil {
			t.Fatalf("fetch flags in %s: %v", box.Mailbox, err)
		}
		for _, m := range msgs {
			fmt.Fprintf(&b, " %d%v", m.UID, m.Flags)
		}
		b.WriteString("; ")
	}
	return b.String()
}

func TestFetchFailsWhenLoginRejected(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RejectLogin()

	_, err := email.New(srv.Config).Fetch(t.Context(), t0)

	if !errors.Is(err, email.ErrAuth) {
		t.Errorf("err = %v, want it to wrap ErrAuth", err)
	}
}

func TestFetchFailsWhenServerUnreachable(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.IMAPAddr = closedAddr(t)

	_, err := email.New(cfg).Fetch(t.Context(), t0)

	if err == nil || errors.Is(err, email.ErrAuth) {
		t.Errorf("err = %v, want a connection error", err)
	}
}

func TestFetchMailboxReadsOnlyItsAddress(t *testing.T) {
	srv := emailtest.NewServers(t)
	mailboxes := []email.Config{
		srv.Config,
		// An alias of the first login: the two share one inbox.
		srv.AddMailbox("alias@example.com", srv.Config.Login, srv.Config.AppPassword),
		srv.AddMailbox("third@example.net", "third-login@example.net", "third-password"),
	}
	srv.DeliverTo("outreach@example.com", mailAt(t0, "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <one@example.com>", "To 1."))
	srv.DeliverTo("alias@example.com", mailAt(t0, "From: b@example.com\nTo: alias@example.com\nMessage-ID: <two@example.com>", "To 2."))
	// Also addressed to mailbox 2, but in the third login's inbox only.
	srv.DeliverTo("third@example.net", mailAt(t0, "From: c@example.com\nTo: alias@example.com, third@example.net\n"+
		"Message-ID: <three@example.com>", "To 2 and 3."))
	ch := email.New(withPool(t, srv.Config, mailboxes...))

	for id, want := range map[int64]string{1: "one@example.com", 2: "two@example.com", 3: "three@example.com"} {
		got, err := ch.FetchMailbox(t.Context(), id, t0.Add(-time.Hour))
		if err != nil {
			t.Fatalf("FetchMailbox(%d): %v", id, err)
		}
		if len(got) != 1 || got[0].ExternalID != want || got[0].MailboxID != id {
			t.Errorf("FetchMailbox(%d) = %+v, want only %s marked mailbox %d", id, got, want, id)
		}
	}
}
