package pool

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// PauseServer pauses every own_server mailbox for reason and tells the
// owner. They all send from the mail server's one address, so a refusal or a
// blocklist that names it holds them all.
func (s *Service) PauseServer(ctx context.Context, reason string) error {
	var paused []Mailbox
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		paused, err = s.pauseTx(ctx, tx, reason, `way = 'own_server'`)
		return err
	})
	if err != nil {
		return err
	}
	return s.alertPaused(ctx, paused, reason)
}

// HandleServerCheck returns the mailserver.check job's handler. It looks the
// owner's mail server's IPv4 address up on public blocklists with c and
// records every answer, so the screen can show it. A listing pauses every
// own_server mailbox (blocklisted); an unknown answer pauses nothing. While
// no mailbox in the pool uses the server, it does nothing.
func (s *Service) HandleServerCheck(c *mailcheck.Checker) jobs.Handler {
	return func(ctx context.Context, _ json.RawMessage) error {
		var used bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mailboxes
			WHERE way = 'own_server' AND status != 'removed')`).Scan(&used); err != nil {
			return fmt.Errorf("looking for own_server mailboxes: %w", err)
		}
		if !used {
			return nil
		}
		var srv settings.MailServer
		if err := s.settings.Get(ctx, "mail_server", &srv); err != nil {
			return err
		}
		listings, err := c.Blocklists(ctx, srv.IPv4)
		if err != nil {
			return fmt.Errorf("checking the mail server on blocklists: %w", err)
		}
		if _, err := s.log.Record(ctx, actionlog.Entry{Type: actionlog.MailserverChecked, Channel: "email",
			Detail: map[string]any{"listings": listings}}); err != nil {
			return err
		}
		for _, l := range listings {
			if l.Status == mailcheck.Listed {
				return s.PauseServer(ctx, "blocklisted")
			}
		}
		return nil
	}
}
