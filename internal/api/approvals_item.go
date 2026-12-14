package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// approvalItem is one item: why the lead qualified, the plan, the drafts as
// they will be sent, and what the owner may decide.
type approvalItem struct {
	ID          int64             `json:"id"`
	Kind        string            `json:"kind"` // sequence, reply, spot or social
	Pending     bool              `json:"pending"`
	Name        string            `json:"name"`
	Place       string            `json:"place"`
	To          string            `json:"to,omitempty"`
	Score       int               `json:"score"`
	Scored      bool              `json:"scored"`
	ScoreReason string            `json:"score_reason"`
	Checked     bool              `json:"checked"`
	Findings    []approvalFinding `json:"findings"`
	// Quotes are the lead's evidence. Drafts do not record which quote backs
	// which phrase, so the screen shows them beside the draft, marking the one
	// quote or finding step 1 is built on.
	Quotes       []approvalQuote   `json:"quotes"`
	Campaign     string            `json:"campaign,omitempty"`
	CampaignID   int64             `json:"campaign_id,omitempty"`
	Variant      string            `json:"variant,omitempty"`
	Planned      string            `json:"planned,omitempty"`
	Today        int               `json:"today"` // today's day on the sequence's strip
	Inbound      *approvalInbound  `json:"inbound,omitempty"`
	Messages     []approvalMessage `json:"messages"`
	Blocked      bool              `json:"blocked"` // a message has problems, so approval is refused
	FirstSent    string            `json:"first_sent,omitempty"`
	TrustedSince string            `json:"trusted_since,omitempty"` // "" once a spot check's campaign is not trusted
	Social       *approvalSocial   `json:"social,omitempty"`
	RejectPicks  []string          `json:"reject_picks"`
}

type approvalFinding struct {
	Code    string `json:"code"`
	Label   string `json:"label"`
	Detail  string `json:"detail"`
	BuiltOn bool   `json:"built_on,omitempty"`
}

type approvalQuote struct {
	Quote   string `json:"quote"`
	PageURL string `json:"page_url"`
	BearsOn string `json:"bears_on"`
	BuiltOn bool   `json:"built_on,omitempty"`
}

// approvalInbound is the message a reply item answers.
type approvalInbound struct {
	From       string `json:"from"`
	When       string `json:"when"`
	Class      string `json:"class"`
	ClassLabel string `json:"class_label"`
	ClassTone  string `json:"class_tone"`
	Summary    string `json:"summary"`
	Body       string `json:"body"`
}

type approvalMessage struct {
	ID         int64    `json:"id"`
	Heading    string   `json:"heading"`
	Planned    string   `json:"planned,omitempty"`
	Day        int      `json:"day"` // the step's day offset
	Rule       string   `json:"rule,omitempty"`
	Subject    string   `json:"subject"`
	Body       string   `json:"body"` // the part the owner may edit
	Footer     string   `json:"footer,omitempty"`
	SameFooter bool     `json:"same_footer"` // ends with the footer shown under an earlier step
	Words      int      `json:"words"`
	Locked     bool     `json:"locked"` // the profile changed after drafting
	ReadOnly   bool     `json:"read_only"`
	Sent       bool     `json:"sent"`
	Threaded   bool     `json:"threaded"` // goes out as a reply in step 1's thread, under its subject
	Problems   []string `json:"problems"`
}

// approvalReader reads one agent's approval items as the screen shows them,
// at now in the owner's timezone.
type approvalReader struct {
	svc app.Services
	now time.Time
}

func newApprovalReader(ctx context.Context, svc app.Services) (approvalReader, error) {
	wh, err := svc.Settings.WorkingHours(ctx)
	if err != nil {
		return approvalReader{}, fmt.Errorf("reading the owner's timezone: %w", err)
	}
	loc, err := time.LoadLocation(wh.Timezone)
	if err != nil {
		return approvalReader{}, fmt.Errorf("loading timezone %q: %w", wh.Timezone, err)
	}
	return approvalReader{svc: svc, now: svc.Clock.Now().In(loc)}, nil
}

