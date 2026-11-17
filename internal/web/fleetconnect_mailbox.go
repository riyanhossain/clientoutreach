package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// This file holds the mailbox checks, test and storage that the fleet's
// mailbox call and the connections screen share. A password is never
// answered, logged or recorded.

// mailboxConnection is a mailbox the owner or the fleet asks for.
type mailboxConnection struct {
	settings.Mailbox
	Password  string // "" keeps the password kept for the address
	CapPerDay int    // 0 takes the way's default
}

// checkMailbox fills in the servers and login a way implies, and returns why
// c cannot be tested, or "". An address already in the pool may only get a
// new password. A kept password is used only for the unchanged saved
// mailbox, so it never goes to a server the owner did not save it for.
func (s *Server) checkMailbox(ctx context.Context, c *mailboxConnection) (string, error) {
	switch c.Way {
	case "gmail":
		// Google shows an app password in groups of four; it signs in without the spaces.
		c.Password = strings.ReplaceAll(c.Password, " ", "")
		c.Login = cmpOr(c.Login, c.Address)
		c.IMAPAddr = cmpOr(c.IMAPAddr, "imap.gmail.com:993")
		c.SMTPAddr = cmpOr(c.SMTPAddr, "smtp.gmail.com:587")
	case "own_server":
		var srv settings.MailServer
		if err := s.d.Settings.Get(ctx, "mail_server", &srv); err != nil {
			return "", err
		}
		if srv.Validate() != nil {
			return "Set up your mail server first: its name and IPv4 address, under Your mail server.", nil
		}
		c.Login = cmpOr(c.Login, c.Address)
		c.IMAPAddr = cmpOr(c.IMAPAddr, srv.Host+":993")
		c.SMTPAddr = cmpOr(c.SMTPAddr, srv.Host+":587")
	}
	if err := c.Validate(); err != nil {
		return err.Error(), nil
	}
	saved, found, err := s.findMailbox(ctx, c.Address)
	if err != nil {
		return "", err
	}
	same := found && saved.Login == c.Login && saved.IMAPAddr == c.IMAPAddr && saved.SMTPAddr == c.SMTPAddr
	switch {
	case found && saved.Status == "removed":
		return "This address was removed from the pool and can't be added again.", nil
	case found && !same:
		return "This address is already in the pool with another login or other servers. Only its password can be replaced.", nil
	case c.Password == "" && (!same || !s.keepsPassword(c.Address)):
		return "Enter the password. A kept password is used only with the mailbox and servers it was saved for.", nil
	}
	return "", nil
}

// findMailbox returns the pool's mailbox at address, removed or not.
func (s *Server) findMailbox(ctx context.Context, address string) (pool.Mailbox, bool, error) {
	var id int64
	err := s.d.DB.QueryRowContext(ctx, `SELECT id FROM mailboxes WHERE address = ?`, address).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return pool.Mailbox{}, false, nil
	}
	if err != nil {
		return pool.Mailbox{}, false, fmt.Errorf("looking up a mailbox: %w", err)
	}
	m, err := s.d.Pool.Get(ctx, id)
	return m, err == nil, err
}

// testMailboxConnection signs in to c over IMAP and SMTP, sending nothing.
func (s *Server) testMailboxConnection(ctx context.Context, c mailboxConnection) testResult {
	err := s.d.Mailbox.Test(ctx, c.Mailbox, c.Password)
	switch {
	case err == nil:
		return testResult{OK: true, Lines: []string{"Signed in to " + c.IMAPAddr + " and " + c.SMTPAddr + ". Nothing was sent."}}
	case errors.Is(err, email.ErrAuth) && c.Way == "gmail":
		return *failed("Google refused the login. Gmail needs an app password here, not your usual password: " +
			"turn on 2-Step Verification, then create one at myaccount.google.com/apppasswords.")
	case errors.Is(err, email.ErrAuth):
		return *failed("The mailbox refused the login. Check the login and the password.")
	}
	detail := err.Error()
	if c.Password != "" {
		detail = strings.ReplaceAll(detail, c.Password, "[hidden]")
	}
	return *failed("Could not connect: " + detail + ". Check the server addresses.")
}

// storeMailbox keeps c once its test passed: the password in the secrets
// store under the address, and an address new to the pool in the pool. A
// mailbox already there keeps its state: a paused one stays paused until the
// owner resumes it.
func (s *Server) storeMailbox(ctx context.Context, c mailboxConnection) error {
	if c.Password != "" {
		if err := s.storeSecret(ctx, secrets.Name("mailbox:"+c.Address), "mailbox_password", c.Password); err != nil {
			return err
		}
	}
	if _, found, err := s.findMailbox(ctx, c.Address); err != nil || found {
		return err
	}
	_, err := s.d.Pool.Add(ctx, pool.Mailbox{Way: c.Way, Address: c.Address, Login: c.Login,
		IMAPAddr: c.IMAPAddr, SMTPAddr: c.SMTPAddr, CapPerDay: c.CapPerDay})
	return err
}

// keepsPassword reports whether a password is kept for address: in the
// secrets store, or in version 1's file for the file's own address.
func (s *Server) keepsPassword(address string) bool {
	f := s.d.SecretsFile
	return s.d.Secrets.Has(secrets.Name("mailbox:"+address)) || address == f.EmailAddress && f.EmailAppPassword != ""
}
