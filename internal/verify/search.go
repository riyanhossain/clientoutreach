package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	cacheFor      = 30 * 24 * time.Hour
	searchTimeout = 30 * time.Second
	maxResults    = 10 // kept of one query's results
)

// searchLead asks about the lead, its name with its city first, and sets
// the search signals. Search is optional: the first query that fails, times
// out or finds nothing ends it, and it is never retried.
func (s *Service) searchLead(ctx context.Context, lead leads.Lead, rd *reading) error {
	for _, q := range queries(lead) {
		results, err := s.search(ctx, q)
		if err != nil {
			return err
		}
		if len(results) == 0 {
			break
		}
		for _, r := range results {
			if !slices.ContainsFunc(rd.results, func(k Result) bool { return k.URL == r.URL }) {
				rd.results = append(rd.results, r)
			}
		}
	}
	rd.sources = append(rd.sources, rd.results...)
	rd.signals.Search = "unavailable"
	if len(rd.results) > 0 {
		rd.signals.Search = "ok"
	}
	name := businessName(lead.Name)
	for _, r := range rd.results {
		d := leads.NormalizeDomain(r.URL)
		own := lead.Domain != "" && (d == lead.Domain || strings.HasSuffix(d, "."+lead.Domain))
		rd.signals.DomainInResults = rd.signals.DomainInResults || own
		text := r.Title + ". " + r.Snippet
		if rd.signals.ResultClosed == "" && (own || has(words(text), name)) {
			rd.signals.ResultClosed = closedSentence(text)
		}
	}
	return nil
}

// queries are the lead's searches: its name with its city, then its domain,
// two of the three a lead may have. No word holding "@" is kept, so an email
// address never reaches a search engine.
func queries(l leads.Lead) []string {
	var out []string
	for _, q := range []string{l.Name + " " + l.City, l.Domain} {
		f := slices.DeleteFunc(strings.Fields(q), func(w string) bool { return strings.Contains(w, "@") })
		if q := strings.Join(f, " "); q != "" && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	return out
}

// search answers query from web_searches when the answer there is younger
// than 30 days, and otherwise asks the Searcher and keeps what it finds. A
// search that fails, times out or finds nothing gives no results: only a
// database error is returned.
func (s *Service) search(ctx context.Context, query string) ([]Result, error) {
	var body string
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT results_json, searched_at FROM web_searches WHERE query = ?`, query).
		Scan(&body, &at)
	switch {
	case err == nil && s.clock.Now().Sub(store.FromMs(at)) < cacheFor:
		var results []Result
		if err := json.Unmarshal([]byte(body), &results); err != nil {
			return nil, fmt.Errorf("reading a kept search: %w", err)
		}
		return results, nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("reading a kept search: %w", err)
	}

	searchCtx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	results, err := s.searcher.Search(searchCtx, query)
	if err != nil || len(results) == 0 {
		return nil, nil
	}
	results = results[:min(len(results), maxResults)]
	b, err := json.Marshal(results)
	if err != nil {
		return nil, fmt.Errorf("encoding search results: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO web_searches (query, results_json, searched_at) VALUES (?, ?, ?)
		ON CONFLICT (query) DO UPDATE SET results_json = excluded.results_json, searched_at = excluded.searched_at`,
		query, string(b), store.Ms(s.clock.Now())); err != nil {
		return nil, fmt.Errorf("keeping search results: %w", err)
	}
	return results, nil
}
