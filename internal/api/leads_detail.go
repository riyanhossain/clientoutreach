package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// leadDetail is everything the lead screen shows: the conversation and the
// drafted answer, everything that happened, the sequence strip, why it
// qualified, the evidence, how to reach them, the LinkedIn signals, its
// verdict and whether a first email may go to it.
type leadDetail struct {
	Lead          leadInfo          `json:"lead"`
	Stages        []stageOption     `json:"stages"`
	Conversation  []convoMessage    `json:"conversation"`
	Answer        *draftedAnswer    `json:"answer"` // null when no answer waits
	Timeline      []timelineEntry   `json:"timeline"`
	Strip         *leadStrip        `json:"strip"` // null before the first step
	Checked       bool              `json:"checked"`
	Findings      []finding         `json:"findings"`
	Quotes        []quote           `json:"quotes"`
	EvidenceFrom  string            `json:"evidence_from"`
	Contacts      []contact         `json:"contacts"`
	Signals       []leadSignal      `json:"signals"`
	SignalNetwork string            `json:"signal_network"` // set when every signal is on one network
	SignalRules   []signalRule      `json:"signal_rules"`
	Verification  *verificationJSON `json:"verification"` // null before the lead's first verdict
	Contact       contactJSON       `json:"contact"`
}

type leadInfo struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	Place       string      `json:"place"` // site, city and country
	Website     string      `json:"website"`
	Segment     string      `json:"segment"`
	Source      string      `json:"source"`
	Stage       leads.Stage `json:"stage"`
	StageLabel  string      `json:"stage_label"`
	Score       *int        `json:"score"`
	ScoreReason string      `json:"score_reason"`
}

type convoMessage struct {
	ID         int64     `json:"id"`
	Direction  string    `json:"direction"`
	Channel    string    `json:"channel"`
	StepNo     int       `json:"step_no"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Subject    string    `json:"subject"`
	Body       string    `json:"body"`
	At         time.Time `json:"at"`
	Class      string    `json:"class"`
	ClassLabel string    `json:"class_label"`
}

type draftedAnswer struct {
	ItemID    int64     `json:"item_id"`
	MessageID int64     `json:"message_id"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	Since     time.Time `json:"since"`
}

type finding struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type quote struct {
	BearsOn    string    `json:"bears_on"`
	BearsLabel string    `json:"bears_label"`
	Quote      string    `json:"quote"`
	PageURL    string    `json:"page_url"`
	PageLabel  string    `json:"page_label"`
	SafeURL    bool      `json:"safe_url"` // http or https, so the screen may link it
	FoundAt    time.Time `json:"found_at"`
}

type contact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

