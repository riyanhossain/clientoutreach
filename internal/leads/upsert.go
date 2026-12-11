package leads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The rule that matched a NewLead to a stored lead, recorded in lead.merged.
const (
	ruleSourceRef = "source_ref"
	ruleIdentity  = "identity"
	ruleDomain    = "domain"
)

// Upsert stores n as a lead, or merges it into the lead it duplicates, and
// reports whether it created one. A stored lead matches when it has the same
// Source and SourceRef; else when it has any of n's identities; else, for a
// business with a website, when it is a business at the same domain, unless
// that is a free-mail domain or a shared platform such as facebook.com.
//
// An address no person reads (IsUnattended) is never stored. When a source
// found it published, it is left out and the lead kept; when the owner gave
// it, Upsert refuses the lead with an error that starts with "email".
//
// A new lead starts at found and records lead.found. A match gains n's new
// identities and fills its empty fields without overwriting any, and records
// lead.merged with the rule in Detail. Finding the same Source and SourceRef
// again with nothing new changes and records nothing, so sources can re-fetch
// freely. An identity that already belongs to a different lead is left with
// it: joining two stored leads is the owner's decision.
func (s *Service) Upsert(ctx context.Context, n NewLead) (Lead, bool, error) {
	n, domain, err := prepare(n)
	if err != nil {
		return Lead{}, false, fmt.Errorf("upserting lead from %s: %w", n.Source, err)
	}
	var l Lead
	var created bool
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		id, rule, err := findMatch(ctx, tx, n, domain)
		if err != nil {
			return err
		}
		if id == 0 {
			created = true
			l, err = s.create(ctx, tx, n, domain)
			return err
		}
		l, err = s.merge(ctx, tx, id, rule, n, domain)
		return err
	})
	if err != nil {
		return Lead{}, false, fmt.Errorf("upserting lead from %s: %w", n.Source, err)
	}
	return l, created, nil
}

// prepare trims and checks n, normalises its identities into a new slice,
// and returns the website's domain.
func prepare(n NewLead) (NewLead, string, error) {
	n.Kind = strings.TrimSpace(n.Kind)
	n.Name = strings.TrimSpace(n.Name)
	n.Website = strings.TrimSpace(n.Website)
	n.Country = strings.ToUpper(strings.TrimSpace(n.Country))
	n.City = strings.TrimSpace(n.City)
	n.Segment = strings.TrimSpace(n.Segment)
	n.Source = strings.TrimSpace(n.Source)
	n.SourceRef = strings.TrimSpace(n.SourceRef)

	if n.Kind != kindBusiness && n.Kind != kindPerson {
		return n, "", invalidf("kind %q is not business or person", n.Kind)
	}
	if n.Name == "" {
		return n, "", invalidf("name is empty")
	}
	if !validCountry(n.Country) {
		return n, "", invalidf("country %q is not a two-letter ISO code", n.Country)
	}
	domain := NormalizeDomain(n.Website)
	if n.Website != "" && domain == "" {
		return n, "", invalidf("website %q is not a web address", n.Website)
	}
	ids := make([]Identity, 0, len(n.Identities))
	for _, i := range n.Identities {
		i, err := prepareIdentity(i)
		if dropped(i, err) {
			continue
		}
		if err != nil {
			return n, "", err
		}
		ids = append(ids, i)
	}
	n.Identities = ids
	// (source, source_ref) is unique, so an empty ref would merge every lead
	// from the source into one.
	if n.Source == "" || n.SourceRef == "" {
		return n, "", invalidf("source and source_ref are required")
	}
	return n, domain, nil
}

func validCountry(c string) bool {
	return c == "" || len(c) == 2 && c[0] >= 'A' && c[0] <= 'Z' && c[1] >= 'A' && c[1] <= 'Z'
}

