package results

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// QualityRow is the owner's decisions on one kind of item drafted with one
// prompt version.
type QualityRow struct {
	Kind, PromptID                       string
	PromptVersion                        int
	Unchanged, Edited, Rejected, Trusted int
}

// decisionsSQL is every approval decision in [?1, ?2): its item, kind,
// whether the owner made it (not trusted), whether it was approved and
// whether it was edited.
const decisionsSQL = `SELECT a.type = 'approval.approved' AS approved,
	json_extract(a.detail_json, '$.item_id') AS item_id,
	COALESCE(json_extract(a.detail_json, '$.kind'), '') AS kind,
	COALESCE(json_extract(a.detail_json, '$.edited'), 0) AS edited,
	COALESCE(json_extract(a.detail_json, '$.cause'), '') = 'trusted' AS trusted,
	a.campaign_id
FROM actions a
WHERE a.type IN ('approval.approved', 'approval.rejected') AND a.at >= ?1 AND a.at < ?2`

// Quality counts the decisions made in [from, to), per item kind and the
// prompt that drafted the item's first message. Trusted approvals are
// counted apart from the owner's.
func (s *Service) Quality(ctx context.Context, from, to time.Time) ([]QualityRow, error) {
	f, t := s.window(from, to)
	rows, err := s.db.QueryContext(ctx, `WITH d AS (`+decisionsSQL+`), p AS (
		SELECT d.*,
			COALESCE((SELECT m.prompt_id FROM approval_messages am JOIN messages m ON m.id = am.message_id
				WHERE am.item_id = d.item_id ORDER BY m.id LIMIT 1), '') AS prompt_id,
			COALESCE((SELECT m.prompt_version FROM approval_messages am JOIN messages m ON m.id = am.message_id
				WHERE am.item_id = d.item_id ORDER BY m.id LIMIT 1), 0) AS prompt_version
		FROM d)
	SELECT kind, prompt_id, prompt_version,
		SUM(approved AND NOT trusted AND NOT edited), SUM(approved AND NOT trusted AND edited),
		SUM(NOT approved), SUM(trusted)
	FROM p GROUP BY kind, prompt_id, prompt_version ORDER BY kind, prompt_id, prompt_version`, f, t)
	if err != nil {
		return nil, fmt.Errorf("counting draft quality: %w", err)
	}
	defer rows.Close()
	var out []QualityRow
	for rows.Next() {
		var q QualityRow
		if err := rows.Scan(&q.Kind, &q.PromptID, &q.PromptVersion, &q.Unchanged, &q.Edited, &q.Rejected,
			&q.Trusted); err != nil {
			return nil, fmt.Errorf("counting draft quality: %w", err)
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting draft quality: %w", err)
	}
	return out, nil
}

// Reason is one rejection reason, trimmed and lower-cased, with how often
// the owner gave it.
type Reason struct {
	Text  string
	Count int
}

// Reasons returns the commonest rejection reasons given in [from, to), at
// most limit, commonest first; campaignID 0 means every campaign. Grouping
// is done here because SQLite lower-cases only ASCII.
func (s *Service) Reasons(ctx context.Context, campaignID int64, from, to time.Time, limit int) ([]Reason, error) {
	f, t := s.window(from, to)
	rows, err := s.db.QueryContext(ctx, `SELECT reason FROM actions
		WHERE type = 'approval.rejected' AND at >= ? AND at < ? AND (? = 0 OR campaign_id = ?)`,
		f, t, campaignID, campaignID)
	if err != nil {
		return nil, fmt.Errorf("reading rejection reasons: %w", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, fmt.Errorf("reading rejection reasons: %w", err)
		}
		counts[strings.ToLower(strings.TrimSpace(r))]++
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading rejection reasons: %w", err)
	}
	out := make([]Reason, 0, len(counts))
	for text, n := range counts {
		out = append(out, Reason{Text: text, Count: n})
	}
	slices.SortFunc(out, func(a, b Reason) int {
		return cmp.Or(b.Count-a.Count, strings.Compare(a.Text, b.Text))
	})
	if limit >= 0 && limit < len(out) {
		out = out[:limit]
	}
	return out, nil
}

// StepEdit is, for one step, how many owner-decided items had a message for
// it and in how many the owner edited it before approving.
type StepEdit struct{ StepNo, Decided, Edited int }

// StepEdits counts, per step, the owner's decisions in [from, to) on
// campaignID's drafts. A rejected draft was never sent, so only approved
// edits count as edited.
func (s *Service) StepEdits(ctx context.Context, campaignID int64, from, to time.Time) ([]StepEdit, error) {
	f, t := s.window(from, to)
	rows, err := s.db.QueryContext(ctx, `WITH d AS (`+decisionsSQL+`)
	SELECT m.step_no, COUNT(DISTINCT d.item_id),
		COUNT(DISTINCT CASE WHEN d.approved AND m.original_body IS NOT NULL THEN d.item_id END)
	FROM d JOIN approval_messages am ON am.item_id = d.item_id JOIN messages m ON m.id = am.message_id
	WHERE NOT d.trusted AND d.campaign_id = ?3 AND m.step_no IS NOT NULL
	GROUP BY m.step_no ORDER BY m.step_no`, f, t, campaignID)
	if err != nil {
		return nil, fmt.Errorf("counting step edits: %w", err)
	}
	defer rows.Close()
	var out []StepEdit
	for rows.Next() {
		var e StepEdit
		if err := rows.Scan(&e.StepNo, &e.Decided, &e.Edited); err != nil {
			return nil, fmt.Errorf("counting step edits: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting step edits: %w", err)
	}
	return out, nil
}

// Checks counts the fact checks that ran and the drafts held back for
// missing facts.
type Checks struct{ FactChecked, FactPassed, MissingFacts int }

// Checks counts fact checks and missing facts in [from, to). A skipped
// check, with no review model set, did not run.
func (s *Service) Checks(ctx context.Context, from, to time.Time) (Checks, error) {
	f, t := s.window(from, to)
	var c Checks
	err := s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(type = 'draft.checked' AND result != 'skipped'), 0),
		COALESCE(SUM(type = 'draft.checked' AND result = 'success'), 0),
		COALESCE(SUM(type = 'draft.escalated' AND reason = 'missing_facts'), 0)
	FROM actions WHERE type IN ('draft.checked', 'draft.escalated') AND at >= ? AND at < ?`, f, t).Scan(
		&c.FactChecked, &c.FactPassed, &c.MissingFacts)
	if err != nil {
		return Checks{}, fmt.Errorf("counting fact checks: %w", err)
	}
	return c, nil
}
