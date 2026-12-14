// Package inbox reads replies to the bot's own email from every mailbox in
// the pool, matches each to a lead, stops the lead's sequence, classifies
// the reply and acts on it, and tells the pool what came back about each
// mailbox's sends. In a fleet it reads each browser network too.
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
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	// overlap re-reads the day before the cursor, so mail that reaches the
	// server late is not missed; already-stored messages are skipped.
	overlap        = 24 * time.Hour
	firstLookback  = 7 * 24 * time.Hour
	autoReplyDelay = 7 * 24 * time.Hour
)

// Fetcher is the channel the inbox reads the pool's mailboxes through.
type Fetcher interface {
	Name() string
	FetchMailbox(ctx context.Context, id int64, since time.Time) ([]channel.Inbound, error)
}

// Service is the inbox.
type Service struct {
	db        *sql.DB
	fetcher   Fetcher
	pool      *pool.Service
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
	signals   *signals.Store
	browsers  []channel.Fetcher // the browser networks inbox.browser reads

	// refreshMu serialises Refresh and RefreshMailbox: inbox.poll and
	// message.send both call them, and two at once could store the same
	// message twice.
	refreshMu sync.Mutex
}

// Option changes how a Service is built.
type Option func(*Service)

// WithFetcher makes inbox.browser read f, a browser network.
func WithFetcher(f channel.Fetcher) Option {
	return func(s *Service) { s.browsers = append(s.browsers, f) }
}

// New returns the inbox, reading the mailboxes of p through f.
func New(db *sql.DB, f Fetcher, p *pool.Service, ms *message.Store, ld *leads.Service, cs *campaign.Service,
	g *safety.Guard, ap *approval.Service, model llm.Client, st *settings.Store, n *notify.Notifier, q *jobs.Queue,
	l *actionlog.Log, c clock.Clock, opts ...Option) *Service {
	s := &Service{db: db, fetcher: f, pool: p, messages: ms, leads: ld, campaigns: cs, guard: g, approvals: ap,
		model: model, settings: st, notify: n, jobs: q, log: l, clock: c, signals: signals.New(db, l, c)}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Refresh reads every mailbox in the pool, paused ones included, as
// RefreshMailbox does. A mailbox that cannot be read is skipped and its
// error returned with the others', after the rest have been read.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	if on, err := s.channelOn(ctx, s.fetcher.Name()); err != nil || !on {
		return err
	}
	mailboxes, err := s.pool.List(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range mailboxes {
		if err := s.read(ctx, m); err != nil {
			errs = append(errs, fmt.Errorf("mailbox %d: %w", m.ID, err))
		}
	}
	return errors.Join(errs...)
}

// channelOn reports whether channel name is not disabled; the inbox reads
// nothing from it while it is.
func (s *Service) channelOn(ctx context.Context, name string) (bool, error) {
	state, err := s.guard.ChannelState(ctx, name)
	if err != nil {
		return false, err
	}
	return state.Status != "disabled", nil
}

// read reads mailbox m from a day before its cursor, or from a week ago the
// first time, processes every new message that belongs to a lead, raises the
// day's alert for the mail that belongs to none, then advances its cursor to
// the newest message read. A message whose processing fails stops the read
// before the alert and the cursor, so the next read sees it again.
func (s *Service) read(ctx context.Context, m pool.Mailbox) error {
	cursor := m.InboxCursorAt
	since := cursor.Add(-overlap)
	if cursor.IsZero() {
		since = s.clock.Now().Add(-firstLookback)
	}
	got, err := s.fetcher.FetchMailbox(ctx, m.ID, since)
	if err != nil {
		return fmt.Errorf("reading the inbox: %w", err)
	}
	newest, strangers := cursor, 0
	for _, in := range got {
		stranger, err := s.process(ctx, in)
		if err != nil {
			return fmt.Errorf("processing message %s: %w", in.ExternalID, err)
		}
		// The overlap fetches the day before the cursor again; those
		// messages were counted by the read that first saw them.
		if stranger && in.ReceivedAt.After(cursor) {
			strangers++
		}
		if in.ReceivedAt.After(newest) {
			newest = in.ReceivedAt
		}
	}
	if err := s.alertStrangers(ctx, m.Address, strangers); err != nil {
		return err
	}
	if newest.After(cursor) {
		if err := s.pool.SetInboxCursor(ctx, m.ID, newest); err != nil {
			return fmt.Errorf("advancing the inbox cursor: %w", err)
		}
	}
	return nil
}

// alertStrangers raises one alert a day for mailbox address when n messages
// in it belong to no lead. It counts them and repeats nothing from them.
func (s *Service) alertStrangers(ctx context.Context, address string, n int) error {
	if n == 0 {
		return nil
	}
	count := strconv.Itoa(n) + " messages arrived that belong"
	if n == 1 {
		count = "1 message arrived that belongs"
	}
	return s.notify.AlertDaily(ctx, notify.KindNeedsReview, "Mail at "+address+" matched no lead",
		count+" to no lead. Outreach did not keep them. Read them in your mail app.")
}