// findMatch returns the id of the stored lead n duplicates and the rule that
// found it, or 0 when there is none.
func findMatch(ctx context.Context, tx *sql.Tx, n NewLead, domain string) (int64, string, error) {
	id, err := queryID(ctx, tx, `SELECT id FROM leads WHERE source = ? AND source_ref = ?`, n.Source, n.SourceRef)
	if id != 0 || err != nil {
		return id, ruleSourceRef, err
	}
	for _, i := range n.Identities {
		id, err := identityOwner(ctx, tx, i)
		if id != 0 || err != nil {
			return id, ruleIdentity, err
		}
	}
	if n.Kind == kindBusiness && domain != "" && !IsFreeMail(domain) && !sharedPlatform(domain) {
		id, err := queryID(ctx, tx, `SELECT id FROM leads WHERE kind = ? AND domain = ? ORDER BY id LIMIT 1`,
			kindBusiness, domain)
		return id, ruleDomain, err
	}
	return 0, "", nil
}

// queryID runs a query for one id and returns 0 when there is no row.
func queryID(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("finding lead: %w", err)
	}
	return id, nil
}

func (s *Service) create(ctx context.Context, tx *sql.Tx, n NewLead, domain string) (Lead, error) {
	now := store.Ms(s.clock.Now())
	res, err := tx.ExecContext(ctx, `INSERT INTO leads
		(kind, name, website, domain, country, city, segment, stage, score, score_reason, source, source_ref,
		 created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, '', ?, ?, ?, ?)`,
		n.Kind, n.Name, n.Website, domain, n.Country, n.City, n.Segment, string(StageFound),
		n.Source, n.SourceRef, now, now)
	if err != nil {
		return Lead{}, fmt.Errorf("inserting lead: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Lead{}, fmt.Errorf("inserting lead: reading id: %w", err)
	}
	for _, i := range n.Identities {
		if _, err := addIdentityTx(ctx, tx, id, i); err != nil {
			return Lead{}, err
		}
	}
	if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type:   actionlog.LeadFound,
		LeadID: id,
		Detail: map[string]any{"source": n.Source},
	}); err != nil {
		return Lead{}, err
	}
	return getLead(ctx, tx, id)
}

func (s *Service) merge(ctx context.Context, tx *sql.Tx, id int64, rule string, n NewLead, domain string) (Lead, error) {
	l, err := getLead(ctx, tx, id)
	if err != nil {
		return Lead{}, err
	}
	changed := false
	if l.Website == "" && n.Website != "" {
		l.Website, l.Domain = n.Website, domain
		changed = true
	}
	for _, f := range []struct {
		field *string
		value string
	}{
		{&l.Name, n.Name}, {&l.Country, n.Country}, {&l.City, n.City}, {&l.Segment, n.Segment},
	} {
		if *f.field == "" && f.value != "" {
			*f.field = f.value
			changed = true
		}
	}
	for _, i := range n.Identities {
		added, err := addIdentityTx(ctx, tx, id, i)
		if errors.Is(err, ErrIdentityTaken) {
			continue
		}
		if err != nil {
			return Lead{}, err
		}
		changed = changed || added
	}
	if rule == ruleSourceRef && !changed {
		return l, nil
	}

	if _, err := tx.ExecContext(ctx, `UPDATE leads
		SET name = ?, website = ?, domain = ?, country = ?, city = ?, segment = ?, updated_at = ? WHERE id = ?`,
		l.Name, l.Website, l.Domain, l.Country, l.City, l.Segment, store.Ms(s.clock.Now()), id); err != nil {
		return Lead{}, fmt.Errorf("updating lead %d: %w", id, err)
	}
	// Detail carries the source but not source_ref: for CSV rows the ref is an
	// email address, which the log must not hold.
	if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
		Type:   actionlog.LeadMerged,
		LeadID: id,
		Detail: map[string]any{"rule": rule, "source": n.Source},
	}); err != nil {
		return Lead{}, err
	}
	return getLead(ctx, tx, id)
}
