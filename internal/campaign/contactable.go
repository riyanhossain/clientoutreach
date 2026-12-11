package campaign

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The reasons Contactable gives when a lead has no address a first email may
// go to, in the order it checks them.
const (
	reasonDoNotContact = "do_not_contact"
	reasonNoAddress    = "no_address"
	reasonUnattended   = "unattended_address"
	reasonNoMailServer = "no_mail_server"
	reasonNotChecked   = "not_checked"
)

const (
	// How long DNS's answer for a recipient domain is trusted. A no is asked
	// again sooner, since a lapsed domain may be renewed.
	yesKeptFor = 30 * 24 * time.Hour
	noKeptFor  = 7 * 24 * time.Hour

	// lookupsPerRun bounds the DNS lookups of one campaign.enroll run.
	lookupsPerRun = 50
)

// WithRecipientCheck makes the enrol job ask c whether its candidates'
// domains receive mail, and Contactable refuse an address at a domain without
// a fresh yes. Without it no domain is checked.
func WithRecipientCheck(c *mailcheck.Checker) Option {
	return func(s *Service) { s.recipients = c }
}

// Contactable returns the addresses of lead leadID a first email may go to:
// its email identities that are attended and at a domain known to receive
// mail, provided none of its addresses is on the do-not-contact list, even
// possibly. With none, reason says why, as the first of the checks above
// that left nothing: "do_not_contact", "no_address", "unattended_address",
// "no_mail_server" or "not_checked". It reads only the database; the enrol
// job does the lookups.
func (s *Service) Contactable(ctx context.Context, leadID int64) (addresses []string, reason string, err error) {
	c, err := s.contactable(ctx, leadID)
	return c.addresses, c.reason, err
}

// contact is Contactable's answer, with the domains of the lead's attended
// addresses that have no fresh answer.
type contact struct {
	addresses []string
	reason    string
	unchecked []string
}

func (s *Service) contactable(ctx context.Context, leadID int64) (contact, error) {
	ids, err := s.leads.Identities(ctx, leadID)
	if err != nil {
		return contact{}, err
	}
	var emails []leads.Identity
	for _, id := range ids {
		if id.Kind != "email" {
			continue
		}
		m, err := s.guard.Suppressed(ctx, leadID, id.Value)
		if err != nil {
			return contact{}, err
		}
		if m != safety.MatchNone {
			return contact{reason: reasonDoNotContact}, nil
		}
		emails = append(emails, id)
	}
	var c contact
	attended := 0
	for _, id := range emails {
		if leads.IsUnattended(id.Value) {
			continue
		}
		attended++
		_, domain, _ := strings.Cut(id.Normalized, "@")
		receives, known, err := s.receives(ctx, domain)
		switch {
		case err != nil:
			return contact{}, err
		case receives:
			c.addresses = append(c.addresses, id.Value)
		case !known && !slices.Contains(c.unchecked, domain):
			c.unchecked = append(c.unchecked, domain)
		}
	}
	switch {
	case len(c.addresses) > 0:
	case len(emails) == 0:
		c.reason = reasonNoAddress
	case attended == 0:
		c.reason = reasonUnattended
	case len(c.unchecked) == 0:
		c.reason = reasonNoMailServer
	default:
		c.reason = reasonNotChecked
	}
	return c, nil
}

// receives reports whether domain receives mail, and known whether a fresh
// answer says so either way. Free-mail domains receive mail without a lookup.
func (s *Service) receives(ctx context.Context, domain string) (receives, known bool, err error) {
	if s.recipients == nil || leads.IsFreeMail(domain) {
		return true, true, nil
	}
	now := s.clock.Now()
	err = s.db.QueryRowContext(ctx, `SELECT receives_mail FROM recipient_domains
		WHERE domain = ? AND checked_at > iif(receives_mail, ?, ?)`,
		domain, store.Ms(now.Add(-yesKeptFor)), store.Ms(now.Add(-noKeptFor))).Scan(&receives)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("reading whether %s receives mail: %w", domain, err)
	}
	return receives, true, nil
}

// lookUp asks DNS whether each of domains receives mail, while the run has
// lookups left, and keeps each definite answer. A lookup that failed keeps
// nothing: its lead waits for a later run.
func (s *Service) lookUp(ctx context.Context, domains []string, left *int) error {
	for _, domain := range domains {
		if *left == 0 {
			return nil
		}
		*left--
		receives, err := s.recipients.Receives(ctx, domain)
		if err != nil {
			continue
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO recipient_domains (domain, receives_mail, checked_at)
			VALUES (?, ?, ?) ON CONFLICT (domain) DO UPDATE SET
				receives_mail = excluded.receives_mail, checked_at = excluded.checked_at`,
			domain, receives, store.Ms(s.clock.Now()))
		if err != nil {
			return fmt.Errorf("keeping whether %s receives mail: %w", domain, err)
		}
	}
	return nil
}
