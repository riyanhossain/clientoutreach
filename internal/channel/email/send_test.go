package email_test

import (
	"errors"
	"io"
	"maps"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

func firstContact() channel.Outbound {
	return channel.Outbound{
		MessageID: 7,
		To:        "lead@example.com",
		Subject:   "Quick idea for Café Example",
		Body:      "Hello,\n\nYour site loads slowly on phones.\n\nThanks",
	}
}

// onlySent parses the one message the fake SMTP server received.
func onlySent(t *testing.T, srv *emailtest.Servers) (emailtest.RawMessage, *mail.Message) {
	t.Helper()
	sent := srv.Sent()
	if len(sent) != 1 {
		t.Fatalf("server received %d messages, want 1", len(sent))
	}
	m, err := mail.ReadMessage(strings.NewReader(sent[0].Data))
	if err != nil {
		t.Fatalf("parse sent message: %v", err)
	}
	return sent[0], m
}

// assertFrom checks that m's From line decodes to the one address addr with
// the display name name.
func assertFrom(t *testing.T, m *mail.Message, name, addr string) {
	t.Helper()
	from, err := m.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != name || from[0].Address != addr {
		t.Errorf("From = %q (%v), want %q <%s>", m.Header.Get("From"), err, name, addr)
	}
}

func TestSendProducesExpectedHeadersAndPlainText(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.Clock = clock.NewFake(t0)
	o := firstContact()
	o.Body = "Hello Café Example,\n\n" + strings.Repeat("A long sentence that keeps on going. ", 40) + "\n\nThanks"

	id, err := email.New(cfg).Send(t.Context(), o)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	raw, m := onlySent(t, srv)
	if raw.From != cfg.Address || !slices.Equal(raw.To, []string{"lead@example.com"}) {
		t.Errorf("envelope = %q -> %q, want %q -> [lead@example.com]", raw.From, raw.To, cfg.Address)
	}
	assertFrom(t, m, "Example Owner", cfg.Address)
	if got := m.Header.Get("To"); got != "lead@example.com" {
		t.Errorf("To = %q, want lead@example.com", got)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subject != o.Subject {
		t.Errorf("Subject decodes to %q (%v), want %q", subject, err, o.Subject)
	}
	if date, err := m.Header.Date(); err != nil || !date.Equal(t0) {
		t.Errorf("Date = %q (%v), want %v", m.Header.Get("Date"), err, t0)
	}
	if got := m.Header.Get("Message-Id"); got != "<"+id+">" || !strings.HasSuffix(id, "@example.com") {
		t.Errorf("Message-ID = %q, returned id = %q; want the id at the alias's domain", got, id)
	}
	want := map[string]string{
		"Mime-Version":     "1.0",
		"Content-Type":     "text/plain; charset=utf-8",
		"List-Unsubscribe": "<mailto:outreach@example.com?subject=unsubscribe>",
	}
	for k, v := range want {
		if got := m.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	keys := slices.Sorted(maps.Keys(m.Header))
	wantKeys := []string{"Content-Transfer-Encoding", "Content-Type", "Date", "From", "List-Unsubscribe", "Message-Id", "Mime-Version", "Subject", "To"}
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("headers = %q, want exactly %q", keys, wantKeys)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	// SMTP data always ends with a line break before the closing dot.
	if err != nil || strings.TrimSuffix(string(body), "\n") != o.Body {
		t.Errorf("body = %q (%v), want %q", body, err, o.Body)
	}
	for _, line := range strings.Split(raw.Data, "\n") {
		if len(line) > 78 {
			t.Errorf("line of %d characters, want at most 78: %q", len(line), line)
		}
	}
}

func TestSendUsesFromName(t *testing.T) {
	srv := emailtest.NewServers(t) // its config names Example Owner, which FromName overrides
	o := firstContact()
	o.FromName = "Pat Example"

	if _, err := email.New(srv.Config).Send(t.Context(), o); err != nil {
		t.Fatalf("Send: %v", err)
	}

	_, m := onlySent(t, srv)
	assertFrom(t, m, "Pat Example", srv.Config.Address)
}

func TestSendEncodesNonASCIIFromName(t *testing.T) {
	for _, name := range []string{"Zoë Example", `Zoë "Zo" O'Example`} {
		t.Run(name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			o := firstContact()
			o.FromName = name

			if _, err := email.New(srv.Config).Send(t.Context(), o); err != nil {
				t.Fatalf("Send: %v", err)
			}

			_, m := onlySent(t, srv)
			if raw := m.Header.Get("From"); strings.ContainsFunc(raw, func(r rune) bool { return r > unicode.MaxASCII }) {
				t.Errorf("From = %q, want the name RFC 2047 encoded as 7-bit ASCII", raw)
			}
			assertFrom(t, m, name, srv.Config.Address)
		})
	}
}

func TestSendFallsBackToConfigOwnerNameThenBareAddress(t *testing.T) {
	cases := []struct{ name, ownerName, want string }{
		{"config owner name", "Example Owner", "Example Owner"},
		{"bare address", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			cfg := srv.Config
			cfg.OwnerName = tc.ownerName

			if _, err := email.New(cfg).Send(t.Context(), firstContact()); err != nil {
				t.Fatalf("Send: %v", err)
			}

			_, m := onlySent(t, srv)
			assertFrom(t, m, tc.want, cfg.Address)
		})
	}
}

func TestReplySetsInReplyToAndReferences(t *testing.T) {
	srv := emailtest.NewServers(t)
	o := firstContact()
	o.Subject = "Re: Quick idea"
	o.InReplyTo = "<second@example.com>"
	o.References = []string{"first@example.com", "<second@example.com>"}

	if _, err := email.New(srv.Config).Send(t.Context(), o); err != nil {
		t.Fatalf("Send: %v", err)
	}

	_, m := onlySent(t, srv)
	if got := m.Header.Get("In-Reply-To"); got != "<second@example.com>" {
		t.Errorf("In-Reply-To = %q, want <second@example.com>", got)
	}
	if got := m.Header.Get("References"); got != "<first@example.com> <second@example.com>" {
		t.Errorf("References = %q, want <first@example.com> <second@example.com>", got)
	}
}

func TestSendRejectsHeaderInjection(t *testing.T) {
	cases := []struct {
		name string
		edit func(cfg *email.Config, o *channel.Outbound)
	}{
		{"subject", func(_ *email.Config, o *channel.Outbound) { o.Subject = "Hello\r\nBcc: x@example.com" }},
		{"to", func(_ *email.Config, o *channel.Outbound) { o.To = "lead@example.com\r\nBcc: x@example.com" }},
		{"in-reply-to", func(_ *email.Config, o *channel.Outbound) { o.InReplyTo = "a@example.com\nBcc: x@example.com" }},
		{"references", func(_ *email.Config, o *channel.Outbound) {
			o.References = []string{"a@example.com\rBcc: x@example.com"}
		}},
		{"owner name", func(cfg *email.Config, _ *channel.Outbound) { cfg.OwnerName = "Owner\nBcc: x@example.com" }},
		{"from name", func(_ *email.Config, o *channel.Outbound) { o.FromName = "Owner\nBcc: x@example.com" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			cfg, o := srv.Config, firstContact()
			tc.edit(&cfg, &o)

			_, err := email.New(cfg).Send(t.Context(), o)

			if !errors.Is(err, channel.ErrNotSent) {
				t.Errorf("err = %v, want it to wrap ErrNotSent", err)
			}
			if n := len(srv.Sent()); n != 0 {
				t.Errorf("server received %d messages, want 0", n)
			}
		})
	}
}

func TestSendRejectsEmptyBody(t *testing.T) {
	srv := emailtest.NewServers(t)
	o := firstContact()
	o.Body = " \n\t"

	_, err := email.New(srv.Config).Send(t.Context(), o)

	if !errors.Is(err, channel.ErrNotSent) || len(srv.Sent()) != 0 {
		t.Errorf("err = %v with %d sent, want ErrNotSent and nothing sent", err, len(srv.Sent()))
	}
}

func TestSendRejectsAnythingButOneRecipient(t *testing.T) {
	for _, to := range []string{"a@example.com, b@example.com", "", "not an address"} {
		t.Run(to, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			o := firstContact()
			o.To = to

			_, err := email.New(srv.Config).Send(t.Context(), o)

			if !errors.Is(err, channel.ErrNotSent) || len(srv.Sent()) != 0 {
				t.Errorf("err = %v with %d sent, want ErrNotSent and nothing sent", err, len(srv.Sent()))
			}
		})
	}
}

