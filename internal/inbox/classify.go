package inbox

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// stopPhrases mark a request to stop, wherever they appear in a reply's own
// text. They are checked in code so that a stop never depends on the model.
var stopPhrases = []string{"unsubscribe", "remove me", "opt out", "do not contact", "don't contact", "stop emailing"}

// verdict is a reply's class, and the model call that chose it, if any.
type verdict struct {
	class, summary string
	promptID       string
	promptVersion  int
	model          string
}

// classify returns a reply's class: stop when it asks to stop (isStop),
// otherwise the model's choice. A model failure or a reply that is not a
// known class is an error, so the job retries.
func (s *Service) classify(ctx context.Context, m message.Message) (verdict, error) {
	if isStop(m.Subject, m.Body) {
		return verdict{class: "stop", summary: "Asked not to be contacted again."}, nil
	}
	user, err := classifyUser(m.Subject, ownText(m.Body))
	if err != nil {
		return verdict{}, err
	}
	resp, err := s.model.Complete(ctx, llm.Request{Task: "classify", PromptID: classifyPromptID,
		PromptVersion: classifyPromptVersion, System: classifySystem, User: user, JSON: true,
		MaxTokens: maxClassifyTokens, LeadID: m.LeadID})
	if err != nil {
		return verdict{}, fmt.Errorf("classifying message %d: %w", m.ID, err)
	}
	class, summary, err := parseClass(resp.Text)
	if err != nil {
		return verdict{}, fmt.Errorf("classifying message %d: %w", m.ID, err)
	}
	return verdict{class: class, summary: summary, promptID: classifyPromptID,
		promptVersion: classifyPromptVersion, model: resp.Model}, nil
}

// ownText is a reply without the original it quotes, so that words in the
// bot's own quoted email, such as its opt-out line, are never read as the
// lead's. Quoted lines are dropped wherever they are, so text written below
// or between them still counts; an Outlook-style "Original Message" quote
// has no markers, so everything after it is dropped.
func ownText(body string) string {
	lines := strings.Split(body, "\n")
	var own []string
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "-----Original Message-----") {
			break
		}
		if n := quoteHeaderLines(lines, i); n > 0 {
			i += n - 1
			continue
		}
		if !strings.HasPrefix(l, ">") {
			own = append(own, lines[i])
		}
	}
	return strings.TrimSpace(strings.Join(own, "\n"))
}

// quoteHeaderLines returns how many lines, from line i, an "On <date>,
// <name> wrote:" header takes: mail clients often wrap it onto a second
// line. It returns 0 when line i starts no such header.
func quoteHeaderLines(lines []string, i int) int {
	l := strings.TrimSpace(lines[i])
	switch {
	case !strings.HasPrefix(l, "On "):
		return 0
	case strings.HasSuffix(l, "wrote:"):
		return 1
	case i+1 < len(lines) && strings.HasSuffix(strings.TrimSpace(lines[i+1]), "wrote:"):
		return 2
	}
	return 0
}

// isStop reports whether a message asks to stop: its subject is a header
// unsubscribe (isUnsubscribe), or its own text holds a stop phrase.
func isStop(subject, body string) bool {
	return isUnsubscribe(subject) || isStopRequest(ownText(body))
}

// isUnsubscribe reports whether subject, trimmed and in lower case, is
// exactly "unsubscribe": what a mail program sends from the List-Unsubscribe
// header of the bot's email, with an empty body and no quoted message.
func isUnsubscribe(subject string) bool {
	return strings.ToLower(strings.TrimSpace(subject)) == "unsubscribe"
}

// isStopRequest reports whether text is just "stop" or contains a stop
// phrase, ignoring case, typographic apostrophes and hyphens ("opt-out").
func isStopRequest(text string) bool {
	t := strings.NewReplacer("’", "'", "-", " ").Replace(strings.ToLower(text))
	t = strings.Join(strings.Fields(t), " ")
	if strings.Trim(t, " .!") == "stop" {
		return true
	}
	for _, p := range stopPhrases {
		if strings.Contains(t, p) {
			return true
		}
	}
	return false
}