func (s *server) getApproval(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := pathInt64(w, r, "aid")
	if !ok {
		return
	}
	rd, err := newApprovalReader(r.Context(), svc)
	if err == nil {
		var it approvalItem
		if it, err = rd.item(r.Context(), id); err == nil {
			writeJSON(w, http.StatusOK, it)
			return
		}
	}
	approvalFailed(w, r, err)
}

// item reads everything the owner needs to decide item id.
func (rd approvalReader) item(ctx context.Context, id int64) (approvalItem, error) {
	it, msgs, err := rd.svc.Approvals.Get(ctx, id)
	if err != nil {
		return approvalItem{}, err
	}
	lead, err := rd.svc.Leads.Get(ctx, it.LeadID)
	if err != nil {
		return approvalItem{}, err
	}
	p, err := rd.svc.Settings.Profile(ctx)
	if err != nil {
		return approvalItem{}, err
	}
	v := approvalItem{ID: id, Kind: apiKind(it.Kind), Pending: it.Status == "pending", Name: lead.Name,
		Place: joinPlace(cmp.Or(lead.Domain, lead.Website), lead.City, lead.Country), Score: lead.Score,
		Scored: lead.Score > 0 || lead.ScoreReason != "", ScoreReason: lead.ScoreReason, Messages: []approvalMessage{},
		RejectPicks: []string{"wrong tone", "wrong facts", "not a fit", "too long"}}
	var builtOn string // "" for a reply, a social post or a draft made before CO-179
	for _, m := range msgs {
		if m.StepNo == 1 {
			builtOn = m.BuiltOn
		}
	}
	if err := rd.addEvidence(ctx, &v, lead.ID, builtOn); err != nil {
		return approvalItem{}, err
	}
	if len(msgs) > 0 {
		v.To = msgs[0].To
	}
	if it.Kind == "social" {
		return v, rd.fillSocial(ctx, &v, it, msgs, p)
	}
	offsets := map[int]int{}
	start := rd.now // the day the sequence's days count from
	if it.Kind == "reply" {
		v.Inbound, err = rd.answered(ctx, msgs)
	} else {
		v.Campaign, v.Variant, offsets, err = rd.sequencePlan(ctx, it.EnrollmentID)
		if err == nil && it.Kind == "spot_check" {
			start, err = rd.addSpotCheck(ctx, &v, it.EnrollmentID, msgs)
		}
		v.Planned = rd.plannedWords(msgs, offsets, start)
		v.Today = int(rd.now.Sub(start).Hours() / 24)
	}
	if err != nil {
		return approvalItem{}, err
	}
	rd.addMessages(&v, msgs, offsets, start, p, lead.Website)
	return v, nil
}

// addMessages adds the drafts as they will be sent: a sequence's steps on
// their days counted from start, or a reply's one answer.
func (rd approvalReader) addMessages(v *approvalItem, msgs []message.Message, offsets map[int]int, start time.Time,
	p settings.OwnerProfile, leadWebsite string) {
	for _, m := range msgs {
		mv := newApprovalMessage(m, p, leadWebsite)
		mv.Heading = "Your answer"
		if v.Kind != "reply" {
			mv.Heading, mv.Day = fmt.Sprintf("Step %d", m.StepNo), offsets[m.StepNo]
			mv.Planned = rd.plannedDay(offsets[m.StepNo], start)
		}
		if !stillToCome(m) {
			mv.ReadOnly, mv.Sent, mv.Locked, mv.Problems = true, m.Status == message.StatusSent, false, []string{}
		}
		if mv.Sent {
			mv.Planned = rd.sentHeading(m.SentAt)
		}
		if first, ok := threadFirst(m, msgs); ok {
			mv.Subject, mv.Threaded = message.ReplySubject(first.Subject), true
		}
		if mv.Footer != "" && len(v.Messages) > 0 {
			mv.Footer, mv.SameFooter = "", true
		}
		v.Blocked = v.Blocked || mv.Locked || len(mv.Problems) > 0
		v.Messages = append(v.Messages, mv)
	}
}

