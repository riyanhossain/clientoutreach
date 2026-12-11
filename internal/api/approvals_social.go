package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// approvalSocial is what a social item shows beyond its draft: the action,
// and the signal that allows it.
type approvalSocial struct {
	ActionBadge string          `json:"action_badge"`
	ReplyClass  string          `json:"reply_class,omitempty"`
	ReplyTone   string          `json:"reply_tone,omitempty"`
	Signal      *approvalSignal `json:"signal,omitempty"`
}

type approvalSignal struct {
	Label    string `json:"label"`
	Tone     string `json:"tone"`
	When     string `json:"when,omitempty"`
	Context  string `json:"context,omitempty"`
	Quote    string `json:"quote,omitempty"`
	Summary  string `json:"summary,omitempty"`
	Allows   string `json:"allows"`
	URL      string `json:"url,omitempty"` // only an http or https address
	ShortURL string `json:"short_url,omitempty"`
}

// socialFirst is the network, action, ID and target of a social item's draft.
func socialFirst(msgs []message.Message) (ch, action string, id int64, to string) {
	if len(msgs) == 0 {
		return "linkedin", "", 0, ""
	}
	return msgs[0].Channel, msgs[0].Action, msgs[0].ID, msgs[0].To
}

func (rd approvalReader) socialQueueLine(ctx context.Context, it approval.Item, msgs []message.Message) (string, error) {
	ch, action, msgID, to := socialFirst(msgs)
	sg, ok, err := rd.signalForMessage(ctx, it.LeadID, msgID, ch, action, to)
	if err != nil {
		return "", err
	}
	if !ok {
		return networkLabel(ch) + " " + strings.ToLower(socialActionLabel(action, "")), nil
	}
	sigLbl, _, _ := signalMeta(sg.Kind, ch)
	return fmt.Sprintf("%s %s: %s", networkLabel(ch), strings.ToLower(socialActionLabel(action, sg.Kind)),
		strings.ToLower(sigLbl)), nil
}

func (rd approvalReader) fillSocial(ctx context.Context, v *approvalItem, it approval.Item, msgs []message.Message,
	p settings.OwnerProfile) error {
	ch, action, msgID, to := socialFirst(msgs)
	sg, ok, err := rd.signalForMessage(ctx, it.LeadID, msgID, ch, action, to)
	if err != nil {
		return err
	}
	sigKind := ""
	if ok {
		sigKind = sg.Kind
	}
	v.Social = &approvalSocial{ActionBadge: networkLabel(ch) + " · " + socialActionLabel(action, sigKind)}
	if ok {
		if v.Social.Signal, err = rd.signalView(ctx, sg); err != nil {
			return err
		}
		if sg.Kind == "message" && sg.ExternalID != "" {
			in, found, err := rd.svc.Messages.FindByExternalID(ctx, sg.ExternalID)
			if err != nil {
				return err
			}
			if found && in.Classification != "" {
				v.Social.ReplyClass, v.Social.ReplyTone = replyClassLabel(in.Classification)
			}
		}
	}
	v.To = ""
	for _, m := range msgs {
		mv := newSocialMessage(m, p)
		v.Blocked = v.Blocked || len(mv.Problems) > 0
		v.Messages = append(v.Messages, mv)
	}
	return nil
}

func (rd approvalReader) signalView(ctx context.Context, sg signals.Signal) (*approvalSignal, error) {
	lbl, tone, allows := signalMeta(sg.Kind, sg.Channel)
	sv := &approvalSignal{Label: lbl, Tone: tone, Allows: allows, Quote: strings.TrimSpace(sg.Text)}
	if !sg.At.IsZero() {
		at := sg.At.In(rd.now.Location())
		sv.When = at.Format("Mon 2 Jan, 15:04")
		if sameDate(at, rd.now) {
			sv.When = "Today, " + at.Format("15:04")
		}
	}
	if raw := strings.TrimSpace(sg.URL); raw != "" {
		if u, err := url.Parse(raw); err == nil && u.Host != "" &&
			(strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) {
			sv.URL, sv.ShortURL = raw, raw[len(u.Scheme)+len("://"):]
		}
	}
	if sg.Kind == "intent_post" && sg.CampaignID != 0 {
		note, err := rd.campaignPhraseNote(ctx, sg.CampaignID, sg.Text)
		if err != nil {
			return nil, err
		}
		sv.Context = note
	}
	if sg.Kind == "connection_accepted" && sv.Quote == "" {
		sv.Summary = "Accepted your connection request on " + networkLabel(sg.Channel) + "."
	}
	return sv, nil
}

