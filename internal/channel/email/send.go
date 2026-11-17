package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
)

// botIDPrefix starts the local part of every Message-ID the bot generates,
// so Fetch can tell the bot's own sends from the owner's.
const botIDPrefix = "outreach."

// Send submits o over SMTP and returns its Message-ID, without angle
// brackets, as the external id. With a pool, o goes out from its MailboxID's
// mailbox; without one, from version 1's. An error wrapping
// channel.ErrNotSent means the server definitely did not accept the message;
// any other error means the outcome is unknown.
func (c *Channel) Send(ctx context.Context, o channel.Outbound) (string, error) {
	var cur *Channel
	var err error
	if c.cfg.Pool != nil {
		cur, err = c.mailbox(ctx, o.MailboxID)
	} else {
		cur, err = c.current(ctx)
	}
	if err != nil {
		return "", fmt.Errorf("email send: %w: %w", err, channel.ErrNotSent)
	}
	if !cur.configured() {
		return "", fmt.Errorf("email send: %w: %w", errNotConfigured, channel.ErrNotSent)
	}
	rcpt, err := cur.validate(o)
	if err != nil {
		return "", fmt.Errorf("email send: %w: %w", err, channel.ErrNotSent)
	}
	id, msg := cur.compose(o, rcpt)
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	if err := cur.submit(ctx, rcpt, msg); err != nil {
		return "", err
	}
	return id, nil
}

// validate rejects what could inject headers or reach more than one person,
// and returns the recipient's bare address.
func (c *Channel) validate(o channel.Outbound) (string, error) {
	if strings.TrimSpace(o.Body) == "" {
		return "", errors.New("empty body")
	}
	for _, v := range append([]string{o.To, o.Subject, o.InReplyTo, o.FromName, c.cfg.OwnerName}, o.References...) {
		if strings.ContainsAny(v, "\r\n") {
			return "", errors.New("header value contains a line break")
		}
	}
	to, err := mail.ParseAddress(o.To)
	if err != nil {
		return "", fmt.Errorf("recipient: %w", err)
	}
	return to.Address, nil
}

// compose builds the plain-text message. Quoted-printable keeps every line
// short and 7-bit, whatever the body holds; mail.Address quotes the sender's
// name or encodes it per RFC 2047 for the same reason.
func (c *Channel) compose(o channel.Outbound, rcpt string) (id string, msg []byte) {
	id = botIDPrefix + strings.ToLower(rand.Text()) + "@" + c.domain()
	var b bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	name := o.FromName
	if name == "" {
		name = c.cfg.OwnerName
	}
	header("From", (&mail.Address{Name: name, Address: c.cfg.Address}).String())
	header("To", rcpt)
	header("Subject", mime.QEncoding.Encode("utf-8", o.Subject))
	header("Date", c.cfg.Clock.Now().Format(time.RFC1123Z))
	header("Message-ID", "<"+id+">")
	if o.InReplyTo != "" {
		header("In-Reply-To", "<"+bareID(o.InReplyTo)+">")
	}
	if len(o.References) > 0 {
		refs := make([]string, len(o.References))
		for i, ref := range o.References {
			refs[i] = "<" + bareID(ref) + ">"
		}
		header("References", strings.Join(refs, " "))
	}
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	header("List-Unsubscribe", "<mailto:"+c.cfg.Address+"?subject=unsubscribe>")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = io.WriteString(qp, o.Body) // writes to a bytes.Buffer cannot fail
	_ = qp.Close()
	return id, b.Bytes()
}

// submit hands msg to the server. Everything up to the server's go-ahead
// for the data is "not sent"; from then on the server may have accepted the
// message, so no later error wraps channel.ErrNotSent.
func (c *Channel) submit(ctx context.Context, rcpt string, msg []byte) error {
	cl, err := c.dialSMTP(ctx)
	if err != nil {
		return fmt.Errorf("smtp: %w: %w", err, channel.ErrNotSent)
	}
	w, err := startData(cl, c.cfg.Address, rcpt)
	if err != nil {
		return fmt.Errorf("smtp: %w: %w", err, channel.ErrNotSent)
	}
	_, werr := w.Write(msg)
	if err := errors.Join(werr, w.Close()); err != nil {
		return fmt.Errorf("smtp: outcome unknown after sending the message data: %w", err)
	}
	_ = cl.Quit() // the server has accepted the message; a failed goodbye changes nothing
	return nil
}

// dialSMTP connects, insists on STARTTLS and logs in. The connection is
// closed when ctx ends.
func (c *Channel) dialSMTP(ctx context.Context) (*smtp.Client, error) {
	host, _, err := net.SplitHostPort(c.cfg.SMTPAddr)
	if err != nil {
		return nil, fmt.Errorf("address: %w", err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.cfg.SMTPAddr)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		return nil, err
	}
	// net/smtp would send the password in plain text to a loopback server,
	// so the TLS requirement is checked here rather than left to Auth.
	if ok, _ := cl.Extension("STARTTLS"); !ok {
		return nil, errors.New("server does not offer STARTTLS")
	}
	if err := cl.StartTLS(&tls.Config{ServerName: host, RootCAs: c.cfg.RootCAs}); err != nil {
		return nil, fmt.Errorf("starttls: %w", err)
	}
	if err := cl.Auth(smtp.PlainAuth("", c.cfg.Login, c.cfg.AppPassword, host)); err != nil {
		return nil, fmt.Errorf("login: %w: %w", err, ErrAuth)
	}
	return cl, nil
}

// startData sends the envelope and opens the message data.
func startData(cl *smtp.Client, from, rcpt string) (io.WriteCloser, error) {
	if err := cl.Mail(from); err != nil {
		return nil, fmt.Errorf("sender refused: %w", err)
	}
	if err := cl.Rcpt(rcpt); err != nil {
		return nil, fmt.Errorf("recipient refused: %w", err)
	}
	return cl.Data()
}

// bareID strips the angle brackets a message id may arrive with.
func bareID(id string) string { return strings.Trim(strings.TrimSpace(id), "<>") }
