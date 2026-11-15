// Package email is the email channel: it sends from the owner's alias over
// SMTP and reads only the alias's mail over IMAP (architecture §9, invariant 8).
package email

import (
	"context"
	"crypto/x509"
	"errors"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// ioTimeout bounds one Send, Fetch or Health call, because the job runner
// sets no deadline and a silent server must not hold a job forever.
const ioTimeout = 60 * time.Second

// ErrAuth is wrapped when the server rejects the login; Send wraps it
// together with channel.ErrNotSent.
var ErrAuth = errors.New("login rejected")

var errNotConfigured = errors.New("email address, login or app password is not set")

// Config is what the channel needs to reach the owner's mailbox.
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
}

// Channel sends and reads email for the alias.
type Channel struct {
	cfg Config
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
// with the reason, or "disabled" when the channel is not configured.
func (c *Channel) Health(ctx context.Context) channel.Health {
	if !c.configured() {
		return channel.Health{Status: "disabled", Reason: errNotConfigured.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	if _, err := c.dialIMAP(ctx); err != nil {
		return channel.Health{Status: "stopped", Reason: err.Error()}
	}
	return channel.Health{Status: "ok", LastSuccess: c.cfg.Clock.Now()}
}

func (c *Channel) configured() bool {
	return c.cfg.Address != "" && c.cfg.Login != "" && c.cfg.AppPassword != ""
}

// domain is the part of the alias after the @.
func (c *Channel) domain() string {
	return c.cfg.Address[strings.LastIndex(c.cfg.Address, "@")+1:]
}
