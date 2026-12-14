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
	Login string   // the account that signed in to send it
	From  string   // envelope sender
	To    []string // envelope recipients
	Data  string   // the message as submitted, with \n line endings
	Hello string   // the name the client gave in its last EHLO or HELO
}

// Servers is a fake Gmail: an SMTP server that requires STARTTLS and a
// login, and an IMAP server with implicit TLS. Each login has its own inbox
// and sent mailbox and may send only as its own addresses. Config is ready
// to pass to email.New and reaches the first mailbox; AddMailbox adds more.
type Servers struct {
	Config email.Config

	t         *testing.T
	tlsConfig *tls.Config
	first     *account

	mu              sync.Mutex
	accounts        map[string]*account // by login
	sent            []RawMessage
	dropAfterData   bool
	rejectLogin     bool
	rejectRecipient bool
	noTLS           bool
	noJunkFolder    bool
	readInFull      int // messages whose text an IMAP FETCH returned
	deferRecipient  bool
	refuseSender    bool
	deferSender     bool
	refuseAppend    bool
	sentName        string // every login's sent folder
	sentUnmarked    bool   // LIST marks no folder \Sent
}

// account is one login on the servers.
type account struct {
	password   string
	addresses  []string // what it may send as
	user       *imapmemserver.User
	unreadable []imap.UID // inbox messages DeliverUnreadable put there
	sentFolder []SentMessage
}

// NewServers starts both servers, holding one mailbox, and stops them when
// the test ends.
func NewServers(t *testing.T) *Servers {
	t.Helper()
	tlsConfig, pool := newCertificate(t)
	s := &Servers{t: t, tlsConfig: tlsConfig, accounts: map[string]*account{}, sentName: sentMailbox}
	s.Config = email.Config{
		IMAPAddr:  s.startIMAP(),
		SMTPAddr:  s.startSMTP(),
		OwnerName: "Example Owner",
		RootCAs:   pool,
	}
	s.Config = s.AddMailbox("outreach@example.com", "owner@example.com", "emailtest-app-password")
	s.first = s.accounts[s.Config.Login]
	return s
}

// AddMailbox lets login, signing in with password, send as address, and
// returns the Config that reaches that mailbox. A new login gets an empty
// inbox, sent mailbox and junk folder of its own; a login added again keeps its mail and
// gains address as an alias, as Gmail's "Send mail as" does.
func (s *Servers) AddMailbox(address, login, password string) email.Config {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[login]
	if !ok {
		a = &account{password: password, user: imapmemserver.NewUser(login, password)}
		for _, name := range []string{"INBOX", s.sentName, junkMailbox} {
			if err := a.user.Create(name, nil); err != nil {
				s.t.Fatalf("emailtest: create mailbox %s: %v", name, err)
			}
		}
		s.accounts[login] = a
	}
	if a.password != password {
		s.t.Fatalf("emailtest: login %s already has another password", login)
	}
	a.addresses = append(a.addresses, address)
	cfg := s.Config
	cfg.Address, cfg.Login, cfg.AppPassword = address, login, password
	return cfg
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

// Deliver puts raw in the first mailbox's inbox. Its Date header becomes the
// message's received time, so tests place mail on their own (fake) timeline.
func (s *Servers) Deliver(raw string) {
	s.t.Helper()
	s.appendTo(s.first, "INBOX", raw)
}

// DeliverTo puts raw in the inbox of the login that address belongs to.
func (s *Servers) DeliverTo(address, raw string) {
	s.t.Helper()
	a := s.owner(address)
	if a == nil {
		s.t.Fatalf("emailtest: no mailbox has the address %s", address)
	}
	s.appendTo(a, "INBOX", raw)
}

// DeliverToSent puts raw in the first mailbox's sent mail, as if the owner
// had sent it.
func (s *Servers) DeliverToSent(raw string) {
	s.t.Helper()
	s.appendTo(s.first, s.sentFolderName(), raw)
}

// DropAfterData makes the next send lose its connection after the message
// data: the server records the message but never sends its final reply.
func (s *Servers) DropAfterData() { s.set(&s.dropAfterData) }

// RejectLogin makes every later SMTP and IMAP login fail.
func (s *Servers) RejectLogin() { s.set(&s.rejectLogin) }

// RejectRecipient makes the SMTP server refuse the next send's recipient
// with a 550.
func (s *Servers) RejectRecipient() { s.set(&s.rejectRecipient) }

// DeferRecipient makes the SMTP server refuse the next send's recipient for
// now, with a 450.
func (s *Servers) DeferRecipient() { s.set(&s.deferRecipient) }

// RefuseSender makes the SMTP server refuse the next send's MAIL FROM with a
// 550, as Gmail does over its daily limit.
func (s *Servers) RefuseSender() { s.set(&s.refuseSender) }

// DeferSender makes the SMTP server refuse the next send's MAIL FROM for now,
// with a 451.
func (s *Servers) DeferSender() { s.set(&s.deferSender) }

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

// signIn returns login's account when password is its own and logins are
// not being rejected.
func (s *Servers) signIn(login, password string) (*account, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[login]
	if !ok || a.password != password || s.rejectLogin {
		return nil, false
	}
	return a, true
}

// sendsAs reports whether a may send as address, in any letter case.
func (s *Servers) sendsAs(a *account, address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(a.addresses, func(own string) bool { return strings.EqualFold(own, address) })
}

// owner returns the account that may send as address, or nil.
func (s *Servers) owner(address string) *account {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts {
		if slices.ContainsFunc(a.addresses, func(own string) bool { return strings.EqualFold(own, address) }) {
			return a
		}
	}
	return nil
}

func (s *Servers) appendTo(a *account, mailbox, raw string) {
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
	if _, err := a.user.Append(mailbox, strings.NewReader(raw), &imap.AppendOptions{Time: date}); err != nil {
		s.t.Fatalf("emailtest: append to %s: %v", mailbox, err)
	}
}
