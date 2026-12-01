package web

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// timelineLimit is the most actions a lead's timeline reads.
const timelineLimit = 1000

type leadView struct {
	Lead              leads.Lead
	Sub               string
	Stage, StageClass string
	Stages            []option
	StageError        string
	Identities        []leads.Identity
	Contacts          []contactRow
	Scored            bool
	Checked           bool
	Findings          []findingRow
	Quotes            []quoteRow
	EvidenceFrom      string
	EvidenceDate      string
	Signals           []leadSignalRow
	SignalNetwork     string
	SignalRules       []signalRuleRow
	Timeline          []timelineRow
	Legend            []legendItem
	Strip             template.HTML
	StripStart        string
}

type findingRow struct{ Label, Detail string }

type quoteRow struct {
	BearsLabel, BearsClass string
	Quote                  string
	PageURL, PageLabel     string
	SafeURL                bool
}

type timelineRow struct {
	at                  time.Time
	When                string
	Mark                template.HTML
	Title, Note, Result string
	Body, ShowLabel     string // a message's full body, shown collapsed
}

func (s *Server) leadPage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.renderLead(w, r, id, "")
}

// moveLead moves a lead to the stage the owner chose, with cause
// "manual: <note>". A move the pipeline refuses is shown beside the control.
func (s *Server) moveLead(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	to := leads.Stage(r.FormValue("to"))
	if !slices.Contains(allStages, to) {
		http.Error(w, "Choose a stage from the list.", http.StatusBadRequest)
		return
	}
	cause := strings.TrimSpace("manual: " + strings.TrimSpace(r.FormValue("note")))
	err = s.d.Leads.SetStage(r.Context(), id, to, cause)
	switch {
	case errors.Is(err, leads.ErrIllegalStage):
		s.renderLead(w, r, id, err.Error())
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		s.fail(w, r, err)
	default:
		http.Redirect(w, r, leadURL(id), http.StatusSeeOther)
	}
}

