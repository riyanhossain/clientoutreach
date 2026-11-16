// Package inbox reads replies to the bot's own email, matches each to a
// lead, stops the lead's sequence, classifies the reply and acts on it.
package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	cursorKey = "inbox_cursor_at"
	// overlap re-reads the day before the cursor, so mail that reaches the
	// server late is not missed; already-stored messages are skipped.
	overlap        = 24 * time.Hour
	firstLookback  = 7 * 24 * time.Hour
	autoReplyDelay = 7 * 24 * time.Hour
)

// Service is the inbox.
type Service struct {
	db        *sql.DB
	fetcher   channel.Fetcher
	messages  *message.Store
	leads     *leads.Service
	campaigns *campaign.Service
	guard     *safety.Guard
	approvals *approval.Service
	model     llm.Client
	settings  *settings.Store
	notify    *notify.Notifier
	jobs      *jobs.Queue
	log       *actionlog.Log
	clock     clock.Clock

	// refreshMu serialises Refresh: inbox.poll and message.send both call it,
	// and two at once could store the same message twice.
	refreshMu sync.Mutex
}

// New returns the inbox, reading mail through f.
func New(db *sql.DB, f channel.Fetcher, ms *message.Store, ld *leads.Service, cs *campaign.Service, g *safety.Guard,
	ap *approval.Service, model llm.Client, st *settings.Store, n *notify.Notifier, q *jobs.Queue, l *actionlog.Log,
	c clock.Clock) *Service {
	return &Service{db: db, fetcher: f, messages: ms, leads: ld, campaigns: cs, guard: g, approvals: ap, model: model,
		settings: st, notify: n, jobs: q, log: l, clock: c}
}

// Refresh reads the mailbox now and processes every new message that
// belongs to a lead, then advances inbox_cursor_at to the newest message
// read. It does nothing while the channel is disabled. A message whose
// processing fails stops the refresh before the cursor moves, so the next
// refresh reads it again.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	state, err := s.guard.ChannelState(ctx, s.fetcher.Name())
	if err != nil {
		return err
	}
	if state.Status == "disabled" {
		return nil
	}
	var cursor time.Time
	if err := s.settings.Get(ctx, cursorKey, &cursor); err != nil {
		return fmt.Errorf("reading the inbox cursor: %w", err)
	}
	since := cursor.Add(-overlap)
	if cursor.IsZero() {
		since = s.clock.Now().Add(-firstLookback)
	}
	got, err := s.fetcher.Fetch(ctx, since)
	if err != nil {
		return fmt.Errorf("reading the inbox: %w", err)
	}
	newest := cursor
	for _, in := range got {
		if err := s.process(ctx, in); err != nil {
			return fmt.Errorf("processing message %s: %w", in.ExternalID, err)
		}
		if in.ReceivedAt.After(newest) {
			newest = in.ReceivedAt
		}
	}
	if newest.After(cursor) {
		if err := s.settings.Set(ctx, cursorKey, newest); err != nil {
			return fmt.Errorf("advancing the inbox cursor: %w", err)
		}
	}
	return nil
}

// process handles one fetched message. Storing the message is the last
// step, and every step before it can be repeated, so a failure part way is
// finished by the next refresh instead of being skipped as already seen.
func (s *Service) process(ctx context.Context, in channel.Inbound) error {
	// Without a Message-ID a message cannot be told apart from itself on the
	// next refresh, so it is left alone rather than handled on every poll.
	if in.ExternalID == "" {
		return nil
	}
	if _, seen, err := s.messages.FindByExternalID(ctx, in.ExternalID); err != nil || seen {
		return err
	}
	m, ok, err := s.match(ctx, in)
	if err != nil || !ok {
		return err
	}
	switch {
	case in.FromOwner:
		return s.ownerReply(ctx, in, m)
	case in.Bounce:
		return s.bounce(ctx, in, m)
	case in.AutoReply:
		return s.autoReply(ctx, in, m)
	}
	return s.reply(ctx, in, m)
}