// addEvidence adds why the lead qualified: its latest site check's findings
// and the quotes taken from its site, marking the one builtOn names, a quote
// by its id or a finding by its code.
func (rd approvalReader) addEvidence(ctx context.Context, v *approvalItem, leadID int64, builtOn string) error {
	check, checked, err := sitecheck.Latest(ctx, rd.svc.DB, leadID)
	if err != nil {
		return err
	}
	quotes, err := evidence.ForLead(ctx, rd.svc.DB, leadID)
	if err != nil {
		return err
	}
	v.Checked, v.Findings, v.Quotes = checked, []approvalFinding{}, []approvalQuote{}
	for _, f := range check.Findings {
		v.Findings = append(v.Findings, approvalFinding{Code: f.Code, Label: siteFindingLabel(f.Code), Detail: f.Detail,
			BuiltOn: builtOn != "" && f.Code == builtOn})
	}
	for _, q := range quotes {
		v.Quotes = append(v.Quotes, approvalQuote{Quote: q.Quote, PageURL: q.PageURL, BearsOn: q.BearsOn,
			BuiltOn: strconv.FormatInt(q.ID, 10) == builtOn})
	}
	return nil
}

// newApprovalMessage shows the part of m the owner may edit, and what stops
// it from being sent.
func newApprovalMessage(m message.Message, p settings.OwnerProfile, leadWebsite string) approvalMessage {
	body, ok := editableBody(m, p)
	v := approvalMessage{ID: m.ID, Subject: m.Subject, Body: body, Words: message.WordCount(body), Locked: !ok,
		Problems: []string{}}
	if !ok {
		return v
	}
	v.Problems = append(v.Problems, message.Validate(body, p, leadWebsite)...)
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

// stillToCome reports whether m has not started to go out, so the owner may
// still edit it, as approval.EditMessage allows.
func stillToCome(m message.Message) bool {
	return slices.Contains([]string{message.StatusDraft, message.StatusApproved, message.StatusScheduled}, m.Status)
}

// threadFirst returns step 1 of msgs, an item's messages, when m will go
// out as a reply in step 1's thread: m is an email step after the first
// still to come, and step 1 is an email that is not cancelled or rejected.
// sequence decides it again at send time, from whether step 1 really went.
func threadFirst(m message.Message, msgs []message.Message) (message.Message, bool) {
	if m.StepNo < 2 || m.Channel != "email" || !stillToCome(m) {
		return message.Message{}, false
	}
	for _, f := range msgs {
		if f.StepNo == 1 && f.Channel == "email" && f.Status != message.StatusCancelled &&
			f.Status != message.StatusRejected {
			return f, true
		}
	}
	return message.Message{}, false
}

// answered finds the inbound message a reply item's draft answers, with the
// classifier's summary of it, or nil when it is not stored.
func (rd approvalReader) answered(ctx context.Context, msgs []message.Message) (*approvalInbound, error) {
	if len(msgs) == 0 {
		return nil, nil
	}
	in, ok, err := rd.svc.Messages.FindByExternalID(ctx, msgs[0].InReplyTo)
	if err != nil || !ok || in.Direction != message.DirectionIn {
		return nil, err
	}
	summary, err := rd.replySummary(ctx, in)
	if err != nil {
		return nil, err
	}
	label, tone := replyClassLabel(in.Classification)
	at := in.SentAt
	if at.IsZero() {
		at = in.CreatedAt
	}
	return &approvalInbound{From: in.From, When: rd.when(at), Class: in.Classification, ClassLabel: label,
		ClassTone: tone, Summary: summary, Body: in.Body}, nil
}

// pathInt64 reads the route's {name} as an ID, answering 404 when it is not one.
func pathInt64(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		notFound(w, "no_such_item", "There is no such item.")
		return 0, false
	}
	return id, true
}

// approvalFailed answers an error from reading or deciding an item.
func approvalFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, approval.ErrNotPending):
		conflict(w, "already_decided", "This item was already decided, so nothing changed.")
	case errors.Is(err, sql.ErrNoRows):
		notFound(w, "no_such_item", "There is no such item.")
	default:
		internalError(w, r, err)
	}
}
