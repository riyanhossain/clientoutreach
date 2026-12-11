package pool

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/mailcheck"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Domain is one row of mail_domains: the preflight of a domain that
// own_server mailboxes send from or, with no selector, CheckSender's result
// for a domain other mailboxes send from. Zero times are unset.
type Domain struct {
	Domain       string
	DKIMSelector string // the selector the owner typed for the domain's RSA key; "" for a sender check
	CheckedAt    time.Time
	DNSOK        bool
	Result       mailcheck.Result // each record's outcome at the last check
	TestSentAt   time.Time
	TestPassedAt time.Time // when the owner confirmed the test message arrived
}

// Domains returns every domain checked so far, by name.
func (s *Service) Domains(ctx context.Context) ([]Domain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT domain, dkim_selector, COALESCE(checked_at, 0), dns_ok, result_json,
		COALESCE(test_sent_at, 0), COALESCE(test_passed_at, 0) FROM mail_domains ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("listing mail domains: %w", err)
	}
	defer rows.Close()
	var out []Domain
	for rows.Next() {
		var d Domain
		var checkedAt, sentAt, passedAt int64
		var result string
		if err := rows.Scan(&d.Domain, &d.DKIMSelector, &checkedAt, &d.DNSOK, &result, &sentAt, &passedAt); err != nil {
			return nil, fmt.Errorf("listing mail domains: %w", err)
		}
		if err := json.Unmarshal([]byte(result), &d.Result); err != nil {
			return nil, fmt.Errorf("reading the preflight of %s: %w", d.Domain, err)
		}
		d.CheckedAt, d.TestSentAt, d.TestPassedAt = store.FromMs(checkedAt), store.FromMs(sentAt), store.FromMs(passedAt)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing mail domains: %w", err)
	}
	return out, nil
}

// HandlePreflight returns the mailbox.preflight job's handler. Its payload,
// {"domain", "dkim_selector"}, needs both. It checks the domain's DNS records
// against the owner's mail server with c and stores the result and the
// selector, keeping any test already sent or confirmed.
func (s *Service) HandlePreflight(c *mailcheck.Checker) jobs.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		var p struct {
			Domain       string `json:"domain"`
			DKIMSelector string `json:"dkim_selector"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return jobs.Permanent(fmt.Errorf("decoding mailbox.preflight payload: %w", err))
		}
		var srv settings.MailServer
		if err := s.settings.Get(ctx, "mail_server", &srv); err != nil {
			return err
		}
		res, err := c.Domain(ctx, p.Domain, p.DKIMSelector, srv.Host, srv.IPv4)
		if err != nil {
			return jobs.Permanent(fmt.Errorf("checking %s: %w", p.Domain, err))
		}
		result, err := json.Marshal(res)
		if err != nil {
			return fmt.Errorf("encoding the preflight of %s: %w", p.Domain, err)
		}
		return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO mail_domains (domain, dkim_selector, checked_at, dns_ok, result_json)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (domain) DO UPDATE SET dkim_selector = excluded.dkim_selector,
					checked_at = excluded.checked_at, dns_ok = excluded.dns_ok, result_json = excluded.result_json`,
				p.Domain, p.DKIMSelector, store.Ms(s.clock.Now()), res.OK(), string(result))
			if err != nil {
				return fmt.Errorf("storing the preflight of %s: %w", p.Domain, err)
			}
			_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.PreflightChecked, Channel: "email",
				Detail: map[string]any{"domain": p.Domain, "dns_ok": res.OK()}})
			return err
		})
	}
}

// CheckSender reads with c whether mailbox m's domain publishes SPF and
// DMARC records, when m is a gmail or other mailbox at a domain that is not
// a free-mail provider's, and keeps the result in mail_domains.result_json
// (architecture-r9 §8.1). It is a warning, never a gate: the row keeps
// dns_ok 0 and no selector, so it can never make an own_server mailbox
// Ready, and a domain that has an own_server preflight keeps it untouched.
// A lookup that fails keeps nothing and is returned.
func (s *Service) CheckSender(ctx context.Context, c *mailcheck.Checker, m Mailbox) error {
	if m.Way == "own_server" || leads.IsFreeMail(m.Domain) {
		return nil
	}
	spf, dmarc, err := c.Sender(ctx, m.Domain)
	if err != nil {
		return err
	}
	result, err := json.Marshal(mailcheck.Result{Checks: []mailcheck.Check{
		senderCheck(mailcheck.SPF, spf, "No SPF record for "+m.Domain+", so receivers cannot tell its provider may send for it."),
		senderCheck(mailcheck.DMARC, dmarc, "No DMARC record for "+m.Domain+", so receivers may treat its mail as suspect."),
	}})
	if err != nil {
		return fmt.Errorf("encoding the sender check of %s: %w", m.Domain, err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mail_domains (domain, dkim_selector, checked_at, dns_ok, result_json)
		VALUES (?, '', ?, 0, ?)
		ON CONFLICT (domain) DO UPDATE SET checked_at = excluded.checked_at, result_json = excluded.result_json
			WHERE mail_domains.dkim_selector = ''`, m.Domain, store.Ms(s.clock.Now()), string(result))
	if err != nil {
		return fmt.Errorf("storing the sender check of %s: %w", m.Domain, err)
	}
	return nil
}

func senderCheck(record string, found bool, problem string) mailcheck.Check {
	if found {
		problem = ""
	}
	return mailcheck.Check{Record: record, OK: found, Problem: problem}
}

// RecordTestSent notes that a preflight test message for domain has left.
// The domain must have been checked first. It records no action: the guard's
// Begin records preflight.test_sent with the send (architecture-fleet §13.3).
func (s *Service) RecordTestSent(ctx context.Context, domain string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mail_domains SET test_sent_at = ? WHERE domain = ?`,
		store.Ms(s.clock.Now()), domain)
	return updatedOne(res, err, domain, "Check the domain's records before sending a test.")
}

// ConfirmTest records the owner's word that the test message for domain
// arrived, which is the last step before its own_server mailboxes are Ready,
// so it needs a test sent first.
func (s *Service) ConfirmTest(ctx context.Context, domain string) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE mail_domains SET test_passed_at = ?
			WHERE domain = ? AND test_sent_at IS NOT NULL`, store.Ms(s.clock.Now()), domain)
		if err := updatedOne(res, err, domain, "Send a test message before confirming it arrived."); err != nil {
			return err
		}
		_, err = s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.PreflightTestConfirmed, Channel: "email",
			Detail: map[string]any{"domain": domain}})
		return err
	})
}

// updatedOne checks an UPDATE of domain's preflight. One that matched no row
// is missing, in the owner's words.
func updatedOne(res sql.Result, err error, domain, missing string) error {
	if err != nil {
		return fmt.Errorf("updating the preflight of %s: %w", domain, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("updating the preflight of %s: %w", domain, err)
	}
	if n == 0 {
		return errors.New(missing)
	}
	return nil
}
