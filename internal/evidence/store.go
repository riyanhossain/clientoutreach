// Package evidence keeps quotes taken word for word from a lead's own site:
// what the lead does, who it serves, and what it needs. A stored quote is
// never changed or removed.
package evidence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Quote is one passage from the page at PageURL. BearsOn is "what", "who" or
// "need".
type Quote struct {
	ID, LeadID              int64
	Quote, PageURL, BearsOn string
	FoundAt                 time.Time
}

// Add stores q in tx, the caller's transaction. A repeat of the same lead,
// page and quote is a no-op. It refuses an empty quote or page address and an
// unknown BearsOn.
func Add(ctx context.Context, tx *sql.Tx, q Quote) error {
	switch {
	case strings.TrimSpace(q.Quote) == "":
		return errors.New("adding evidence: the quote is empty")
	case strings.TrimSpace(q.PageURL) == "":
		return errors.New("adding evidence: the page address is empty")
	case q.BearsOn != "what" && q.BearsOn != "who" && q.BearsOn != "need":
		return fmt.Errorf("adding evidence: bears on %q, not what, who or need", q.BearsOn)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO evidence (lead_id, quote, page_url, bears_on, found_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (lead_id, page_url, quote) DO NOTHING`,
		q.LeadID, q.Quote, q.PageURL, q.BearsOn, store.Ms(q.FoundAt))
	if err != nil {
		return fmt.Errorf("adding evidence for lead %d: %w", q.LeadID, err)
	}
	return nil
}

// ForLead returns leadID's quotes, oldest first.
func ForLead(ctx context.Context, db *sql.DB, leadID int64) ([]Quote, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, lead_id, quote, page_url, bears_on, found_at FROM evidence
		WHERE lead_id = ? ORDER BY found_at, id`, leadID)
	if err != nil {
		return nil, fmt.Errorf("listing evidence for lead %d: %w", leadID, err)
	}
	defer rows.Close()
	quotes := []Quote{}
	for rows.Next() {
		var q Quote
		var foundMs int64
		if err := rows.Scan(&q.ID, &q.LeadID, &q.Quote, &q.PageURL, &q.BearsOn, &foundMs); err != nil {
			return nil, fmt.Errorf("listing evidence for lead %d: %w", leadID, err)
		}
		q.FoundAt = store.FromMs(foundMs)
		quotes = append(quotes, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing evidence for lead %d: %w", leadID, err)
	}
	return quotes, nil
}
