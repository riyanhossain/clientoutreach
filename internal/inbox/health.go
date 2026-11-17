package inbox

import (
	"context"
	"slices"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// recordBounce tells the pool that sent, the bot's message a delivery report
// quotes, bounced: as a refusal when the receiving server turned it away as
// spam or for a blocklist, marked as naming the server when the refusal names
// the owner's mail server's address. Keyed by sent, the same report read
// again counts once.
func (s *Service) recordBounce(ctx context.Context, in channel.Inbound, sent message.Message) error {
	e := pool.Event{MailboxID: sent.MailboxID, Kind: "bounce", MessageID: sent.ID}
	// A message sent before mailboxes were stamped has none; the report
	// reaches the mailbox that sent it, so that is the one it counts against.
	if e.MailboxID == 0 {
		e.MailboxID = in.MailboxID
	}
	if in.Refused {
		var srv settings.MailServer
		if err := s.settings.Get(ctx, "mail_server", &srv); err != nil {
			return err
		}
		e.Kind = "refusal"
		e.NamesServer = srv.IPv4 != "" && slices.Contains(in.RefusedIPs, srv.IPv4)
	}
	_, err := s.pool.Record(ctx, e)
	return err
}

// recordStop tells the pool that reply m, which arrived at its mailbox,
// asked to stop. Whenever the mailbox is then paused for stop requests, every
// campaign goes back to review all (architecture-fleet §13.3). The mailbox's
// state decides, not Record's answer: a retry after the pause committed finds
// the stop already recorded, and must still return trust.
func (s *Service) recordStop(ctx context.Context, m message.Message) error {
	if _, err := s.pool.Record(ctx, pool.Event{MailboxID: m.MailboxID, Kind: "stop", MessageID: m.ID}); err != nil {
		return err
	}
	mb, err := s.pool.Get(ctx, m.MailboxID)
	if err != nil {
		return err
	}
	if mb.Status != "paused" || mb.PauseReason != "stop_requests" {
		return nil
	}
	return s.approvals.ReviewAll(ctx, "stop_requests")
}
