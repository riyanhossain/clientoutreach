package sequence_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

// addMailbox adds the fake servers' mailbox cfg to the pool, with its
// password in the secrets store, and returns its id.
func (e *env) addMailbox(t *testing.T, cfg email.Config) int64 {
	t.Helper()
	id, err := e.pool.Add(t.Context(), pool.Mailbox{Way: "other", Address: cfg.Address, Login: cfg.Login,
		IMAPAddr: cfg.IMAPAddr, SMTPAddr: cfg.SMTPAddr})
	if err != nil {
		t.Fatalf("adding mailbox %s: %v", cfg.Address, err)
	}
	e.setPassword(t, cfg.Address, cfg.AppPassword)
	return id
}

// newMailbox adds address, a mailbox with a login of its own on the fake
// servers, to the pool and returns its id.
func (e *env) newMailbox(t *testing.T, address string) int64 {
	t.Helper()
	return e.addMailbox(t, e.mail.AddMailbox(address, "login."+address, "password."+address))
}

// setPassword keeps password for the mailbox at address.
func (e *env) setPassword(t *testing.T, address, password string) {
	t.Helper()
	if err := e.secrets.Set(secrets.Name("mailbox:"+address), password); err != nil {
		t.Fatalf("keeping the password of %s: %v", address, err)
	}
}

// onMailbox puts messages ids on mailbox id, as scheduling a first step
// would.
func (e *env) onMailbox(t *testing.T, id int64, ids ...int64) {
	t.Helper()
	for _, m := range ids {
		e.exec(t, `UPDATE messages SET mailbox_id = ? WHERE id = ?`, id, m)
	}
}

// mailboxOf returns the mailbox message id goes from, 0 for none.
func (e *env) mailboxOf(t *testing.T, id int64) int64 {
	t.Helper()
	return e.message(t, id).MailboxID
}

// senders returns the envelope sender of every message the fake servers
// received, in order.
func (e *env) senders() []string {
	var from []string
	for _, raw := range e.mail.Sent() {
		from = append(from, raw.From)
	}
	return from
}
