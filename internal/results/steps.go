package results

import (
	"context"
	"fmt"
)

// StepCount is what one step of a campaign earned over all time.
type StepCount struct {
	StepNo, Sent, Replied, Positive int
}

// stepsSQL counts, for each step of campaign ?1, its sends and the replies
// that answered it. An enrolment's reply is its lead's first inbound message
// by a person at or after the enrolment's first send, and it answers the
// newest step sent at or before it arrived (an inbound sent_at is when it
// was received). Positive is as armSQL counts it.
const stepsSQL = `WITH e AS (
	SELECT e.id, e.lead_id,
		(SELECT MIN(m.sent_at) FROM messages m
			WHERE m.enrollment_id = e.id AND m.direction = 'out' AND m.status = 'sent') AS first_at
	FROM enrollments e WHERE e.campaign_id = ?1
), r AS (
	SELECT e.id, e.lead_id, e.first_at,
		(SELECT MIN(m.sent_at) FROM messages m WHERE m.lead_id = e.lead_id AND m.direction = 'in'
			AND m.sent_at >= e.first_at AND m.classification IN ` + replyClasses + `) AS reply_at
	FROM e WHERE e.first_at IS NOT NULL
), s AS (
	SELECT r.lead_id, r.first_at,
		(SELECT m.step_no FROM messages m WHERE m.enrollment_id = r.id AND m.direction = 'out'
			AND m.status = 'sent' AND m.sent_at <= r.reply_at
			ORDER BY m.sent_at DESC, m.step_no DESC LIMIT 1) AS step_no
	FROM r WHERE r.reply_at IS NOT NULL
)
SELECT cs.step_no,
	(SELECT COUNT(*) FROM messages m JOIN enrollments e ON e.id = m.enrollment_id
		WHERE e.campaign_id = ?1 AND m.direction = 'out' AND m.status = 'sent' AND m.step_no = cs.step_no),
	(SELECT COUNT(*) FROM s WHERE s.step_no = cs.step_no),
	(SELECT COUNT(*) FROM s WHERE s.step_no = cs.step_no AND (
		EXISTS (SELECT 1 FROM messages m WHERE m.lead_id = s.lead_id AND m.direction = 'in'
			AND m.sent_at >= s.first_at AND m.classification = 'interested')
		OR (SELECT stage FROM leads WHERE id = s.lead_id) IN ` + positiveStages + `))
FROM campaign_steps cs WHERE cs.campaign_id = ?1 ORDER BY cs.step_no`

// Steps returns one count for each step of campaignID, in step order, also
// for a step with nothing sent.
func (s *Service) Steps(ctx context.Context, campaignID int64) ([]StepCount, error) {
	rows, err := s.db.QueryContext(ctx, stepsSQL, campaignID)
	if err != nil {
		return nil, fmt.Errorf("counting steps of campaign %d: %w", campaignID, err)
	}
	defer rows.Close()
	var out []StepCount
	for rows.Next() {
		var c StepCount
		if err := rows.Scan(&c.StepNo, &c.Sent, &c.Replied, &c.Positive); err != nil {
			return nil, fmt.Errorf("counting steps of campaign %d: %w", campaignID, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting steps of campaign %d: %w", campaignID, err)
	}
	return out, nil
}