func (s *server) lead(w http.ResponseWriter, r *http.Request, _ *app.App, svc app.Services) {
	id, ok := leadID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	l, err := svc.Leads.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		noSuchLead(w)
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	d, err := buildLead(ctx, svc, l)
	if err != nil {
		internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func buildLead(ctx context.Context, svc app.Services, l leads.Lead) (leadDetail, error) {
	goal, err := svc.Settings.BotGoal(ctx)
	if err != nil {
		return leadDetail{}, err
	}
	d := leadDetail{Stages: stageOptions(goal), Findings: []finding{}, Quotes: []quote{}, Contacts: []contact{},
		Signals: []leadSignal{}, SignalRules: []signalRule{},
		Lead: leadInfo{ID: l.ID, Name: l.Name, Place: leadPlace(l), Website: l.Website, Segment: l.Segment,
			Source: l.Source, Stage: l.Stage, StageLabel: goalStageLabel(l.Stage, goal), Score: score(l),
			ScoreReason: l.ScoreReason}}
	ids, err := svc.Leads.Identities(ctx, l.ID)
	if err != nil {
		return d, err
	}
	d.Contacts = append(d.Contacts, contacts(ids)...)
	check, ok, err := sitecheck.Latest(ctx, svc.DB, l.ID)
	if err != nil {
		return d, err
	}
	d.Checked = ok
	for _, f := range check.Findings {
		d.Findings = append(d.Findings, finding{Label: findingLabel(f.Code), Detail: f.Detail})
	}
	msgs, err := svc.Messages.ListByLead(ctx, l.ID)
	if err != nil {
		return d, err
	}
	d.Conversation = conversation(msgs)
	if d.Answer, err = pendingDraft(ctx, svc, l.ID); err != nil {
		return d, err
	}
	d.Strip = sequenceStrip(msgs, svc.Clock.Now())
	if err := addQuotes(ctx, svc, l, &d); err != nil {
		return d, err
	}
	if err := addSignals(ctx, svc, l.ID, &d); err != nil {
		return d, err
	}
	if err := addVerdict(ctx, svc, l.ID, &d); err != nil {
		return d, err
	}
	actions, err := svc.Log.List(ctx, actionlog.Filter{LeadID: l.ID, Limit: timelineLimit})
	if err != nil {
		return d, err
	}
	d.Timeline = timeline(actions, msgs, goal)
	return d, nil
}

// conversation is what was said, oldest first: every message sent to the
// lead and every reply.
func conversation(msgs []message.Message) []convoMessage {
	out := []convoMessage{}
	for _, m := range msgs {
		if m.Direction != "in" && m.Status != message.StatusSent {
			continue
		}
		out = append(out, convoMessage{ID: m.ID, Direction: m.Direction, Channel: m.Channel, StepNo: m.StepNo,
			From: m.From, To: m.To, Subject: m.Subject, Body: m.Body, At: messageTime(m),
			Class: m.Classification, ClassLabel: classLabel(m.Classification)})
	}
	return out
}

// pendingDraft is the lead's drafted answer waiting in the approval queue,
// if there is one.
func pendingDraft(ctx context.Context, svc app.Services, leadID int64) (*draftedAnswer, error) {
	items, err := svc.Approvals.Pending(ctx)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.LeadID != leadID || it.Kind != "reply" {
			continue
		}
		_, ms, err := svc.Approvals.Get(ctx, it.ID)
		if err != nil || len(ms) == 0 {
			return nil, err
		}
		return &draftedAnswer{ItemID: it.ID, MessageID: ms[0].ID, Subject: ms[0].Subject, Body: ms[0].Body,
			Since: it.CreatedAt}, nil
	}
	return nil, nil
}

func addQuotes(ctx context.Context, svc app.Services, l leads.Lead, d *leadDetail) error {
	quotes, err := evidence.ForLead(ctx, svc.DB, l.ID)
	if err != nil {
		return err
	}
	for _, q := range quotes {
		label, safe := shortPageURL(q.PageURL)
		d.Quotes = append(d.Quotes, quote{BearsOn: q.BearsOn, BearsLabel: bearsOnLabel(q.BearsOn), Quote: q.Quote,
			PageURL: q.PageURL, PageLabel: label, SafeURL: safe, FoundAt: q.FoundAt})
	}
	if len(quotes) > 0 {
		d.EvidenceFrom = cmp.Or(l.Domain, l.Website, l.Name)
	}
	return nil
}

func contacts(ids []leads.Identity) []contact {
	var out []contact
	for _, id := range ids {
		switch id.Kind {
		case "email":
			note := ""
			if id.Published {
				note = "published on their site"
			}
			out = append(out, contact{Label: "Email", Value: id.Value, Note: note})
		case "handle":
			val := "Profile"
			if id.Published {
				val = "Published profile"
			}
			out = append(out, contact{Label: networkName(id.Channel), Value: val})
		default:
			out = append(out, contact{Label: networkName(id.Channel), Value: id.Value})
		}
	}
	return out
}

// leadPlace is the lead's site and place, as the screen's subtitle.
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
	labels := map[string]string{sitecheck.Unreachable: "Could not be reached", sitecheck.NoHTTPS: "No HTTPS",
		sitecheck.NotMobile: "Not usable on a phone", sitecheck.Slow: "Slow",
		sitecheck.BrokenAssets: "Broken images or files", "outdated_year": "Out-of-date year",
		"outdated_platform": "Old platform"}
	return cmp.Or(labels[code], code)
}

func bearsOnLabel(bearsOn string) string {
	labels := map[string]string{"what": "What they do", "who": "Who they serve", "need": "Visible need"}
	return cmp.Or(labels[bearsOn], "Quote")
}

// shortPageURL is a quote's page without its scheme, and whether it is an
// http or https address the screen may link.
func shortPageURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw, false
	}
	return u.Host + strings.TrimSuffix(u.RequestURI(), "/"), true
}

func networkName(network string) string {
	names := map[string]string{"linkedin": "LinkedIn", "bluesky": "Bluesky", "mastodon": "Mastodon"}
	return cmp.Or(names[network], network)
}
