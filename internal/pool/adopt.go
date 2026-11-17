package pool

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Adopt makes the mailbox version 1 sends from mailbox 1: the mailbox
// setting, else version 1's secrets file, chosen as the R2 Connections screen
// chose. It keeps the ramp start and inbox cursor the bot has used so far, and
// the messages and ledger rows already written become its own. Once the pool
// holds any mailbox Adopt does nothing, so it runs at every start; with no
// mailbox configured it adds none.
//
// Unlike Add, Adopt does not validate: it copies what version 1 already runs
// with, and refusing that would stop a working bot from starting.
func (s *Service) Adopt(ctx context.Context, file config.Secrets) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var adopted bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mailboxes)`).Scan(&adopted); err != nil {
			return fmt.Errorf("reading the pool: %w", err)
		}
		if adopted {
			return nil
		}
		m, err := versionOneMailbox(ctx, s.settings.WithTx(tx), file)
		if err != nil || m.Address == "" {
			return err
		}
		id, err := s.insert(ctx, tx, m)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE messages SET mailbox_id = ? WHERE mailbox_id IS NULL AND channel = 'email'`, id); err != nil {
			return fmt.Errorf("giving old messages mailbox %d: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE send_ledger SET mailbox_id = ? WHERE mailbox_id IS NULL AND channel = 'email'`, id); err != nil {
			return fmt.Errorf("giving old ledger rows mailbox %d: %w", id, err)
		}
		return nil
	})
}

// versionOneMailbox returns the mailbox version 1 sends from, with its ramp
// start and inbox cursor, or a zero Mailbox when none is configured.
func versionOneMailbox(ctx context.Context, st *settings.Store, file config.Secrets) (Mailbox, error) {
	var set settings.Mailbox
	if err := st.Get(ctx, "mailbox", &set); err != nil {
		return Mailbox{}, err
	}
	if set.Address == "" && file.EmailAddress != "" {
		set = settings.Mailbox{Way: "other", Address: file.EmailAddress, Login: file.EmailLogin,
			IMAPAddr: file.IMAPAddr, SMTPAddr: file.SMTPAddr}
		if file.IMAPAddr == "imap.gmail.com:993" {
			set.Way = "gmail"
		}
	}
	if set.Address == "" {
		return Mailbox{}, nil
	}
	m := Mailbox{Way: set.Way, Address: set.Address, Login: set.Login, IMAPAddr: set.IMAPAddr,
		SMTPAddr: set.SMTPAddr, CapPerDay: defaultCapPerDay(set.Way)}
	if err := st.Get(ctx, "ramp_started_at", &m.RampStartedAt); err != nil {
		return Mailbox{}, err
	}
	if err := st.Get(ctx, "inbox_cursor_at", &m.InboxCursorAt); err != nil {
		return Mailbox{}, err
	}
	return m, nil
}