// signalForMessage finds the signal a social draft was written from: the one
// its draft.created action names, or else the latest that allows its action.
func (rd approvalReader) signalForMessage(ctx context.Context, leadID, msgID int64, ch, action, to string) (signals.Signal, bool, error) {
	list, err := rd.svc.Signals.ListByLead(ctx, leadID)
	if err != nil {
		return signals.Signal{}, false, err
	}
	if msgID != 0 {
		var sigID sql.NullInt64
		err := rd.svc.DB.QueryRowContext(ctx, `SELECT json_extract(detail_json, '$.signal_id') FROM actions
			WHERE lead_id = ? AND type = 'draft.created' AND json_extract(detail_json, '$.message_id') = ?
			ORDER BY id DESC LIMIT 1`, leadID, msgID).Scan(&sigID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return signals.Signal{}, false, fmt.Errorf("finding signal for message %d: %w", msgID, err)
		}
		if i := slices.IndexFunc(list, func(sg signals.Signal) bool { return sigID.Valid && sg.ID == sigID.Int64 }); i >= 0 {
			return list[i], true, nil
		}
	}
	for i := len(list) - 1; i >= 0; i-- {
		sg := list[i]
		if ch != "" && sg.Channel != ch {
			continue
		}
		switch {
		case action == "comment" && sg.Kind == "intent_post" && (to == "" || sg.URL == to),
			action == "connect" && (sg.Kind == "comment_reply" || sg.Kind == "intent_post"),
			action == "message" && (sg.Kind == "message" || sg.Kind == "connection_accepted"):
			return sg, true, nil
		}
	}
	if len(list) > 0 {
		return list[len(list)-1], true, nil
	}
	return signals.Signal{}, false, nil
}

// campaignPhraseNote says which of the campaign's phrases a post matched.
func (rd approvalReader) campaignPhraseNote(ctx context.Context, campaignID int64, text string) (string, error) {
	var name, rawCfg string
	err := rd.svc.DB.QueryRowContext(ctx, `SELECT name, source_config_json FROM campaigns WHERE id = ?`,
		campaignID).Scan(&name, &rawCfg)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading campaign %d: %w", campaignID, err)
	}
	var cfg struct {
		Phrases []string `json:"phrases"`
	}
	_ = json.Unmarshal([]byte(rawCfg), &cfg) // a config without phrases matches none
	if p := matchCampaignPhrase(cfg.Phrases, text); p != "" {
		return fmt.Sprintf("Matched campaign phrase %q in %s", p, name), nil
	}
	return "Matched a post in " + name, nil
}

// matchCampaignPhrase is the phrase text contains, or else the one whose
// words it all contains, or the only phrase there is.
func matchCampaignPhrase(phrases []string, text string) string {
	lower := strings.ToLower(text)
	var clean []string
	for _, p := range phrases {
		if p = strings.TrimSpace(p); p != "" {
			clean = append(clean, p)
		}
	}
	for _, p := range clean {
		if strings.Contains(lower, strings.ToLower(p)) {
			return p
		}
	}
	for _, p := range clean {
		words := strings.Fields(strings.ToLower(p))
		if len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(lower, w) }) {
			return p
		}
	}
	if len(clean) == 1 {
		return clean[0]
	}
	return ""
}

func newSocialMessage(m message.Message, p settings.OwnerProfile) approvalMessage {
	words := message.WordCount(m.Body)
	chars := len(utf16.Encode([]rune(m.Body)))
	mv := approvalMessage{ID: m.ID, Body: m.Body, Words: words,
		Problems: append([]string{}, drafting.ValidateSocial(m.Body, m.Action, p)...)}
	plural := fmt.Sprintf("%d words", words)
	if words == 1 {
		plural = "1 word"
	}
	switch m.Action {
	case "connect":
		mv.Heading = "Connection request · Note"
		mv.Rule = fmt.Sprintf("%d of 200 characters · plain text, no links", chars)
	case "comment":
		mv.Heading = "Drafted comment"
		mv.Rule = fmt.Sprintf("%s (%d characters) · plain text, no links", plural, chars)
	default:
		mv.Heading = "Drafted message"
		mv.Rule = plural + " · plain text; may include your booking link"
	}
	return mv
}

// signalMeta is a signal kind's label, its pill's tone, and what it allows.
func signalMeta(kind, channel string) (label, tone, allows string) {
	switch kind {
	case "intent_post":
		return "Matching post", "neutral", "Allows a comment on that post, or a connection request"
	case "comment_reply":
		return "Replied to your comment", "neutral", "Allows a connection request whose note names the reply"
	case "connection_accepted":
		return "Accepted your connection request", "positive", "Allows a " + networkLabel(channel) + " message"
	case "message":
		return "Sent you a message", "positive", "Allows an answer message"
	default:
		return "Recorded signal", "neutral", "Allows a browser action"
	}
}

func socialActionLabel(action, signalKind string) string {
	switch action {
	case "comment":
		return "Comment on post"
	case "connect":
		return "Connection request"
	case "message":
		if signalKind == "message" {
			return "Message (answer)"
		}
		return "Message"
	default:
		return "Action"
	}
}

func networkLabel(network string) string {
	switch network {
	case "linkedin":
		return "LinkedIn"
	case "bluesky":
		return "Bluesky"
	case "mastodon":
		return "Mastodon"
	}
	return network
}
