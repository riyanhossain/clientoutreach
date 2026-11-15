// Package emailtest runs in-process SMTP and IMAP servers on loopback that
// stand in for Gmail, so no test ever reaches a real mailbox.
package emailtest

import (
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/riyanhossain/clientoutreach/internal/channel/email"
)

// sentMailbox carries Gmail's English name; the channel finds it by its
// \Sent attribute, as it must on a Gmail account in another language.
const sentMailbox = "[Gmail]/Sent Mail"

// RawMessage is one message the fake SMTP server received.
type RawMessage struct {
	From string   // envelope sender
	To   []string // envelope recipients
	Data string   // the message as submitted, with \n line endings
}

// Servers is a fake Gmail: an SMTP server that requires STARTTLS and a
// login, and an IMAP server with implicit TLS holding an inbox and a sent
// mailbox. Config is ready to pass to email.New.
type Servers struct {
	Config email.Config

	t         *testing.T
	tlsConfig *tls.Config
	user      *imapmemserver.User
	login     string
	password  string
	address   string

	mu              sync.Mutex
	sent            []RawMessage
	dropAfterData   bool
	rejectLogin     bool
	rejectRecipient bool
	noTLS           bool
}

// NewServers starts both servers and stops them when the test ends.
func NewServers(t *testing.T) *Servers {
	t.Helper()
	tlsConfig, pool := newCertificate(t)
	s := &Servers{
		t:         t,
		tlsConfig: tlsConfig,
		login:     "owner@example.com",
		password:  "emailtest-app-password",
		address:   "outreach@example.com",
	}
	s.user = imapmemserver.NewUser(s.login, s.password)
	for _, name := range []string{"INBOX", sentMailbox} {
		if err := s.user.Create(name, nil); err != nil {
			t.Fatalf("emailtest: create mailbox %s: %v", name, err)
		}
	}
	s.Config = email.Config{
		Address:     s.address,
		Login:       s.login,
		AppPassword: s.password,
		IMAPAddr:    s.startIMAP(),
		SMTPAddr:    s.startSMTP(),
		OwnerName:   "Example Owner",
		RootCAs:     pool,
	}
	return s
}

func (s *Servers) startIMAP() string {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", s.tlsConfig)
	if err != nil {
		s.t.Fatalf("emailtest: listen imap: %v", err)
	}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &imapSession{s: s}, nil, nil
		},
		Logger: log.New(io.Discard, "", 0),
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln) // returns once the listener is closed
	}()
	// Stop by closing the listener, never with srv.Close: go-imap's Close
	// races a Serve that has not reached Accept yet (#63). A session still
	// open is left to its client; sessions never touch s.t.
	s.t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	return ln.Addr().String()
}

func (s *Servers) startSMTP() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatalf("emailtest: listen smtp: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // the listener was closed at cleanup
			}
			go s.serveSMTP(conn)
		}
	}()
	s.t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

// Sent returns every message the SMTP server received, oldest first.
func (s *Servers) Sent() []RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

// Deliver puts raw in the inbox. Its Date header becomes the message's
// received time, so tests place mail on their own (fake) timeline.
func (s *Servers) Deliver(raw string) {
	s.t.Helper()
	s.appendTo("INBOX", raw)
}

// DeliverToSent puts raw in the sent mailbox, as if the owner had sent it.
func (s *Servers) DeliverToSent(raw string) {
	s.t.Helper()
	s.appendTo(sentMailbox, raw)
}

// DropAfterData makes the next send lose its connection after the message
// data: the server records the message but never sends its final reply.
func (s *Servers) DropAfterData() { s.set(&s.dropAfterData) }

// RejectLogin makes every later SMTP and IMAP login fail.
func (s *Servers) RejectLogin() { s.set(&s.rejectLogin) }

// RejectRecipient makes the SMTP server refuse the next send's recipient
// with a 550.
func (s *Servers) RejectRecipient() { s.set(&s.rejectRecipient) }

// NoTLS makes the SMTP server stop offering STARTTLS and accept a login and
// mail in plain text, as a server stripped by an attacker would.
func (s *Servers) NoTLS() { s.set(&s.noTLS) }

func (s *Servers) set(flag *bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	*flag = true
}

func (s *Servers) isSet(flag *bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *flag
}

// take reports whether flag is set and clears it, for the switches that
// apply to the next send only.
func (s *Servers) take(flag *bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := *flag
	*flag = false
	return set
}

func (s *Servers) record(m RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
}

func (s *Servers) appendTo(mailbox, raw string) {
	s.t.Helper()
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n")
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		s.t.Fatalf("emailtest: parse message: %v", err)
	}
	date, err := m.Header.Date()
	if err != nil {
		s.t.Fatalf("emailtest: a delivered message needs a Date header: %v", err)
	}
	if _, err := s.user.Append(mailbox, strings.NewReader(raw), &imap.AppendOptions{Time: date}); err != nil {
		s.t.Fatalf("emailtest: append to %s: %v", mailbox, err)
	}
}
