package web

import (
	"context"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// rejectPicks are the quick reasons offered beside the reject field.
var rejectPicks = []string{"wrong tone", "wrong facts", "not a fit", "too long"}

// itemView is one approval item: the context on the left, the drafts on the
// right, and the decisions under them.
type itemView struct {
	ID                int64
	Pending, Reply    bool
	Name, Place       string
	Score             int
	Scored            bool
	ScoreReason, To   string
	Checked           bool
	Findings          []findingRow
	Campaign, Variant string
	Strip             template.HTML
	Planned           string
	Inbound           *inboundView // the message a reply item answers
	Messages          []messageView
	Picks             []string
	Problem           string // why the last action was refused
	Blocked           bool   // a message has problems, so approval is refused
	SpotCheck         bool
	Social            *socialItemView
	FirstSent         string // when a spot check's first email went out
	CampaignID        int64
	TrustedSince      string // the day a spot check's campaign became trusted; "" once it is not
}

type inboundView struct {
	From, When, Class, ClassLabel, ClassPill, Summary, Body string
}

type messageView struct {
	ID                    int64
	Heading, Planned      string
	Rule                  string
	Subject, Body, Footer string
	Words                 int
	Locked, Saved         bool
	SameFooter            bool // the footer is the one shown under an earlier step
	Problems              []string
	ReadOnly, Sent        bool // a spot check's email that has started to go out
}

// itemView reads everything the owner needs to decide item id.
func (s *Server) itemView(ctx context.Context, id int64) (itemView, error) {
	it, msgs, err := s.d.Approvals.Get(ctx, id)
	if err != nil {
		return itemView{}, err
	}
	lead, err := s.d.Leads.Get(ctx, it.LeadID)
	if err != nil {
		return itemView{}, err
	}
	p, err := s.d.Settings.Profile(ctx)
	if err != nil {
		return itemView{}, err
	}
	now, err := s.now(ctx)
	if err != nil {
		return itemView{}, err
	}
	check, checked, err := sitecheck.Latest(ctx, s.d.DB, lead.ID)
	if err != nil {
		return itemView{}, err
	}
	v := itemView{ID: id, Pending: it.Status == "pending", Reply: it.Kind == "reply", Name: lead.Name,
		Place: leadPlace(lead), Score: lead.Score, Scored: lead.Score > 0 || lead.ScoreReason != "",
		ScoreReason: lead.ScoreReason, Checked: checked, Picks: rejectPicks, SpotCheck: it.Kind == "spot_check"}
	for _, f := range check.Findings {
		v.Findings = append(v.Findings, findingRow{Label: findingLabel(f.Code), Detail: f.Detail})
	}
	if len(msgs) > 0 {
		v.To = msgs[0].To
	}
	if it.Kind == "social" {
		if err := s.fillSocialItem(ctx, &v, it, msgs, p, now); err != nil {
			return itemView{}, err
		}
		return v, nil
	}
	offsets := map[int]int{}
	start := now // the day the sequence's days count from
	if v.Reply {
		v.Inbound, err = s.answered(ctx, msgs, now)
	} else {
		v.Campaign, v.Variant, offsets, err = s.sequencePlan(ctx, it.EnrollmentID)
		if err == nil && v.SpotCheck {
			start, err = s.addSpotCheck(ctx, &v, it.EnrollmentID, msgs, now)
		}
		v.Strip, v.Planned = plannedStrip(msgs, offsets, start, now)
	}
	if err != nil {
		return itemView{}, err
	}
	for _, m := range msgs {
		mv := newMessageView(m, p, lead.Website)
		mv.Heading = "Your answer"
		if !v.Reply {
			mv.Heading, mv.Planned = fmt.Sprintf("Step %d", m.StepNo), plannedDay(offsets[m.StepNo], start, now)
		}
		if !stillToCome(m) {
			mv.ReadOnly, mv.Sent, mv.Locked, mv.Problems = true, m.Status == message.StatusSent, false, nil
		}
		if mv.Sent {
			mv.Planned = sentHeading(m.SentAt, now)
		}
		if mv.Footer != "" && len(v.Messages) > 0 {
			mv.Footer, mv.SameFooter = "", true
		}
		v.Blocked = v.Blocked || mv.Locked || len(mv.Problems) > 0
		v.Messages = append(v.Messages, mv)
	}
	return v, nil
}

// newMessageView shows the part of m the owner may edit, and what stops it
// from being sent.
func newMessageView(m message.Message, p settings.OwnerProfile, leadWebsite string) messageView {
	body, ok := editableBody(m, p)
	v := messageView{ID: m.ID, Subject: m.Subject, Body: body, Words: message.WordCount(body), Locked: !ok}
	if !ok {
		return v
	}
	v.Problems = message.Validate(body, p, leadWebsite)
	if m.EnrollmentID != 0 {
		v.Footer = strings.TrimPrefix(message.Footer(p), "\n\n")
	}
	return v
}

// editableBody is a sequence message's body without the footer code added,
// or a reply's whole body (replies have no footer). It returns false when a
// sequence body no longer ends with the current footer: the profile changed
// after drafting, and saving would put the new footer under the old one.
func editableBody(m message.Message, p settings.OwnerProfile) (string, bool) {
	if m.EnrollmentID == 0 {
		return m.Body, true
	}
	footer := message.Footer(p)
	if !strings.HasSuffix(m.Body, footer) {
		return m.Body, false
	}
	return strings.TrimSuffix(m.Body, footer), true
}

// sequencePlan reads the campaign and angle an enrolment came from, and the
// day offset of each of its steps.
func (s *Server) sequencePlan(ctx context.Context, enrollmentID int64) (string, string, map[int]int, error) {
	var campaign, variant string
	if err := s.d.DB.QueryRowContext(ctx, `SELECT c.name, v.name FROM enrollments e
		JOIN campaigns c ON c.id = e.campaign_id JOIN variants v ON v.id = e.variant_id
		WHERE e.id = ?`, enrollmentID).Scan(&campaign, &variant); err != nil {
		return "", "", nil, fmt.Errorf("reading enrollment %d: %w", enrollmentID, err)
	}
	rows, err := s.d.DB.QueryContext(ctx, `SELECT s.step_no, s.offset_days FROM campaign_steps s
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

// plannedStrip draws the sequence with each step not yet sent on its day
// counted from start (now, for a sequence still to approve), and says the
// days in words: "Today, then Fri 20 Nov and Thu 26 Nov", or for a spot
// check "Sent today, then Fri 20 Nov and Thu 26 Nov".
func plannedStrip(msgs []message.Message, offsets map[int]int, start, now time.Time) (template.HTML, string) {
	planned := make([]message.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Status != message.StatusSent {
			m.ScheduledAt, m.Status = start.AddDate(0, 0, offsets[m.StepNo]), message.StatusDraft
		}
		planned = append(planned, m)
	}
	strip, _, _ := sequenceStrip(planned, 168)
	slices.SortFunc(planned, func(a, b message.Message) int { return offsets[a.StepNo] - offsets[b.StepNo] })
	var words []string
	for i, m := range planned {
		day := messageTime(m).In(now.Location())
		w := day.Format("Mon 2 Jan")
		if sameDay(day, now) {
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
		return strip, strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strip, strings.Join(words, ", ")
}

// plannedDay is when a step goes, counted from start.
func plannedDay(offset int, start, now time.Time) string {
	t := start.AddDate(0, 0, offset).In(now.Location())
	if sameDay(t, now) {
		return "Today, " + t.Format("Mon 2 Jan")
	}
	return fmt.Sprintf("Day %d, %s", offset, t.Format("Mon 2 Jan"))
}

// answered finds the inbound message a reply item's draft answers, with the
// classifier's summary of it, or nil when it is not stored.
func (s *Server) answered(ctx context.Context, msgs []message.Message, now time.Time) (*inboundView, error) {
	if len(msgs) == 0 {
		return nil, nil
	}
	in, ok, err := s.d.Messages.FindByExternalID(ctx, msgs[0].InReplyTo)
	if err != nil || !ok || in.Direction != message.DirectionIn {
		return nil, err
	}
	summaries, err := s.replySummaries(ctx, in.LeadID)
	if err != nil {
		return nil, err
	}
	label, pill := classLabel(in.Classification)
	return &inboundView{From: in.From, When: when(messageTime(in), now), Class: in.Classification,
		ClassLabel: label, ClassPill: pill, Summary: summaries[in.ID], Body: in.Body}, nil
}