// ownerReply records a message the owner sent by hand in the lead's thread,
// without its text, and leaves the lead to the owner.
func (s *Service) ownerReply(ctx context.Context, in channel.Inbound, m match) error {
	if err := s.campaigns.StopForLead(ctx, m.leadID, "owner_handled"); err != nil {
		return err
	}
	_, err := s.messages.Insert(ctx, message.Message{LeadID: m.leadID, Channel: s.fetcher.Name(),
		Direction: message.DirectionOut, To: in.To, From: in.From, Subject: in.Subject, Status: message.StatusSent,
		SentAt: in.ReceivedAt, ExternalID: in.ExternalID, InReplyTo: in.InReplyTo, Classification: "owner"})
	return err
}

// bounce stops the lead's sequence and suppresses the address that bounced:
// the To of the bot's message the report quotes. A lead left with no other
// address is disqualified.
func (s *Service) bounce(ctx context.Context, in channel.Inbound, m match) error {
	if err := s.campaigns.StopForLead(ctx, m.leadID, "bounced"); err != nil {
		return err
	}
	if bounced := m.thread.To; bounced != "" {
		err := s.guard.Suppress(ctx, safety.Suppression{Kind: "email", Value: bounced, Reason: "bounce",
			LeadID: m.leadID, SourceMessageID: m.thread.ID})
		if err != nil {
			return err
		}
		other, err := s.hasOtherAddress(ctx, m.leadID, bounced)
		if err != nil {
			return err
		}
		if !other {
			if err := s.setStage(ctx, m.leadID, leads.StageDisqualified, "bounce"); err != nil {
				return err
			}
		}
	}
	_, err := s.messages.Insert(ctx, inbound(in, m.leadID, s.fetcher.Name(), "bounce"))
	return err
}

func (s *Service) hasOtherAddress(ctx context.Context, leadID int64, address string) (bool, error) {
	ids, err := s.leads.Identities(ctx, leadID)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id.Kind == "email" && id.Normalized != leads.NormalizeEmail(address) {
			return true, nil
		}
	}
	return false, nil
}

// autoReply keeps the sequence running but moves the lead's scheduled steps
// a week later, past a typical absence.
func (s *Service) autoReply(ctx context.Context, in channel.Inbound, m match) error {
	msgs, err := s.messages.ListByLead(ctx, m.leadID)
	if err != nil {
		return err
	}
	for _, msg := range msgs {
		if msg.Status != message.StatusScheduled {
			continue
		}
		msg.ScheduledAt = msg.ScheduledAt.Add(autoReplyDelay)
		if err := s.messages.Update(ctx, msg); err != nil {
			return err
		}
	}
	_, err = s.messages.Insert(ctx, inbound(in, m.leadID, s.fetcher.Name(), "out_of_office"))
	return err
}

// reply stops the lead's sequence before anything else, so a slow or
// failing model can never let a follow-up go out, then stores the reply and
// queues its classification.
func (s *Service) reply(ctx context.Context, in channel.Inbound, m match) error {
	if err := s.campaigns.StopForLead(ctx, m.leadID, "replied"); err != nil {
		return err
	}
	if err := s.setStage(ctx, m.leadID, leads.StageReplied, "reply"); err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		id, err := s.messages.InsertTx(ctx, tx, inbound(in, m.leadID, s.fetcher.Name(), ""))
		if err != nil {
			return err
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.ReplyReceived, Channel: s.fetcher.Name(),
			LeadID: m.leadID, Result: actionlog.ResultSuccess, Detail: map[string]any{"message_id": id}})
		if err != nil {
			return err
		}
		_, err = s.jobs.EnqueueTx(ctx, tx, "inbox.classify", messagePayload{MessageID: id},
			jobs.DedupeKey("classify:"+strconv.FormatInt(id, 10)))
		return err
	})
}

// setStage moves the lead forward, leaving a lead that is already further
// along, or out of the pipeline, where it is.
func (s *Service) setStage(ctx context.Context, leadID int64, to leads.Stage, cause string) error {
	err := s.leads.SetStage(ctx, leadID, to, cause)
	if errors.Is(err, leads.ErrIllegalStage) {
		return nil
	}
	return err
}

// inbound is the stored form of a received message.
func inbound(in channel.Inbound, leadID int64, channelName, class string) message.Message {
	return message.Message{LeadID: leadID, Channel: channelName, Direction: message.DirectionIn, To: in.To,
		From: in.From, Subject: in.Subject, Body: in.Body, Status: message.StatusReceived, SentAt: in.ReceivedAt,
		ExternalID: in.ExternalID, InReplyTo: in.InReplyTo, Classification: class}
}
