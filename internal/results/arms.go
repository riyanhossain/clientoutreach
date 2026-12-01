package results

import (
	"context"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// The reply classes that are a person answering (architecture §6.4); an
// out-of-office, a bounce and spam are not.
const replyClasses = `('interested', 'question', 'not_now', 'not_interested', 'stop', 'other')`

// positiveStages are the stages the owner can mark by hand that count as
// positive; the goal's last stage counts too.
const positiveStages = `('positive', 'call_booked', 'won')`

// armSQL measures the enrolments of campaign ?1 (and angle ?2 unless it is
// 0) created in [?3, ?4). A lead is counted once its first contact is at or
// before ?5, and its replies are inbound messages since that first contact.
const armSQL = `WITH e AS (
	SELECT e.lead_id,
		(SELECT MIN(m.sent_at) FROM messages m
			WHERE m.enrollment_id = e.id AND m.direction = 'out' AND m.status = 'sent') AS first_at
	FROM enrollments e
	WHERE e.campaign_id = ?1 AND (?2 = 0 OR e.variant_id = ?2) AND e.created_at >= ?3 AND e.created_at < ?4
), c AS (
	SELECT e.lead_id,
		EXISTS (SELECT 1 FROM messages m WHERE m.lead_id = e.lead_id AND m.direction = 'in'
			AND m.created_at >= e.first_at AND m.classification IN ` + replyClasses + `) AS replied,
		EXISTS (SELECT 1 FROM messages m WHERE m.lead_id = e.lead_id AND m.direction = 'in'
			AND m.created_at >= e.first_at AND m.classification = 'interested')
			OR (SELECT stage FROM leads WHERE id = e.lead_id) IN ` + positiveStages + ` AS positive,
		EXISTS (SELECT 1 FROM messages m WHERE m.lead_id = e.lead_id AND m.direction = 'in'
			AND m.created_at >= e.first_at AND m.classification = 'stop') AS stopped
	FROM e WHERE e.first_at <= ?5
)
SELECT (SELECT COUNT(*) FROM e),
	(SELECT COUNT(*) FROM e WHERE first_at IS NOT NULL),
	(SELECT COUNT(*) FROM c),
	(SELECT COALESCE(SUM(replied), 0) FROM c),
	(SELECT COALESCE(SUM(positive), 0) FROM c),
	(SELECT COALESCE(SUM(stopped), 0) FROM c),
	(SELECT COALESCE(SUM(cost_micros), 0) FROM llm_calls WHERE lead_id IN (SELECT lead_id FROM e))`

// measure fills a's counts for the leads enrolled in [from, to).
func (s *Service) measure(ctx context.Context, a *Arm, from, to time.Time) error {
	f, t := s.window(from, to)
	settled := store.Ms(s.clock.Now().AddDate(0, 0, -SettleDays))
	err := s.db.QueryRowContext(ctx, armSQL, a.CampaignID, a.VariantID, f, t, settled).Scan(
		&a.Enrolled, &a.Contacted, &a.Counted, &a.Replied, &a.Positive, &a.Stops, &a.CostMicros)
	if err != nil {
		return fmt.Errorf("measuring campaign %d angle %d: %w", a.CampaignID, a.VariantID, err)
	}
	return nil
}

// Campaigns returns one arm per campaign, by leads enrolled in [from, to).
func (s *Service) Campaigns(ctx context.Context, from, to time.Time) ([]Arm, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM campaigns ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	var arms []Arm
	for rows.Next() {
		var a Arm
		if err := rows.Scan(&a.CampaignID, &a.Name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("listing campaigns: %w", err)
		}
		arms = append(arms, a)
	}
	// The database has one connection, so the rows close before measuring.
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing campaigns: %w", err)
	}
	for i := range arms {
		if err := s.measure(ctx, &arms[i], from, to); err != nil {
			return nil, err
		}
	}
	return arms, nil
}

// Arms returns one arm per angle of campaignID, in the order given, by leads
// enrolled in [from, to).
func (s *Service) Arms(ctx context.Context, campaignID int64, variantIDs []int64, from, to time.Time) ([]Arm, error) {
	arms := make([]Arm, len(variantIDs))
	for i, id := range variantIDs {
		arms[i] = Arm{CampaignID: campaignID, VariantID: id}
		if err := s.db.QueryRowContext(ctx, `SELECT name FROM variants WHERE id = ? AND campaign_id = ?`,
			id, campaignID).Scan(&arms[i].Name); err != nil {
			return nil, fmt.Errorf("reading angle %d of campaign %d: %w", id, campaignID, err)
		}
		if err := s.measure(ctx, &arms[i], from, to); err != nil {
			return nil, err
		}
	}
	return arms, nil
}

// Activity is what happened in a window for one campaign: each count is of
// distinct leads.
type Activity struct {
	CampaignID                              int64
	FirstContacts, Replies, Positive, Stops int
}

// activitySQL counts, per campaign, the leads first contacted, replying,
// turning positive (by an interested reply or a stage the owner set) and
// asking to stop in [?1, ?2).
const activitySQL = `WITH e AS (
	SELECT e.campaign_id, e.lead_id,
		(SELECT MIN(m.sent_at) FROM messages m
			WHERE m.enrollment_id = e.id AND m.direction = 'out' AND m.status = 'sent') AS first_at
	FROM enrollments e
), r AS (
	SELECT lead_id, classification FROM messages WHERE direction = 'in' AND created_at >= ?1 AND created_at < ?2
)
SELECT c.id,
	(SELECT COUNT(*) FROM e WHERE e.campaign_id = c.id AND e.first_at >= ?1 AND e.first_at < ?2),
	(SELECT COUNT(DISTINCT r.lead_id) FROM r JOIN e ON e.lead_id = r.lead_id
		WHERE e.campaign_id = c.id AND r.classification IN ` + replyClasses + `),
	(SELECT COUNT(*) FROM e WHERE e.campaign_id = c.id AND (
		e.lead_id IN (SELECT lead_id FROM r WHERE classification = 'interested')
		OR e.lead_id IN (SELECT a.lead_id FROM actions a WHERE a.type = 'lead.stage_changed'
			AND a.at >= ?1 AND a.at < ?2 AND json_extract(a.detail_json, '$.to') IN ` + positiveStages + `))),
	(SELECT COUNT(DISTINCT r.lead_id) FROM r JOIN e ON e.lead_id = r.lead_id
		WHERE e.campaign_id = c.id AND r.classification = 'stop')
FROM campaigns c ORDER BY c.id`

// Activity counts what happened in [from, to), one row per campaign.
func (s *Service) Activity(ctx context.Context, from, to time.Time) ([]Activity, error) {
	f, t := s.window(from, to)
	rows, err := s.db.QueryContext(ctx, activitySQL, f, t)
	if err != nil {
		return nil, fmt.Errorf("counting activity: %w", err)
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.CampaignID, &a.FirstContacts, &a.Replies, &a.Positive, &a.Stops); err != nil {
			return nil, fmt.Errorf("counting activity: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting activity: %w", err)
	}
	return out, nil
}
