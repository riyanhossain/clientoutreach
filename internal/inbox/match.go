package inbox

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// match is the lead a fetched message belongs to.
type match struct {
	leadID int64
	// thread is the bot's message the fetched one answers, when it was
	// matched by its thread headers; otherwise the zero Message.
	thread message.Message
}

// match finds the lead a message belongs to, first match wins: its thread
// headers name one of the bot's messages; its sender is one of a lead's
// email addresses; its sender's domain, unless free-mail, is the domain of
// a lead the bot has sent to. A message that matches none is not ours.
func (s *Service) match(ctx context.Context, in channel.Inbound) (match, bool, error) {
	for _, id := range append([]string{in.InReplyTo}, in.References...) {
		m, ok, err := s.botMessage(ctx, id)
		if err != nil {
			return match{}, false, err
		}
		if ok {
			return match{leadID: m.LeadID, thread: m}, true, nil
		}
	}
	lead, ok, err := s.leads.FindByIdentity(ctx, "email", in.From)
	if err != nil || ok {
		return match{leadID: lead.ID}, ok, err
	}
	return s.matchDomain(ctx, in.From)
}

// matchDomain finds the lead most recently sent to at the domain of from.
func (s *Service) matchDomain(ctx context.Context, from string) (match, bool, error) {
	_, domain, _ := strings.Cut(leads.NormalizeEmail(from), "@")
	domain = leads.NormalizeDomain(domain)
	if domain == "" || leads.IsFreeMail(domain) {
		return match{}, false, nil
	}
	var leadID int64
	err := s.db.QueryRowContext(ctx, `SELECT l.id FROM leads l JOIN messages m ON m.lead_id = l.id
		WHERE l.domain = ? AND m.direction = 'out' AND m.status = 'sent'
		ORDER BY m.sent_at DESC, m.id DESC LIMIT 1`, domain).Scan(&leadID)
	if errors.Is(err, sql.ErrNoRows) {
		return match{}, false, nil
	}
	if err != nil {
		return match{}, false, err
	}
	return match{leadID: leadID}, true, nil
}

// botMessage returns the outbound message the channel knows by id.
func (s *Service) botMessage(ctx context.Context, id string) (message.Message, bool, error) {
	m, ok, err := s.messages.FindByExternalID(ctx, id)
	if err != nil || !ok || m.Direction != message.DirectionOut {
		return message.Message{}, false, err
	}
	return m, true, nil
}

// IsBotThread reports whether any of messageIDs is an outbound message the
// bot stored, which makes the thread one the bot started. The email channel
// reads the owner's sent mail only in such threads; on a database error it
// answers false, reading less rather than more of the owner's mail.
func (s *Service) IsBotThread(ctx context.Context, messageIDs []string) bool {
	for _, id := range messageIDs {
		if _, ok, err := s.botMessage(ctx, id); err == nil && ok {
			return true
		}
	}
	return false
}
