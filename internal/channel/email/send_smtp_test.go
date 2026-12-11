package email_test

import (
	"errors"
	"net"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

func TestGreetingNamesTheMailboxDomain(t *testing.T) {
	srv := emailtest.NewServers(t)
	second := srv.AddMailbox("second@example.org", "second-login@example.org", "second-password")
	o := firstContact()
	o.MailboxID = 2

	if _, err := email.New(withPool(t, srv.Config, srv.Config, second)).Send(t.Context(), o); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if got := srv.Sent()[0].Hello; got != "example.org" {
		t.Errorf("the client greeted the server as %q, want the mailbox's domain example.org", got)
	}
}

// greeter returns the address of a server that answers every connection
// with line and nothing more.
func greeter(t *testing.T, line string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(line + "\r\n"))
			_ = conn.Close()
		}
	}()
	return ln.Addr().String()
}

func TestAFailedGreetingIsASenderRefusedOnlyWhenPermanent(t *testing.T) {
	cases := []struct {
		greeting string
		want     error
	}{
		{"554 5.7.1 no service for you", channel.ErrSenderRefused},
		{"421 4.3.2 service not available", channel.ErrUnreachable},
		{"220 ready", channel.ErrUnreachable}, // then hangs up before answering EHLO
	}
	for _, tc := range cases {
		t.Run(tc.greeting[:3], func(t *testing.T) {
			cfg := emailtest.NewServers(t).Config
			cfg.SMTPAddr = greeter(t, tc.greeting)

			_, err := email.New(cfg).Send(t.Context(), firstContact())

			if !errors.Is(err, channel.ErrNotSent) || !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want it to wrap ErrNotSent and %v", err, tc.want)
			}
			for _, other := range []error{channel.ErrSenderRefused, channel.ErrUnreachable, email.ErrAuth} {
				if other != tc.want && errors.Is(err, other) {
					t.Errorf("err = %v also wraps %v", err, other)
				}
			}
		})
	}
}

func TestRCPT5xxIsErrRecipientRefusedAndRCPT4xxIsNot(t *testing.T) {
	cases := []struct {
		name    string
		refuse  func(*emailtest.Servers)
		forGood bool
	}{
		{"550", (*emailtest.Servers).RejectRecipient, true},
		{"450", (*emailtest.Servers).DeferRecipient, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			tc.refuse(srv)

			_, err := email.New(srv.Config).Send(t.Context(), firstContact())

			if !errors.Is(err, channel.ErrNotSent) {
				t.Fatalf("err = %v, want it to wrap ErrNotSent", err)
			}
			if got := errors.Is(err, channel.ErrRecipientRefused); got != tc.forGood {
				t.Errorf("err = %v wraps ErrRecipientRefused: %v, want %v", err, got, tc.forGood)
			}
			for _, other := range []error{email.ErrAuth, channel.ErrSenderRefused, channel.ErrUnreachable} {
				if errors.Is(err, other) {
					t.Errorf("err = %v wraps %v, want a refused recipient only", err, other)
				}
			}
		})
	}
}

func TestAnyRefusalOfTheSenderIsErrSenderRefused(t *testing.T) {
	cases := []struct {
		name   string
		refuse func(*emailtest.Servers, *email.Config)
	}{
		{"553 not an alias", func(_ *emailtest.Servers, cfg *email.Config) { cfg.Address = "not-the-alias@example.com" }},
		{"550 daily limit", func(srv *emailtest.Servers, _ *email.Config) { srv.RefuseSender() }},
		{"451 for now", func(srv *emailtest.Servers, _ *email.Config) { srv.DeferSender() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := emailtest.NewServers(t)
			cfg := srv.Config
			tc.refuse(srv, &cfg)

			_, err := email.New(cfg).Send(t.Context(), firstContact())

			if !errors.Is(err, channel.ErrNotSent) || !errors.Is(err, channel.ErrSenderRefused) ||
				errors.Is(err, email.ErrAuth) || errors.Is(err, channel.ErrUnreachable) {
				t.Errorf("err = %v, want ErrNotSent and ErrSenderRefused only", err)
			}
			if n := len(srv.Sent()); n != 0 {
				t.Errorf("server received %d messages, want 0", n)
			}
		})
	}
}
