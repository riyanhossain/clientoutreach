package settings

import (
	"errors"
	"net"
	"net/mail"
	"strconv"
	"strings"
)

// Mailbox is where the bot sends from and reads replies, as the owner set it
// on screen (architecture-fleet §7). Its password is kept in the secrets
// store, never here. The zero Mailbox means version 1's secrets file decides.
type Mailbox struct {
	Way      string // "gmail" or "other"; "own_server" arrives with R3
	Address  string // the address the bot sends from and reads for
	Login    string // the account that signs in, often the address itself
	IMAPAddr string // host:port with implicit TLS
	SMTPAddr string // host:port with STARTTLS
}

// Validate returns, in the owner's words, why m cannot be connected, or nil.
func (m Mailbox) Validate() error {
	switch m.Way {
	case "gmail", "other":
	case "own_server":
		return errors.New("Your own mail server arrives in a later release. Choose Gmail or another mailbox for now.")
	default:
		return errors.New("Choose how this bot sends: Gmail or another mailbox.")
	}
	for _, v := range []string{m.Address, m.Login, m.IMAPAddr, m.SMTPAddr} {
		if strings.ContainsAny(v, "\r\n") {
			return errors.New("A field holds a line break. Enter each value on one line.")
		}
	}
	if a, err := mail.ParseAddress(m.Address); err != nil || a.Address != m.Address {
		return errors.New("Enter the mailbox's email address, such as you@example.com.")
	}
	if strings.TrimSpace(m.Login) == "" {
		return errors.New("Enter the login, which is often the address itself.")
	}
	if !hostPort(m.IMAPAddr) {
		return errors.New("Enter the IMAP server as host:port, such as imap.example.com:993.")
	}
	if !hostPort(m.SMTPAddr) {
		return errors.New("Enter the SMTP server as host:port, such as smtp.example.com:587.")
	}
	return nil
}

// hostPort reports whether s is a host and a numeric port.
func hostPort(s string) bool {
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}
