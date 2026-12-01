package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// HandleBrowserPoll runs inbox.browser: it reads each browser network given
// WithFetcher that is not disabled, from its cursor in browser_cursors. A
// network that cannot be read is skipped and its error returned with the
// others', after the rest have been read.
func (s *Service) HandleBrowserPoll(ctx context.Context, _ json.RawMessage) error {
	var errs []error
	for _, f := range s.browsers {
		if err := s.readBrowser(ctx, f); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// readBrowser reads network f from its cursor, processes every item, then
// advances the cursor to the newest item read. An item whose processing fails
// stops the read before the cursor moves, so the next read sees it again.
func (s *Service) readBrowser(ctx context.Context, f channel.Fetcher) error {
	if on, err := s.channelOn(ctx, f.Name()); err != nil || !on {
		return err
	}
	var cursors map[string]time.Time
	if err := s.settings.Get(ctx, "browser_cursors", &cursors); err != nil {
		return err
	}
	cursor := cursors[f.Name()]
	got, err := f.Fetch(ctx, cursor)
	if err != nil {
		return fmt.Errorf("reading the inbox: %w", err)
	}
	newest := cursor
	for _, in := range got {
		if err := s.processBrowser(ctx, f.Name(), in); err != nil {
			return fmt.Errorf("processing item %s: %w", in.ExternalID, err)
		}
		if in.ReceivedAt.After(newest) {
			newest = in.ReceivedAt
		}
	}
	if !newest.After(cursor) {
		return nil
	}
	cursors[f.Name()] = newest
	if err := s.settings.Set(ctx, "browser_cursors", cursors); err != nil {
		return fmt.Errorf("advancing the inbox cursor: %w", err)
	}
	return nil
}

// processBrowser handles one item read on network, matched to its lead by
// the person's handle there; an item without an id, one already stored, and
// one from someone who is no lead are left alone. A comment reply or an
// accepted request is recorded as a signal, unless its text asks to stop,
// which is honoured as a message's would be. A message from the account that
// the bot did not send leaves the lead to the owner: the bot's own messages
// waiting to go to it are cancelled. A message from the person is a reply.
func (s *Service) processBrowser(ctx context.Context, network string, in channel.Inbound) error {
	if in.ExternalID == "" {
		return nil
	}
	if _, seen, err := s.messages.FindByExternalID(ctx, in.ExternalID); err != nil || seen {
		return err
	}
	lead, ok, err := s.leads.FindByIdentity(ctx, network, in.From)
	if err != nil || !ok {
		return err
	}
	switch {
	case in.Signal != "" && isStopRequest(ownText(in.Body)):
		return s.honourStop(ctx, message.Message{LeadID: lead.ID, Channel: network, From: in.From}, lead)
	case in.Signal != "":
		_, _, err := s.signals.Record(ctx, signals.Signal{LeadID: lead.ID, Channel: network, Kind: in.Signal,
			Text: in.Body, ExternalID: in.ExternalID, At: in.ReceivedAt})
		return err
	case in.FromOwner:
		_, err := s.db.ExecContext(ctx, `UPDATE messages SET status = 'cancelled'
			WHERE lead_id = ? AND channel = ? AND direction = 'out' AND status IN ('approved', 'scheduled')`,
			lead.ID, network)
		if err != nil {
			return fmt.Errorf("cancelling the messages waiting for lead %d: %w", lead.ID, err)
		}
		return s.ownerReply(ctx, network, in, lead.ID)
	}
	return s.reply(ctx, network, in, lead.ID)
}