// act does what a reply's class calls for (PRD §5.6). A message on a browser
// network is answered through drafting (answer), and one of class other is
// shown to the owner as well.
func (s *Service) act(ctx context.Context, m message.Message, v verdict) error {
	lead, err := s.leads.Get(ctx, m.LeadID)
	if err != nil {
		return err
	}
	switch v.class {
	case "interested":
		if err := s.setStage(ctx, lead.ID, leads.StagePositive, "interested"); err != nil {
			return err
		}
		if err := s.answer(ctx, m, lead, purposeInterested, true); err != nil {
			return err
		}
		return s.notify.Alert(ctx, notify.KindHotLead, "Hot lead: "+lead.Name, v.summary, lead.ID)
	case "question":
		return s.answer(ctx, m, lead, purposeQuestion, true)
	case "not_now":
		if err := s.answer(ctx, m, lead, purposeNotNow, false); err != nil {
			return err
		}
		return s.scheduleFollowUp(ctx, m)
	case "not_interested":
		return s.setStage(ctx, lead.ID, leads.StageLost, "not_interested")
	case "stop":
		return s.honourStop(ctx, m, lead)
	case "other":
		if m.Channel != "email" {
			if err := s.messageSignal(ctx, m); err != nil {
				return err
			}
		}
		return s.notify.Alert(ctx, notify.KindNeedsReview, "Reply from "+lead.Name+" needs you", v.summary, lead.ID)
	}
	return nil // spam, out_of_office and bounce need nothing further
}

// answer has reply m answered: an email by a draft for approval here, and a
// message on a browser network by its message signal, which draft.social
// answers there.
func (s *Service) answer(ctx context.Context, m message.Message, lead leads.Lead, purpose string, urgent bool) error {
	if m.Channel == "email" {
		return s.draftReply(ctx, m, lead, purpose, urgent)
	}
	return s.messageSignal(ctx, m)
}

// messageSignal records browser message m as the message signal that lets
// the bot answer it (architecture-fleet §16.7).
func (s *Service) messageSignal(ctx context.Context, m message.Message) error {
	_, _, err := s.signals.Record(ctx, signals.Signal{LeadID: m.LeadID, Channel: m.Channel, Kind: "message",
		Text: m.Body, ExternalID: m.ExternalID, At: m.SentAt})
	return err
}

// scheduleFollowUp queues the one reminder a not_now reply earns.
func (s *Service) scheduleFollowUp(ctx context.Context, m message.Message) error {
	var days int
	if err := s.settings.Get(ctx, "follow_up_not_now_days", &days); err != nil {
		return err
	}
	_, err := s.jobs.Enqueue(ctx, "inbox.followup", leadPayload{LeadID: m.LeadID},
		jobs.RunAt(s.clock.Now().Add(time.Duration(days)*24*time.Hour)),
		jobs.DedupeKey("followup:"+strconv.FormatInt(m.ID, 10)))
	return err
}

// honourStop puts the sender's address, the lead and, for a business with
// its own domain, that domain on the do-not-contact list for good, and
// counts the request against the mailbox it arrived at. On a browser network
// the sender is a handle, which the guard shares with every bot of the
// fleet, and there is no mailbox.
func (s *Service) honourStop(ctx context.Context, m message.Message, lead leads.Lead) error {
	var from []safety.Suppression
	if m.From != "" {
		kind := "email"
		if m.Channel != "email" {
			kind = "handle"
		}
		from = append(from, safety.Suppression{Kind: kind, Value: m.From})
	}
	if err := s.suppressLead(ctx, lead, from, m.ID, "stop_request"); err != nil {
		return err
	}
	if m.Channel != "email" {
		return nil
	}
	return s.recordStop(ctx, m)
}

// suppressLead puts lead, the addresses and handles in from and, for a
// business with its own domain, that domain on the do-not-contact list for
// good, then moves the lead to do_not_contact with cause.
func (s *Service) suppressLead(ctx context.Context, lead leads.Lead, from []safety.Suppression, sourceID int64,
	cause string) error {
	sups := append([]safety.Suppression{{Kind: "lead"}}, from...)
	if lead.Kind == "business" && lead.Domain != "" && !leads.IsFreeMail(lead.Domain) {
		sups = append(sups, safety.Suppression{Kind: "domain", Value: lead.Domain})
	}
	for _, sup := range sups {
		sup.Reason, sup.LeadID, sup.SourceMessageID = "stop", lead.ID, sourceID
		if err := s.guard.Suppress(ctx, sup); err != nil {
			return err
		}
	}
	return s.setStage(ctx, lead.ID, leads.StageDoNotContact, cause)
}