// process handles one fetched message and reports whether it is a stranger's:
// a person's message that belongs to no lead. Storing the message is the last
// step, and every step before it can be repeated, so a failure part way is
// finished by the next refresh instead of being skipped as already seen.
func (s *Service) process(ctx context.Context, in channel.Inbound) (stranger bool, err error) {
	// Without a Message-ID a message cannot be told apart from itself on the
	// next refresh, so it is left alone rather than handled on every poll.
	if in.ExternalID == "" {
		return false, nil
	}
	if _, seen, err := s.messages.FindByExternalID(ctx, in.ExternalID); err != nil || seen {
		return false, err
	}
	m, ok, err := s.match(ctx, in)
	if err != nil {
		return false, err
	}
	if !ok {
		return s.unmatched(ctx, in)
	}
	switch {
	case in.FromOwner:
		return false, s.ownerReply(ctx, s.fetcher.Name(), in, m.leadID)
	case in.Bounce:
		return false, s.bounce(ctx, in, m)
	case in.AutoReply && !isStop(in.Subject, in.Body):
		return false, s.autoReply(ctx, in, m)
	}
	// A stop, automatic or not, is a reply: storing it cancels the planned
	// steps, and inbox.classify honours it in code, never asking the model.
	return false, s.reply(ctx, s.fetcher.Name(), in, m.leadID)
}

// unmatched handles a message that belongs to no lead. An unsubscribe still
// puts its sender's address on the do-not-contact list, and it and a delivery
// report each raise an alert, kept to one while unread as every alert is.
// Neither alert repeats an address from the message, which may be a
// stranger's. Anything else is left alone, and unless it is an auto-reply or
// the owner's own it is reported as a stranger's, for read to count.
func (s *Service) unmatched(ctx context.Context, in channel.Inbound) (stranger bool, err error) {
	switch {
	case in.Bounce:
		mb, err := s.pool.Get(ctx, in.MailboxID)
		if err != nil {
			return false, err
		}
		return false, s.notify.Alert(ctx, notify.KindNeedsReview, "A delivery report matched no email the bot sent",
			"It reached the mailbox "+mb.Address+". Nothing was suppressed: open the report there to see "+
				"which address failed.", 0)
	// Without a valid sender there is no one to suppress, and Suppress would
	// fail the read at this message every time.
	case isUnsubscribe(in.Subject) && leads.NormalizeEmail(in.From) == "":
		return false, nil
	case isUnsubscribe(in.Subject):
		err := s.guard.Suppress(ctx, safety.Suppression{Kind: "email", Value: in.From, Reason: "stop"})
		if err != nil {
			return false, err
		}
		return false, s.notify.Alert(ctx, notify.KindNeedsReview, "Someone who is no lead unsubscribed",
			"Their address is on the do-not-contact list for good, so nothing will reach it.", 0)
	}
	return !in.AutoReply && !in.FromOwner, nil
}

// ownerReply records a message the owner sent by hand on channel name in the
// lead's thread, without its text, and leaves the lead to the owner.
func (s *Service) ownerReply(ctx context.Context, name string, in channel.Inbound, leadID int64) error {
	if err := s.campaigns.StopForLead(ctx, leadID, "owner_handled"); err != nil {
		return err
	}
	_, err := s.messages.Insert(ctx, message.Message{LeadID: leadID, MailboxID: in.MailboxID,
		Channel: name, Direction: message.DirectionOut, To: in.To, From: in.From, Subject: in.Subject,
		Status: message.StatusSent, SentAt: in.ReceivedAt, ExternalID: in.ExternalID, InReplyTo: in.InReplyTo,
		Classification: "owner"})
	return err
}

// bounce stops the lead's sequence and suppresses the address that bounced:
// the To of the bot's message the report quotes. A lead left with no other
// address is disqualified. The pool counts it against the mailbox that sent
// that message.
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
	if m.thread.ID != 0 {
		if err := s.recordBounce(ctx, in, m.thread); err != nil {
			return err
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
// failing model can never let a follow-up go out, then stores the reply,
// received on channel name, and queues its classification.
func (s *Service) reply(ctx context.Context, name string, in channel.Inbound, leadID int64) error {
	if err := s.campaigns.StopForLead(ctx, leadID, "replied"); err != nil {
		return err
	}
	if err := s.setStage(ctx, leadID, leads.StageReplied, "reply"); err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		id, err := s.messages.InsertTx(ctx, tx, inbound(in, leadID, name, ""))
		if err != nil {
			return err
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.ReplyReceived, Channel: name,
			LeadID: leadID, Result: actionlog.ResultSuccess, Detail: map[string]any{"message_id": id}})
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

// inbound is the stored form of a received message, kept with the mailbox
// it arrived at so the answer goes out from there.
func inbound(in channel.Inbound, leadID int64, channelName, class string) message.Message {
	return message.Message{LeadID: leadID, MailboxID: in.MailboxID, Channel: channelName,
		Direction: message.DirectionIn, To: in.To, From: in.From, Subject: in.Subject, Body: in.Body,
		Status: message.StatusReceived, SentAt: in.ReceivedAt, ExternalID: in.ExternalID, InReplyTo: in.InReplyTo,
		Classification: class}
}
