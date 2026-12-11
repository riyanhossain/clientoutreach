package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Match is how sure Suppressed is that a send would reach someone on the
// do-not-contact list.
type Match string

// Suppressed's answers.
const (
	MatchNone     Match = "none"
	MatchExact    Match = "exact"
	MatchPossible Match = "possible"
)

// Suppression is one do-not-contact entry. Kind is "email", "domain", "lead"
// or "handle". A "lead" entry names its lead by LeadID, which becomes its
// Value. For the other kinds LeadID and SourceMessageID say where the entry
// came from, 0 for nowhere.
type Suppression struct {
	Kind, Value, Reason     string
	LeadID, SourceMessageID int64
}

// ErrFreeMailDomain is returned by Suppress for a free-mail domain such as
// gmail.com: unrelated people share it, so it is never suppressed whole.
var ErrFreeMailDomain = errors.New("a free-mail domain cannot be suppressed")

// Suppress adds s to the do-not-contact list with its value normalised, and
// records suppression.added. An entry already on the list is left as it is
// and records nothing. Entries are permanent; nothing removes one. In a
// fleet, an email or domain entry then goes to the fleet's shared list too;
// one the fleet misses is sent by SyncFleet.
func (g *Guard) Suppress(ctx context.Context, s Suppression) error {
	value, err := g.addSuppression(ctx, s)
	if err != nil {
		return err
	}
	g.shareSuppression(ctx, s.Kind, value, s.Reason)
	return nil
}

// addSuppression is Suppress without the fleet, for an entry the fleet
// already has. It returns the value as stored.
func (g *Guard) addSuppression(ctx context.Context, s Suppression) (string, error) {
	value, err := normalizeSuppression(s)
	if err != nil {
		return "", fmt.Errorf("suppressing %s: %w", s.Kind, err)
	}
	err = store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO suppressions
			(kind, value, reason, lead_id, source_message_id, created_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (kind, value) DO NOTHING`,
			s.Kind, value, s.Reason, nullID(s.LeadID), nullID(s.SourceMessageID), store.Ms(g.clock.Now()))
		if err != nil {
			return err
		}
		added, err := res.RowsAffected()
		if err != nil || added == 0 {
			return err
		}
		// The value is left out: it may be a person's email address.
		_, err = g.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.SuppressionAdded, LeadID: s.LeadID,
			Reason: s.Reason, Detail: map[string]any{"kind": s.Kind}})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("suppressing %s: %w", s.Kind, err)
	}
	return value, nil
}

// normalizeSuppression returns s's value in the form Suppressed compares.
func normalizeSuppression(s Suppression) (string, error) {
	var value string
	switch s.Kind {
	case "email":
		value = leads.NormalizeEmail(s.Value)
	case "domain":
		value = leads.NormalizeDomain(s.Value)
		if leads.IsFreeMail(value) {
			return "", ErrFreeMailDomain
		}
	case "lead":
		if s.LeadID > 0 {
			value = strconv.FormatInt(s.LeadID, 10)
		}
	case "handle":
		value = normalizeHandle(s.Value)
	default:
		return "", fmt.Errorf("unknown kind %q", s.Kind)
	}
	if strings.TrimSpace(value) == "" {
		return "", errors.New("the value is not valid for its kind")
	}
	return value, nil
}

// normalizeHandle returns a social handle in lower case without its leading
// "@". A handle entry carries no channel, so it matches that handle on every
// channel: blocking too much is the safe side for a do-not-contact list.
func normalizeHandle(s string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
}

// nullID stores the "none" id 0 as NULL.
func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// Suppressed reports whether a send to the address to for lead leadID would
// reach someone on the do-not-contact list. It is exact when the lead is at
// do_not_contact, the lead is suppressed, to is suppressed as an address or
// a handle, or to's domain is. It is possible when the lead's own website domain is suppressed but to
// is at another domain, or when another lead with the same name, ignoring
// case, in the same country is at do_not_contact or suppressed.
func (g *Guard) Suppressed(ctx context.Context, leadID int64, to string) (Match, error) {
	l, err := g.lead(ctx, leadID)
	if err != nil {
		return "", err
	}
	return g.suppressed(ctx, l, to)
}

func (g *Guard) suppressed(ctx context.Context, l leadInfo, to string) (Match, error) {
	if l.stage == string(leads.StageDoNotContact) {
		return MatchExact, nil
	}
	email := leads.NormalizeEmail(to)
	// An address NormalizeEmail refuses (one stored under an older, looser
	// rule) cannot be compared with the list, so it fails closed. A handle
	// has "@" only at its start.
	if email == "" && strings.Contains(strings.TrimPrefix(strings.TrimSpace(to), "@"), "@") {
		return MatchExact, nil
	}
	_, domain, _ := strings.Cut(email, "@")
	var exact bool
	err := g.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM suppressions
		WHERE (kind = 'lead' AND value = ?) OR (kind = 'email' AND value = ?) OR (kind = 'domain' AND value = ?)
			OR (kind = 'handle' AND value = ?))`,
		strconv.FormatInt(l.id, 10), email, domain, normalizeHandle(to)).Scan(&exact)
	if err != nil {
		return "", fmt.Errorf("checking suppressions for lead %d: %w", l.id, err)
	}
	if exact {
		return MatchExact, nil
	}
	possible, err := g.possible(ctx, l)
	if err != nil || !possible {
		return MatchNone, err
	}
	return MatchPossible, nil
}

// possible reports whether lead l may be the same business or person as one
// on the do-not-contact list. An exact match has already been ruled out, so a
// suppressed website domain means the address is somewhere else.
func (g *Guard) possible(ctx context.Context, l leadInfo) (bool, error) {
	var siteSuppressed bool
	err := g.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM suppressions WHERE kind = 'domain' AND value = ?)`, l.domain).
		Scan(&siteSuppressed)
	if err != nil {
		return false, fmt.Errorf("checking the website domain of lead %d: %w", l.id, err)
	}
	if siteSuppressed {
		return true, nil
	}
	// SQLite folds case only for ASCII, so names are compared here instead.
	rows, err := g.db.QueryContext(ctx, `SELECT name FROM leads
		WHERE country = ? AND id != ? AND (stage = 'do_not_contact' OR EXISTS (
			SELECT 1 FROM suppressions WHERE kind = 'lead' AND value = CAST(leads.id AS TEXT)))`,
		l.country, l.id)
	if err != nil {
		return false, fmt.Errorf("finding suppressed leads like lead %d: %w", l.id, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, fmt.Errorf("finding suppressed leads like lead %d: %w", l.id, err)
		}
		if strings.EqualFold(name, l.name) {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("finding suppressed leads like lead %d: %w", l.id, err)
	}
	return false, nil
}
