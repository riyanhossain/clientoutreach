package fleet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// ErrFreeMailDomain is returned by Suppress for a free-mail domain such as
// gmail.com: unrelated people share it, so it is never suppressed whole.
var ErrFreeMailDomain = errors.New("a free-mail domain cannot be suppressed")

// Suppress adds e, an email address, a business domain or a person's handle
// on a network, to the shared do-not-contact list with its value
// normalised, and records suppression.added without the value. An entry
// already on the list is left as it is: added is false and nothing is
// recorded. Entries are permanent; nothing edits or removes one. An empty
// AgentID is the owner's own entry, for the whole install: an agent's client
// always fills in its own ID.
func (s *Store) Suppress(ctx context.Context, e fleetclient.Suppression) (added bool, err error) {
	if e.AgentID != "" && !validAgentID(e.AgentID) {
		return false, fmt.Errorf("suppressing for agent %q: %w", e.AgentID, ErrInvalid)
	}
	var value string
	switch e.Kind {
	case "email":
		value = leads.NormalizeEmail(e.Value)
	case "domain":
		value = leads.NormalizeDomain(e.Value)
		if leads.IsFreeMail(value) {
			return false, ErrFreeMailDomain
		}
	case "handle":
		value = normalizeHandle(e.Value)
	default:
		return false, fmt.Errorf("suppressing kind %q: %w", e.Kind, ErrInvalid)
	}
	if value == "" {
		return false, fmt.Errorf("suppressing %s: the value is not valid: %w", e.Kind, ErrInvalid)
	}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO suppressions (kind, value, reason, agent_id, created_at)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (kind, value) DO NOTHING`,
			e.Kind, value, e.Reason, e.AgentID, ms(s.clock.Now()))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		added = true
		// The value is left out: it may be a person's address or handle.
		return s.recordEvent(ctx, tx, "suppression.added", e.AgentID, map[string]any{"kind": e.Kind})
	})
	if err != nil {
		return false, fmt.Errorf("suppressing %s: %w", e.Kind, err)
	}
	return added, nil
}

// normalizeHandle returns a person's handle on a network in lower case
// without its leading "@", or "" when nothing is left or it contains spaces.
// It is the rule of the instance's handle identities, so an agent and the
// fleet name one person alike.
func normalizeHandle(s string) string {
	h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
	if h == "" || strings.ContainsFunc(h, unicode.IsSpace) {
		return ""
	}
	return h
}
