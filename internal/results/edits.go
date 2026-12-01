package results

import (
	"context"
	"fmt"
	"time"
)

// Edit is one message as the model wrote it and as the owner sent it.
type Edit struct{ Drafted, Edited string }

// Edits returns the owner's approved edits of campaignID's stepNo in
// [from, to), newest first, at most limit (negative for all). Only
// owner-approved edits are returned: rejected drafts were never sent.
func (s *Service) Edits(ctx context.Context, campaignID int64, stepNo int, from, to time.Time, limit int) ([]Edit, error) {
	if limit == 0 {
		return nil, nil
	}
	f, t := s.window(from, to)
	rows, err := s.db.QueryContext(ctx, `SELECT m.original_body, m.body
	FROM actions a
	JOIN approval_messages am ON am.item_id = json_extract(a.detail_json, '$.item_id')
	JOIN messages m ON m.id = am.message_id
	WHERE a.type = 'approval.approved'
		AND COALESCE(json_extract(a.detail_json, '$.cause'), '') != 'trusted'
		AND a.at >= ? AND a.at < ?
		AND a.campaign_id = ?
		AND m.step_no = ?
		AND m.original_body IS NOT NULL
	ORDER BY a.at DESC, a.id DESC, m.id DESC
	LIMIT ?`, f, t, campaignID, stepNo, limit)
	if err != nil {
		return nil, fmt.Errorf("reading step edits: %w", err)
	}
	defer rows.Close()
	var out []Edit
	for rows.Next() {
		var e Edit
		if err := rows.Scan(&e.Drafted, &e.Edited); err != nil {
			return nil, fmt.Errorf("reading step edits: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading step edits: %w", err)
	}
	return out, nil
}
