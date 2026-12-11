package leads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Identity kinds.
const (
	identityEmail  = "email"
	identityHandle = "handle"
	identityURL    = "url"
)

// ErrIdentityTaken is returned when an identity already belongs to another
// lead.
var ErrIdentityTaken = errors.New("identity belongs to another lead")

// errUnattended refuses an address no person reads (IsUnattended). It starts
// with "email" because the API shows it as that field's error.
var errUnattended = invalidError{msg: "email goes to a machine, a desk such as jobs@ or privacy@, " +
	"or a template placeholder, so no person would read it; use an address the business answers"}

// prepareIdentity trims i and sets its Normalized form by kind: an email
// address through NormalizeEmail, a url through NormalizeDomain, a handle in
// lower case without its leading "@".
func prepareIdentity(i Identity) (Identity, error) {
	i.Channel = strings.TrimSpace(i.Channel)
	i.Value = strings.TrimSpace(i.Value)
	if i.Channel == "" {
		return i, invalidf("%s identity has no channel", i.Kind)
	}
	switch i.Kind {
	case identityEmail:
		i.Normalized = NormalizeEmail(i.Value)
	case identityURL:
		i.Normalized = NormalizeDomain(i.Value)
	case identityHandle:
		i.Normalized = normalizeHandle(i.Value)
	default:
		return i, invalidf("identity kind %q is not email, handle or url", i.Kind)
	}
	// The value is left out: it may be a lead's email address.
	if i.Normalized == "" {
		return i, invalidf("%s identity is not valid", i.Kind)
	}
	if i.Kind == identityEmail && IsUnattended(i.Normalized) {
		return i, errUnattended
	}
	return i, nil
}

// dropped reports whether prepareIdentity refused i only because it is an
// unattended address a source found published. Such an address is left out
// and the lead kept, so the site check can still find a better one; one the
// owner typed is refused, so they hear why.
func dropped(i Identity, err error) bool {
	return i.Published && errors.Is(err, errUnattended)
}

// identityOwner returns the lead that holds i's normalised form on i's
// channel, or 0.
func identityOwner(ctx context.Context, tx *sql.Tx, i Identity) (int64, error) {
	return queryID(ctx, tx, `SELECT lead_id FROM lead_identities WHERE channel = ? AND normalized = ?`,
		i.Channel, i.Normalized)
}

// addIdentityTx stores the prepared identity i for leadID and reports whether
// it added a row: one the lead already has is left as it is, and one another
// lead has is ErrIdentityTaken.
func addIdentityTx(ctx context.Context, tx *sql.Tx, leadID int64, i Identity) (bool, error) {
	owner, err := identityOwner(ctx, tx, i)
	switch {
	case err != nil:
		return false, err
	case owner == leadID:
		return false, nil
	case owner != 0:
		return false, ErrIdentityTaken
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO lead_identities
		(lead_id, channel, kind, value, normalized, published) VALUES (?, ?, ?, ?, ?, ?)`,
		leadID, i.Channel, i.Kind, i.Value, i.Normalized, i.Published); err != nil {
		return false, fmt.Errorf("inserting identity: %w", err)
	}
	return true, nil
}

// AddIdentity adds i to lead i.LeadID, normalising it by kind. Adding one the
// lead already has, or a published address no person reads, does nothing;
// one that belongs to another lead returns ErrIdentityTaken.
func (s *Service) AddIdentity(ctx context.Context, i Identity) error {
	i, err := prepareIdentity(i)
	if dropped(i, err) {
		return nil
	}
	if err == nil {
		err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := addIdentityTx(ctx, tx, i.LeadID, i)
			return err
		})
	}
	if err != nil {
		return fmt.Errorf("adding identity to lead %d: %w", i.LeadID, err)
	}
	return nil
}

// Identities returns the identities of lead leadID in the order they were
// added.
func (s *Service) Identities(ctx context.Context, leadID int64) ([]Identity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, lead_id, channel, kind, value, normalized, published
		FROM lead_identities WHERE lead_id = ? ORDER BY id`, leadID)
	if err != nil {
		return nil, fmt.Errorf("listing identities of lead %d: %w", leadID, err)
	}
	defer rows.Close()

	ids := []Identity{}
	for rows.Next() {
		var i Identity
		if err := rows.Scan(&i.ID, &i.LeadID, &i.Channel, &i.Kind, &i.Value, &i.Normalized, &i.Published); err != nil {
			return nil, fmt.Errorf("listing identities of lead %d: %w", leadID, err)
		}
		ids = append(ids, i)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing identities of lead %d: %w", leadID, err)
	}
	return ids, nil
}

// FindByIdentity returns the lead holding value on channel. The caller knows
// the channel but not the identity's kind, so each stored kind is compared
// with value in that kind's own normal form; an address therefore never
// matches a site identity through its domain.
func (s *Service) FindByIdentity(ctx context.Context, channel, value string) (Lead, bool, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT lead_id FROM lead_identities
		WHERE channel = ? AND ((kind = 'email' AND normalized = ?)
			OR (kind = 'handle' AND normalized = ?)
			OR (kind = 'url' AND normalized = ?))
		ORDER BY id LIMIT 1`,
		channel, NormalizeEmail(value), normalizeHandle(value), urlForm(value)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Lead{}, false, nil
	}
	if err != nil {
		return Lead{}, false, fmt.Errorf("finding lead by identity on %s: %w", channel, err)
	}
	l, err := s.Get(ctx, id)
	return l, err == nil, err
}

// urlForm is value's url identity form, or "" for an email address, whose
// domain must not stand in for a site.
func urlForm(value string) string {
	if NormalizeEmail(value) != "" {
		return ""
	}
	return NormalizeDomain(value)
}
