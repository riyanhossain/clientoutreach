// Package email is the email channel: it sends from the owner's mailboxes
// over SMTP and reads, for each one, only the mail addressed to it over IMAP
// (architecture §9, invariant 8).
package email

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// ioTimeout bounds one Send, Fetch or Health call, because the job runner
// sets no deadline and a silent server must not hold a job forever.
const ioTimeout = 60 * time.Second

// ErrAuth is wrapped when the server rejects the login; Send wraps it
// together with channel.ErrNotSent.
var ErrAuth = errors.New("login rejected")

var (
	errNotConfigured  = errors.New("email address, login or app password is not set")
	errPasswordNeeded = errors.New("the kept password belongs to the saved mailbox; enter the password")
	errAllPaused      = errors.New("every mailbox is paused")
)

// Config is what the channel needs to reach the owner's mailbox. The mailbox
// fields are version 1's secrets file; Settings and Secrets, when set, are
// read on every connection and win over them.
type Config struct {
	Address     string // the alias the bot sends from and reads for
	Login       string // the account that owns the alias
	AppPassword string
	IMAPAddr    string // host:port with implicit TLS, such as imap.gmail.com:993
	SMTPAddr    string // host:port with STARTTLS, such as smtp.gmail.com:587
	OwnerName   string // display name on the From line
	// IsBotThread reports whether any of the message ids belongs to a thread
	// the bot started. When nil, sent mail is not read at all.
	IsBotThread func(ctx context.Context, messageIDs []string) bool
	RootCAs     *x509.CertPool // nil uses the system roots
	Clock       clock.Clock    // nil uses clock.Real{}
	// Settings holds the mailbox set on screen; an empty one leaves the
	// fields above in charge.
	Settings *settings.Store
	// Secrets holds the password set on screen, under "mailbox:<address>".
	Secrets *secrets.Store
	// Pool, when set, holds the bot's mailboxes: Send goes out from the
	// Outbound's mailbox and FetchMailbox reads one of them. The fields
	// above are then version 1's file, which serves mailbox 1 only.
	Pool *pool.Service
	// OnUnreadable, when set, is told of each message a fetch skipped because
	// it could not be parsed; mailboxID is 0 for version 1's mailbox.
	OnUnreadable func(ctx context.Context, mailboxID int64)
	// OnSentCopyFailed, when set, is told of each sent message that could
	// not be saved to its pool mailbox's Sent folder (architecture-r10 §7).
	OnSentCopyFailed func(ctx context.Context, mailboxID int64)
}

// Channel sends and reads email for the owner's mailboxes.
type Channel struct {
	cfg Config
	way string // the pool mailbox's way; empty for version 1's mailbox
}

var (
	_ channel.Sender  = (*Channel)(nil)
	_ channel.Fetcher = (*Channel)(nil)
)

// New returns the email channel for cfg.
func New(cfg Config) *Channel {
	if cfg.Clock == nil {
		cfg.Clock = clock.Real{}
	}
	return &Channel{cfg: cfg}
}

// Name returns "email".
func (c *Channel) Name() string { return "email" }

// Health logs in over IMAP, sending nothing, and reports "ok", "stopped"
// with the reason, or "disabled" when no mailbox is configured. With a pool
// it is ok while any mailbox that is not paused signs in, else it is the
// first such mailbox's answer; without one it signs in to version 1's
// mailbox. A mailbox still waiting for its preflight counts, so the owner can
// turn email on to send the test that makes it Ready; the guard keeps it from
// writing to anyone else until then.
func (c *Channel) Health(ctx context.Context) channel.Health {
	if c.cfg.Pool == nil {
		cur, err := c.current(ctx)
		if err != nil {
			return stopped(err)
		}
		return cur.health(ctx)
	}
	all, err := c.cfg.Pool.List(ctx)
	if err != nil {
		return stopped(err)
	}
	if len(all) == 0 {
		return channel.Health{Status: "disabled", Reason: errNotConfigured.Error()}
	}
	first := stopped(errAllPaused)
	tried := false
	for _, m := range all {
		if m.Status != "ok" {
			continue
		}
		h := c.HealthMailbox(ctx, m.ID)
		if h.Status == "ok" {
			return h
		}
		if !tried {
			first, tried = h, true
		}
	}
	return first
}

// HealthMailbox is Health for mailbox id of the pool, paused or not: it
// signs in over IMAP with that mailbox's login and kept password only.
func (c *Channel) HealthMailbox(ctx context.Context, id int64) channel.Health {
	cur, err := c.mailbox(ctx, id)
	if err != nil {
		return stopped(err)
	}
	return cur.health(ctx)
}

