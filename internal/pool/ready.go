package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Sendable returns the mailboxes that may send now, oldest first: those
// neither paused nor removed, and Ready.
func (s *Service) Sendable(ctx context.Context) ([]Mailbox, error) {
	ok, err := s.query(ctx, `SELECT `+columns+` FROM mailboxes WHERE status = 'ok' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var sendable []Mailbox
	for _, m := range ok {
		ready, _, err := s.ready(ctx, m)
		if err != nil {
			return nil, err
		}
		if ready {
			sendable = append(sendable, m)
		}
	}
	return sendable, nil
}

// Ready reports whether mailbox id's setup lets it send and, when it does
// not, why in the owner's words. Gmail and other mailboxes are always ready.
// An own_server mailbox is ready once its domain has passed the DNS check and
// the owner has confirmed the test message arrived. Pauses are not Ready's
// concern; Sendable checks both.
func (s *Service) Ready(ctx context.Context, id int64) (bool, string, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return false, "", err
	}
	return s.ready(ctx, m)
}

func (s *Service) ready(ctx context.Context, m Mailbox) (bool, string, error) {
	if m.Way != "own_server" {
		return true, "", nil
	}
	var dnsOK, testPassed bool
	err := s.db.QueryRowContext(ctx, `SELECT dns_ok, test_passed_at IS NOT NULL FROM mail_domains WHERE domain = ?`,
		m.Domain).Scan(&dnsOK, &testPassed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, "Its domain has not been checked yet.", nil
	case err != nil:
		return false, "", fmt.Errorf("reading the preflight of %s: %w", m.Domain, err)
	case !dnsOK:
		return false, "Its domain's DNS records did not pass the check.", nil
	case !testPassed:
		return false, "You have not confirmed that a test message arrived.", nil
	}
	return true, "", nil
}
