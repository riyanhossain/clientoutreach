package api

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// sequencePlan reads the campaign and angle an enrolment came from, and the
// day offset of each of its steps.
func (rd approvalReader) sequencePlan(ctx context.Context, enrollmentID int64) (string, string, map[int]int, error) {
	var campaign, variant string
	if err := rd.svc.DB.QueryRowContext(ctx, `SELECT c.name, v.name FROM enrollments e
		JOIN campaigns c ON c.id = e.campaign_id JOIN variants v ON v.id = e.variant_id
		WHERE e.id = ?`, enrollmentID).Scan(&campaign, &variant); err != nil {
		return "", "", nil, fmt.Errorf("reading enrollment %d: %w", enrollmentID, err)
	}
	rows, err := rd.svc.DB.QueryContext(ctx, `SELECT s.step_no, s.offset_days FROM campaign_steps s
		JOIN enrollments e ON e.campaign_id = s.campaign_id WHERE e.id = ?`, enrollmentID)
	if err != nil {
		return "", "", nil, fmt.Errorf("reading steps of enrollment %d: %w", enrollmentID, err)
	}
	defer rows.Close()
	offsets := map[int]int{}
	for rows.Next() {
		var step, offset int
		if err := rows.Scan(&step, &offset); err != nil {
			return "", "", nil, fmt.Errorf("scanning step: %w", err)
		}
		offsets[step] = offset
	}
	return campaign, variant, offsets, rows.Err()
}

// addSpotCheck adds what a spot check shows beyond a sequence: when its first
// email went out, which is the day its other steps count from, and since when
// its campaign is trusted (architecture-fleet §13.3).
func (rd approvalReader) addSpotCheck(ctx context.Context, v *approvalItem, enrollmentID int64,
	msgs []message.Message) (time.Time, error) {
	if err := rd.svc.DB.QueryRowContext(ctx, `SELECT campaign_id FROM enrollments WHERE id = ?`, enrollmentID).
		Scan(&v.CampaignID); err != nil {
		return time.Time{}, fmt.Errorf("reading the campaign of enrollment %d: %w", enrollmentID, err)
	}
	level, _, err := rd.svc.Approvals.Trust(ctx, v.CampaignID)
	if err != nil {
		return time.Time{}, err
	}
	if level == "trusted" {
		var since sql.NullInt64
		if err := rd.svc.DB.QueryRowContext(ctx, `SELECT trust_since_at FROM campaigns WHERE id = ?`, v.CampaignID).
			Scan(&since); err != nil {
			return time.Time{}, fmt.Errorf("reading trust of campaign %d: %w", v.CampaignID, err)
		}
		v.TrustedSince = store.FromMs(since.Int64).In(rd.now.Location()).Format("Mon 2 Jan")
	}
	start := rd.now
	for _, m := range msgs {
		if m.StepNo == 1 && !m.SentAt.IsZero() {
			start, v.FirstSent = m.SentAt, rd.when(m.SentAt)
		}
	}
	return start, nil
}

// plannedWords says the sequence's days, each step not yet sent counted from
// start: "Today, then Fri 20 Nov and Thu 26 Nov", or for a spot check "Sent
// today, then Fri 20 Nov and Thu 26 Nov".
func (rd approvalReader) plannedWords(msgs []message.Message, offsets map[int]int, start time.Time) string {
	planned := slices.Clone(msgs)
	slices.SortFunc(planned, func(a, b message.Message) int { return offsets[a.StepNo] - offsets[b.StepNo] })
	var words []string
	for i, m := range planned {
		day := start.AddDate(0, 0, offsets[m.StepNo])
		if m.Status == message.StatusSent {
			day = m.SentAt
		}
		day = day.In(rd.now.Location())
		w := day.Format("Mon 2 Jan")
		if sameDate(day, rd.now) {
			w = "today"
		}
		if m.Status == message.StatusSent {
			w = "Sent " + w
		} else if w == "today" {
			w = "Today"
		}
		if i == 1 {
			w = "then " + w
		}
		words = append(words, w)
	}
	if n := len(words); n > 2 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, ", ")
}

// plannedDay is when a step goes, counted from start.
func (rd approvalReader) plannedDay(offset int, start time.Time) string {
	t := start.AddDate(0, 0, offset).In(rd.now.Location())
	if sameDate(t, rd.now) {
		return "Today, " + t.Format("Mon 2 Jan")
	}
	return fmt.Sprintf("Day %d, %s", offset, t.Format("Mon 2 Jan"))
}

// sentHeading says when a message went out: "Sent today at 09:14".
func (rd approvalReader) sentHeading(t time.Time) string {
	t = t.In(rd.now.Location())
	if sameDate(t, rd.now) {
		return "Sent today at " + t.Format("15:04")
	}
	return "Sent " + t.Format("Mon 2 Jan") + " at " + t.Format("15:04")
}

// when formats t relative to now: the time alone today, "Tomorrow 08:05", or
// with its date.
func (rd approvalReader) when(t time.Time) string {
	t = t.In(rd.now.Location())
	switch {
	case sameDate(t, rd.now):
		return t.Format("15:04")
	case sameDate(t, rd.now.AddDate(0, 0, 1)):
		return "Tomorrow " + t.Format("15:04")
	default:
		return t.Format("Mon 2 Jan 15:04")
	}
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// replySummary is the classifier's one-sentence summary of inbound message
// in, which lives only in its reply.classified action.
func (rd approvalReader) replySummary(ctx context.Context, in message.Message) (string, error) {
	es, err := rd.svc.Log.List(ctx, actionlog.Filter{Types: []string{actionlog.ReplyClassified}, LeadID: in.LeadID,
		Limit: 1000})
	if err != nil {
		return "", err
	}
	for _, e := range es {
		if id, _ := e.Detail["message_id"].(float64); int64(id) == in.ID {
			summary, _ := e.Detail["summary"].(string)
			return summary, nil
		}
	}
	return "", nil
}

// joinPlace is the lead's site and place, as the item's subtitle.
func joinPlace(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ", ")
}

// siteFindingLabel is the owner's words for a site-check finding code (§6.3).
func siteFindingLabel(code string) string {
	switch code {
	case "unreachable":
		return "Could not be reached"
	case "no_https":
		return "No HTTPS"
	case "not_mobile":
		return "Not usable on a phone"
	case "slow":
		return "Slow"
	case "broken_assets":
		return "Broken images or files"
	case "outdated_year":
		return "Out-of-date year"
	case "outdated_platform":
		return "Old platform"
	}
	return code
}

// replyClassLabel is the owner's word for a reply class and its pill's tone.
func replyClassLabel(class string) (label, tone string) {
	switch class {
	case "interested":
		return "Interested", "positive"
	case "question":
		return "Question", "neutral"
	case "not_now":
		return "Not now", "neutral"
	case "not_interested":
		return "Not interested", "neutral"
	case "stop":
		return "Stop", "negative"
	case "out_of_office":
		return "Out of office", "neutral"
	case "bounce":
		return "Bounced", "negative"
	case "spam":
		return "Spam", "neutral"
	case "other":
		return "Other", "neutral"
	default:
		return "Not read yet", "neutral"
	}
}