// health signs in to c's mailbox over IMAP, sending nothing.
func (c *Channel) health(ctx context.Context) channel.Health {
	if !c.configured() {
		return channel.Health{Status: "disabled", Reason: errNotConfigured.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	if _, err := c.dialIMAP(ctx); err != nil {
		return stopped(err)
	}
	return channel.Health{Status: "ok", LastSuccess: c.cfg.Clock.Now()}
}

func stopped(err error) channel.Health { return channel.Health{Status: "stopped", Reason: err.Error()} }

// Test signs in to m over IMAP and then over SMTP and signs out, sending
// nothing, so a mailbox can be checked before it is saved. An empty password
// means the kept one, and only for the mailbox it is kept for: it is never
// sent to another login or server. An error wrapping ErrAuth means a server
// refused the login; every error names the server that failed.
func (c *Channel) Test(ctx context.Context, m settings.Mailbox, password string) error {
	if password == "" {
		k, err := c.saved(ctx, m.Address)
		if err != nil {
			return err
		}
		if k.cfg.Address != m.Address || k.cfg.Login != m.Login || k.cfg.IMAPAddr != m.IMAPAddr ||
			k.cfg.SMTPAddr != m.SMTPAddr {
			return errPasswordNeeded
		}
		password = k.cfg.AppPassword
	}
	t := &Channel{cfg: c.cfg}
	t.cfg.Address, t.cfg.Login, t.cfg.AppPassword = m.Address, m.Login, password
	t.cfg.IMAPAddr, t.cfg.SMTPAddr = m.IMAPAddr, m.SMTPAddr
	if !t.configured() {
		return errNotConfigured
	}
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	cl, err := t.dialIMAP(ctx)
	if err != nil {
		return fmt.Errorf("IMAP server %s: %w", m.IMAPAddr, err)
	}
	_ = cl.Logout().Wait() // the login worked; a failed goodbye changes nothing
	sc, err := t.dialSMTP(ctx)
	if err != nil {
		return fmt.Errorf("SMTP server %s: %w", m.SMTPAddr, err)
	}
	_ = sc.Quit()
	return nil
}

// saved returns the channel as it connects for the saved mailbox at address,
// with its kept password: with a pool, the pool's mailbox at that address;
// without one, version 1's mailbox. An address the pool does not hold needs
// its password typed.
func (c *Channel) saved(ctx context.Context, address string) (*Channel, error) {
	if c.cfg.Pool == nil {
		return c.current(ctx)
	}
	all, err := c.cfg.Pool.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		if m.Address == address {
			return c.mailbox(ctx, m.ID)
		}
	}
	return nil, errPasswordNeeded
}

// current returns the channel as it connects now: the mailbox set on screen,
// else the secrets file's, with the password kept for its address. It is
// read on every connection, so a change on screen needs no restart.
func (c *Channel) current(ctx context.Context) (*Channel, error) {
	cfg := c.cfg
	if c.cfg.Settings != nil {
		var m settings.Mailbox
		if err := c.cfg.Settings.Get(ctx, "mailbox", &m); err != nil {
			return nil, fmt.Errorf("reading the mailbox: %w", err)
		}
		if m.Address != "" {
			cfg.Address, cfg.Login, cfg.IMAPAddr, cfg.SMTPAddr = m.Address, m.Login, m.IMAPAddr, m.SMTPAddr
		}
	}
	cfg.AppPassword = c.password(cfg.Address)
	return &Channel{cfg: cfg}, nil
}

// mailbox returns the channel as it connects for mailbox id of the pool:
// that mailbox's address, login and servers, with the password kept for its
// address. Version 1's file password serves mailbox 1 only, and only while
// mailbox 1 is the file's own mailbox, so it never reaches another server.
func (c *Channel) mailbox(ctx context.Context, id int64) (*Channel, error) {
	m, err := c.cfg.Pool.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	cfg := c.cfg
	cfg.Address, cfg.Login, cfg.IMAPAddr, cfg.SMTPAddr = m.Address, m.Login, m.IMAPAddr, m.SMTPAddr
	cfg.AppPassword = ""
	if pw, ok := c.cfg.Secrets.Get(secrets.Name("mailbox:" + m.Address)); ok {
		cfg.AppPassword = pw
	} else if id == 1 && m.Address == c.cfg.Address && m.Login == c.cfg.Login &&
		m.IMAPAddr == c.cfg.IMAPAddr && m.SMTPAddr == c.cfg.SMTPAddr {
		cfg.AppPassword = c.cfg.AppPassword
	}
	return &Channel{cfg: cfg, way: m.Way}, nil
}

// password is the one kept for address: the secrets store's, else the
// secrets file's when address is the file's own, else none.
func (c *Channel) password(address string) string {
	if pw, ok := c.cfg.Secrets.Get(secrets.Name("mailbox:" + address)); ok {
		return pw
	}
	if address == c.cfg.Address {
		return c.cfg.AppPassword
	}
	return ""
}

func (c *Channel) configured() bool {
	return c.cfg.Address != "" && c.cfg.Login != "" && c.cfg.AppPassword != ""
}

// domain is the part of the alias after the @.
func (c *Channel) domain() string {
	return c.cfg.Address[strings.LastIndex(c.cfg.Address, "@")+1:]
}
