package api

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

// Mark kinds on the sequence strip and the lead's timeline (design README).
const (
	markSent      = "sent" // also "the agent did it" on the timeline
	markPlanned   = "planned"
	markReply     = "reply"
	markCancelled = "cancelled"
	markYou       = "you" // drawn as planned: the owner's own action
)

type timelineEntry struct {
	At     time.Time `json:"at"`
	Mark   string    `json:"mark"`
	Title  string    `json:"title"`
	Note   string    `json:"note"`
	Result string    `json:"result"`
	Body   string    `json:"body"`       // a message's full body, shown collapsed
	Show   string    `json:"show_label"` // the label of the control that shows Body
}

// leadStrip is the sequence strip's data: one mark per step and per reply, by
// days since the first step. Today is null once it is past the strip.
type leadStrip struct {
	Start time.Time   `json:"start"`
	Days  int         `json:"days"`
	Today *int        `json:"today"`
	Steps []stripStep `json:"steps"`
}

type stripStep struct {
	Day    int       `json:"day"`
	Kind   string    `json:"kind"`
	StepNo int       `json:"step_no"` // 0 for a reply
	At     time.Time `json:"at"`
}

// sequenceStrip places a lead's email steps and replies by days since the
// first step, over at least stripDays days. It is nil when the lead has no
// steps.
func sequenceStrip(msgs []message.Message, now time.Time) *leadStrip {
	var start time.Time
	for _, m := range msgs {
		if t := messageTime(m); m.Direction == "out" && m.StepNo > 0 && (start.IsZero() || t.Before(start)) {
			start = t
		}
	}
	if start.IsZero() {
		return nil
	}
	s := &leadStrip{Start: start, Days: stripDays, Steps: []stripStep{}}
	day := func(t time.Time) int { return int(t.Sub(start).Hours() / 24) }
	for _, m := range msgs {
		if kind := markKind(m); kind != "" {
			d := max(day(messageTime(m)), 0)
			s.Days = max(s.Days, d)
			s.Steps = append(s.Steps, stripStep{Day: d, Kind: kind, StepNo: m.StepNo, At: messageTime(m)})
		}
	}
	slices.SortStableFunc(s.Steps, func(a, b stripStep) int { return a.Day - b.Day })
	if d := day(now); d >= 0 && d <= s.Days {
		s.Today = &d
	}
	return s
}

// timeline merges a lead's actions and messages, newest first.
func timeline(actions []actionlog.Entry, msgs []message.Message, goal string) []timelineEntry {
	rows := []timelineEntry{}
	for _, e := range actions {
		title, note, kind := describeAction(e, goal)
		rows = append(rows, timelineEntry{At: e.At, Title: title, Note: note, Result: string(e.Result), Mark: kind})
	}
	for _, m := range msgs {
		// A message not sent yet is placed when it was drafted: the timeline
		// shows what happened, not what is planned.
		row := timelineEntry{At: cmp.Or(m.SentAt, m.CreatedAt), Result: m.Status, Body: m.Body, Show: "Show the email"}
		switch {
		case m.Channel != "" && m.Channel != "email":
			row.Title, row.Note, row.Show = socialTimelineMessage(m)
			row.Mark = cmp.Or(markKind(m), markSent)
			if m.Direction == "in" {
				row.Mark = markReply
			}
		case m.Direction == "in":
			row.Title, row.Note, row.Mark = "Reply received", messageNote("From", m.From, m.Subject), markReply
		default:
			row.Title, row.Note, row.Mark = outboundTitle(m), messageNote("To", m.To, m.Subject), cmp.Or(markKind(m), markSent)
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b timelineEntry) int { return b.At.Compare(a.At) })
	return rows
}

// describeAction is an action in the owner's words, with the mark it gets.
func describeAction(e actionlog.Entry, goal string) (title, note, kind string) {
	note, kind = e.Reason, markSent
	titles := map[string]string{actionlog.LeadFound: "Found", actionlog.LeadMerged: "Merged with a duplicate",
		actionlog.SitecheckDone: "Site checked", actionlog.EvidenceGathered: "Evidence gathered",
		actionlog.DraftChecked: "Draft checked", actionlog.EnrollmentCreated: "Enrolled in a campaign",
		actionlog.DraftEscalated: "Draft skipped", actionlog.ApprovalSubmitted: "Queued for your approval",
		actionlog.SendBlocked: "Send blocked", actionlog.SendFailed: "Send failed"}
	switch e.Type {
	case actionlog.LeadStageChanged:
		to, _ := e.Detail["to"].(string)
		cause, _ := e.Detail["cause"].(string)
		title, note = "Moved to "+strings.ToLower(goalStageLabel(leads.Stage(to), goal)), cause
		if strings.HasPrefix(cause, "manual:") {
			kind = markYou
		}
	case actionlog.LeadScored:
		title = fmt.Sprintf("Scored %v", e.Detail["score"])
	case actionlog.EnrollmentStopped:
		title, kind = "Sequence stopped", markCancelled
	case actionlog.DraftCreated:
		title = "Sequence drafted"
		if e.Channel != "" && e.Channel != "email" {
			title = socialDraftTitle(e.Channel, e.Detail)
		}
	case actionlog.SignalRecorded:
		sigKind, _ := e.Detail["kind"].(string)
		label, _, _ := signalMeta(sigKind, e.Channel)
		title = "Signal recorded: " + strings.ToLower(label)
		if sigKind != "" && sigKind != "intent_post" {
			kind = markReply
		}
	case actionlog.LeadNoted:
		title, kind = "You noted", markYou
		note, _ = e.Detail["text"].(string)
	case actionlog.ApprovalApproved, actionlog.ApprovalEdited, actionlog.ApprovalRejected, actionlog.ApprovalSnoozed:
		title, kind = "You "+strings.TrimPrefix(e.Type, "approval."), markYou
	case actionlog.ReplyClassified:
		title, kind = "Reply classified", markReply
	case actionlog.SuppressionAdded:
		title, kind = "Added to do-not-contact", markCancelled
	default:
		title = cmp.Or(titles[e.Type], e.Type)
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

func socialTimelineMessage(m message.Message) (title, note, show string) {
	net := networkName(m.Channel)
	note, show = "On "+net, "Show the message"
	if m.Direction == "in" {
		return net + " message received", note, show
	}
	switch m.Action {
	case "comment":
		if safe := safePublishedURL(m.To); safe != "" {
			note = "On " + shortURL(safe)
		}
		return "Comment " + m.Status, note, "Show the comment"
	case "connect":
		return "Connection request " + m.Status, note, "Show the note"
	default:
		return net + " message " + m.Status, note, show
	}
}

func socialDraftTitle(channel string, detail map[string]any) string {
	switch act, _ := detail["action"].(string); act {
	case "comment":
		return "Comment drafted"
	case "connect":
		return "Connection request drafted"
	default:
		return networkName(channel) + " message drafted"
	}
}