func (s *Server) renderLead(w http.ResponseWriter, r *http.Request, id int64, stageError string) {
	ctx := r.Context()
	l, err := s.d.Leads.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	goal, err := s.d.Settings.BotGoal(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := leadView{Lead: l, Sub: leadPlace(l), Stage: goalStageLabel(l.Stage, goal), StageClass: stageClass(l.Stage),
		Stages:     stageOptions(string(l.Stage), goal),
		StageError: stageError, Scored: l.Score > 0 || l.ScoreReason != "", Legend: legend("Bot", "You", "Reply", "Cancelled")}
	if v.Identities, err = s.d.Leads.Identities(ctx, id); err != nil {
		s.fail(w, r, err)
		return
	}
	v.Contacts = buildContactRows(v.Identities)
	check, ok, err := sitecheck.Latest(ctx, s.d.DB, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Checked = ok
	for _, f := range check.Findings {
		v.Findings = append(v.Findings, findingRow{Label: findingLabel(f.Code), Detail: f.Detail})
	}
	msgs, err := s.d.Messages.ListByLead(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now, err := s.now(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if strip, start, ok := sequenceStrip(msgs, 344); ok {
		v.Strip, v.StripStart = strip, start.In(now.Location()).Format("Mon 2 Jan")
	}
	if err := s.loadLeadQuotes(ctx, l, now, &v); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.loadLeadSignals(ctx, l, now, &v); err != nil {
		s.fail(w, r, err)
		return
	}
	actions, err := s.d.Log.List(ctx, actionlog.Filter{LeadID: id, Limit: timelineLimit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Timeline = timeline(actions, msgs, now, goal)
	s.render(w, r, "leads/detail", v)
}

func (s *Server) loadLeadQuotes(ctx context.Context, l leads.Lead, now time.Time, v *leadView) error {
	quotes, err := evidence.ForLead(ctx, s.d.DB, l.ID)
	if err != nil {
		return err
	}
	for _, q := range quotes {
		label, cls := bearsOnLabel(q.BearsOn)
		pageLabel, safe := shortPageURL(q.PageURL)
		v.Quotes = append(v.Quotes, quoteRow{
			BearsLabel: label, BearsClass: cls, Quote: q.Quote,
			PageURL: q.PageURL, PageLabel: pageLabel, SafeURL: safe,
		})
	}
	if len(quotes) > 0 {
		v.EvidenceFrom = cmp.Or(l.Domain, l.Website, l.Name)
		v.EvidenceDate = quotes[len(quotes)-1].FoundAt.In(now.Location()).Format("2 Jan")
	}
	return nil
}

// timeline merges a lead's actions and messages, newest first.
func timeline(actions []actionlog.Entry, msgs []message.Message, now time.Time, goal string) []timelineRow {
	var rows []timelineRow
	for _, e := range actions {
		title, note, kind := describeAction(e, goal)
		rows = append(rows, timelineRow{at: e.At, Title: title, Note: note, Result: string(e.Result), Mark: markIcon(kind)})
	}
	for _, m := range msgs {
		// A message not sent yet is placed when it was drafted: the timeline
		// shows what happened, not what is planned.
		at := m.SentAt
		if at.IsZero() {
			at = m.CreatedAt
		}
		row := timelineRow{at: at, Result: m.Status, Body: m.Body, ShowLabel: "Show the email"}
		if m.Channel != "" && m.Channel != "email" {
			row.Title, row.Note, row.ShowLabel = socialTimelineMessage(m)
			if m.Direction == "in" {
				row.Mark = markIcon(markReply)
			} else {
				row.Mark = markIcon(cmp.Or(stripKind(m), markSent))
			}
		} else if m.Direction == "in" {
			row.Title, row.Note, row.Mark = "Reply received", messageNote("From", m.From, m.Subject), markIcon(markReply)
		} else {
			row.Title, row.Note = outboundTitle(m), messageNote("To", m.To, m.Subject)
			row.Mark = markIcon(cmp.Or(stripKind(m), markSent))
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b timelineRow) int { return b.at.Compare(a.at) })
	for i := range rows {
		rows[i].When = when(rows[i].at, now)
	}
	return rows
}

// describeAction is an action in the owner's words, with the mark it gets.
func describeAction(e actionlog.Entry, goal string) (title, note, kind string) {
	note, kind = e.Reason, markSent
	switch e.Type {
	case actionlog.LeadFound:
		title = "Found"
	case actionlog.LeadMerged:
		title = "Merged with a duplicate"
	case actionlog.LeadStageChanged:
		to, _ := e.Detail["to"].(string)
		cause, _ := e.Detail["cause"].(string)
		title, note = "Moved to "+strings.ToLower(goalStageLabel(leads.Stage(to), goal)), cause
		if strings.HasPrefix(cause, "manual:") {
			kind = markYou
		}
	case actionlog.LeadScored:
		title = fmt.Sprintf("Scored %v", e.Detail["score"])
	case actionlog.SitecheckDone:
		title = "Site checked"
	case actionlog.EvidenceGathered:
		title = "Evidence gathered"
	case actionlog.DraftChecked:
		title = "Draft checked"
	case actionlog.EnrollmentCreated:
		title = "Enrolled in a campaign"
	case actionlog.EnrollmentStopped:
		title, kind = "Sequence stopped", markCancelled
	case actionlog.DraftCreated:
		title = "Sequence drafted"
		if e.Channel != "" && e.Channel != "email" {
			title = socialDraftActionTitle(e.Channel, e.Detail)
		}
	case actionlog.DraftEscalated:
		title = "Draft skipped"
	case actionlog.ApprovalSubmitted:
		title = "Queued for your approval"
	case actionlog.SignalRecorded:
		sigKind, _ := e.Detail["kind"].(string)
		lbl, _, _ := signalMeta(sigKind, e.Channel)
		title = "Signal recorded: " + strings.ToLower(lbl)
		if sigKind != "" && sigKind != "intent_post" {
			kind = markReply
		}
	case actionlog.ApprovalApproved, actionlog.ApprovalEdited, actionlog.ApprovalRejected, actionlog.ApprovalSnoozed:
		title, kind = "You "+strings.TrimPrefix(e.Type, "approval."), markYou
	case actionlog.SendBlocked:
		title = "Send blocked"
	case actionlog.SendFailed:
		title = "Send failed"
	case actionlog.ReplyClassified:
		title, kind = "Reply classified", markReply
	case actionlog.SuppressionAdded:
		title, kind = "Added to do-not-contact", markCancelled
	default:
		title = e.Type
	}
	return title, note, kind
}

// messageNote is "To <address>: <subject>", leaving out what is empty.
func messageNote(dir, addr, subject string) string {
	switch {
	case addr == "":
		return subject
	case subject == "":
		return dir + " " + addr
	default:
		return dir + " " + addr + ": " + subject
	}
}

// outboundTitle is "Step 2 sent" for a sequence step, "Email sent" for
// any other outbound message.
func outboundTitle(m message.Message) string {
	if m.StepNo > 0 {
		return fmt.Sprintf("Step %d %s", m.StepNo, m.Status)
	}
	return "Email " + m.Status
}

// leadPlace is the lead's site and place, as the detail's subtitle.
func leadPlace(l leads.Lead) string {
	var parts []string
	for _, p := range []string{cmp.Or(l.Domain, l.Website), l.City, l.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// findingLabel is the owner's words for a site-check finding code (§6.3).
func findingLabel(code string) string {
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
	default:
		return code
	}
}

func bearsOnLabel(bearsOn string) (label, pill string) {
	switch bearsOn {
	case "what":
		return "What they do", ""
	case "who":
		return "Who they serve", ""
	case "need":
		return "Visible need", "data"
	default:
		return "Quote", ""
	}
}

func shortPageURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw, false
	}
	short := u.Host + strings.TrimSuffix(u.RequestURI(), "/")
	return short, true
}