func TestSendWithoutTLSIsNotSent(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.NoTLS()

	_, err := email.New(srv.Config).Send(t.Context(), firstContact())

	if !errors.Is(err, channel.ErrNotSent) {
		t.Errorf("err = %v, want it to wrap ErrNotSent", err)
	}
	if n := len(srv.Sent()); n != 0 {
		t.Errorf("server received %d messages in plain text, want 0", n)
	}
}

func TestLoginFailureWrapsErrNotSentAndErrAuth(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RejectLogin()

	_, err := email.New(srv.Config).Send(t.Context(), firstContact())

	if !errors.Is(err, channel.ErrNotSent) || !errors.Is(err, email.ErrAuth) {
		t.Errorf("err = %v, want it to wrap ErrNotSent and ErrAuth", err)
	}
	if n := len(srv.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
}

func TestRecipientRefusedWrapsErrNotSent(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.RejectRecipient()

	_, err := email.New(srv.Config).Send(t.Context(), firstContact())

	if !errors.Is(err, channel.ErrNotSent) || errors.Is(err, email.ErrAuth) {
		t.Errorf("err = %v, want ErrNotSent without ErrAuth", err)
	}
}

func TestSenderRefusedWrapsErrNotSent(t *testing.T) {
	srv := emailtest.NewServers(t)
	cfg := srv.Config
	cfg.Address = "not-the-alias@example.com"

	_, err := email.New(cfg).Send(t.Context(), firstContact())

	if !errors.Is(err, channel.ErrNotSent) || errors.Is(err, email.ErrAuth) {
		t.Errorf("err = %v, want ErrNotSent without ErrAuth", err)
	}
}

func TestConnectionDroppedAfterDataIsUnknown(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DropAfterData()

	_, err := email.New(srv.Config).Send(t.Context(), firstContact())

	if err == nil || errors.Is(err, channel.ErrNotSent) {
		t.Errorf("err = %v, want an error that does not wrap ErrNotSent", err)
	}
	if n := len(srv.Sent()); n != 1 {
		t.Errorf("server received %d messages, want 1: the data arrived before the drop", n)
	}
}

func TestSendConnectionFailuresAreNotSent(t *testing.T) {
	hangUp, _ := hangUpListener(t)
	cases := []struct {
		name string
		edit func(cfg *email.Config)
	}{
		{"nothing listening", func(cfg *email.Config) { cfg.SMTPAddr = closedAddr(t) }},
		{"address without port", func(cfg *email.Config) { cfg.SMTPAddr = "127.0.0.1" }},
		{"server hangs up", func(cfg *email.Config) { cfg.SMTPAddr = hangUp }},
		{"certificate not trusted", func(cfg *email.Config) { cfg.RootCAs = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			cfg := srv.Config
			tc.edit(&cfg)

			_, err := email.New(cfg).Send(t.Context(), firstContact())

			if !errors.Is(err, channel.ErrNotSent) || errors.Is(err, email.ErrAuth) {
				t.Errorf("err = %v, want ErrNotSent without ErrAuth", err)
			}
			if n := len(srv.Sent()); n != 0 {
				t.Errorf("server received %d messages, want 0", n)
			}
		})
	}
}

func TestSendUsesMailboxAddressAndLogin(t *testing.T) {
	srv := emailtest.NewServers(t)
	mailboxes := []email.Config{
		srv.Config,
		srv.AddMailbox("second@example.org", "second-login@example.org", "second-password"),
		srv.AddMailbox("third@example.net", "third-login@example.net", "third-password"),
	}
	ch := email.New(withPool(t, srv.Config, mailboxes...))

	for i, m := range mailboxes {
		o := firstContact()
		o.MailboxID = int64(i + 1)
		id, err := ch.Send(t.Context(), o)
		if err != nil {
			t.Fatalf("Send from mailbox %d: %v", o.MailboxID, err)
		}

		raw := srv.Sent()[i]
		msg, err := mail.ReadMessage(strings.NewReader(raw.Data))
		if err != nil {
			t.Fatalf("parse message from mailbox %d: %v", o.MailboxID, err)
		}
		if raw.Login != m.Login || raw.From != m.Address {
			t.Errorf("mailbox %d signed in as %q with envelope sender %q, want %q and %q",
				o.MailboxID, raw.Login, raw.From, m.Login, m.Address)
		}
		assertFrom(t, msg, "Example Owner", m.Address)
		domain := m.Address[strings.LastIndex(m.Address, "@"):]
		if got := msg.Header.Get("Message-ID"); got != "<"+id+">" || !strings.HasSuffix(id, domain) {
			t.Errorf("mailbox %d: Message-ID = %q for id %q, want it in %s", o.MailboxID, got, id, domain)
		}
		if got, want := msg.Header.Get("List-Unsubscribe"), "<mailto:"+m.Address+"?subject=unsubscribe>"; got != want {
			t.Errorf("mailbox %d: List-Unsubscribe = %q, want %q", o.MailboxID, got, want)
		}
	}
}
