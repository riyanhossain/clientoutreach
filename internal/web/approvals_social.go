package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/drafting"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

type socialItemView struct {
	ActionBadge    string
	ReplyClass     string
	ReplyClassPill string
	Signal         *socialSignalView
}

type socialSignalView struct {
	Label, PillClass, When string
	Context, Quote         string
	Summary, Allows        string
	URL, ShortURL          string
	SafeURL                bool
}

func (s *Server) signalStore() *signals.Store {
	if s.d.Signals != nil {
		return s.d.Signals
	}
	return signals.New(s.d.DB, s.d.Log, s.d.Clock)
}

func (s *Server) socialQueueLine(ctx context.Context, it approval.Item, msgs []message.Message) (string, error) {
	ch, action := "linkedin", ""
	var msgID int64
	var to string
	if len(msgs) > 0 {
		ch, action, msgID, to = msgs[0].Channel, msgs[0].Action, msgs[0].ID, msgs[0].To
	}
	sg, ok, err := s.signalForMessage(ctx, it.LeadID, msgID, ch, action, to)
	if err != nil {
		return "", err
	}
	sigKind := ""
	if ok {
		sigKind = sg.Kind
	}
	actionLbl := socialActionLabel(action, sigKind)
	if !ok {
		return networkName(ch) + " " + strings.ToLower(actionLbl), nil
	}
	sigLbl, _, _ := signalMeta(sg.Kind, ch)
	return fmt.Sprintf("%s %s: %s", networkName(ch), strings.ToLower(actionLbl), strings.ToLower(sigLbl)), nil
}

func (s *Server) fillSocialItem(ctx context.Context, v *itemView, it approval.Item, msgs []message.Message,
	p settings.OwnerProfile, now time.Time) error {
	ch, action := "linkedin", ""
	var msgID int64
	var to string
	if len(msgs) > 0 {
		ch, action, msgID, to = msgs[0].Channel, msgs[0].Action, msgs[0].ID, msgs[0].To
	}
	sg, ok, err := s.signalForMessage(ctx, it.LeadID, msgID, ch, action, to)
	if err != nil {
		return err
	}
	sigKind := ""
	if ok {
		sigKind = sg.Kind
	}
	sv := &socialItemView{ActionBadge: networkName(ch) + " · " + socialActionLabel(action, sigKind)}
	if ok {
		sigView, clsLbl, clsPill, err := s.buildSocialSignalView(ctx, sg, now)
		if err != nil {
			return err
		}
		sv.Signal = sigView
		sv.ReplyClass, sv.ReplyClassPill = clsLbl, clsPill
	}
	v.Social = sv
	v.To = ""
	for _, m := range msgs {
		mv := newSocialMessageView(m, p)
		v.Blocked = v.Blocked || len(mv.Problems) > 0
		v.Messages = append(v.Messages, mv)
	}
	return nil
}

func (s *Server) buildSocialSignalView(ctx context.Context, sg signals.Signal, now time.Time) (*socialSignalView, string, string, error) {
	lbl, cls, allows := signalMeta(sg.Kind, sg.Channel)
	sv := &socialSignalView{
		Label: lbl, PillClass: cls, Allows: allows, Quote: strings.TrimSpace(sg.Text),
	}
	if !sg.At.IsZero() {
		sv.When = socialWhen(sg.At, now)
	}
	if safe := safePublishedURL(sg.URL); safe != "" {
		sv.URL, sv.ShortURL, sv.SafeURL = safe, shortURL(safe), true
	}
	if sg.Kind == "intent_post" && sg.CampaignID != 0 {
		note, err := s.campaignPhraseNote(ctx, sg.CampaignID, sg.Text, true)
		if err != nil {
			return nil, "", "", err
		}
		sv.Context = note
	}
	if sg.Kind == "connection_accepted" && sv.Quote == "" {
		sv.Summary = "Accepted your connection request on " + networkName(sg.Channel) + "."
	}
	var clsLbl, clsPill string
	if sg.Kind == "message" && sg.ExternalID != "" {
		if in, ok, err := s.d.Messages.FindByExternalID(ctx, sg.ExternalID); err != nil {
			return nil, "", "", err
		} else if ok && in.Classification != "" {
			clsLbl, clsPill = classLabel(in.Classification)
		}
	}
	return sv, clsLbl, clsPill, nil
}

func (s *Server) signalForMessage(ctx context.Context, leadID, msgID int64, ch, action, to string) (signals.Signal, bool, error) {
	list, err := s.signalStore().ListByLead(ctx, leadID)
	if err != nil {
		return signals.Signal{}, false, err
	}
	if msgID != 0 {
		var sigID sql.NullInt64
		err := s.d.DB.QueryRowContext(ctx, `SELECT json_extract(detail_json, '$.signal_id') FROM actions
			WHERE lead_id = ? AND type = 'draft.created' AND json_extract(detail_json, '$.message_id') = ?
			ORDER BY id DESC LIMIT 1`, leadID, msgID).Scan(&sigID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return signals.Signal{}, false, fmt.Errorf("finding signal for message %d: %w", msgID, err)
		}
		if sigID.Valid && sigID.Int64 != 0 {
			for _, sg := range list {
				if sg.ID == sigID.Int64 {
					return sg, true, nil
				}
			}
		}
	}
	return matchSignalFallback(list, ch, action, to)
}

func matchSignalFallback(list []signals.Signal, ch, action, to string) (signals.Signal, bool, error) {
	for i := len(list) - 1; i >= 0; i-- {
		sg := list[i]
		if ch != "" && sg.Channel != ch {
			continue
		}
		switch action {
		case "comment":
			if sg.Kind == "intent_post" && (to == "" || sg.URL == to) {
				return sg, true, nil
			}
		case "connect":
			if sg.Kind == "comment_reply" || sg.Kind == "intent_post" {
				return sg, true, nil
			}
		case "message":
			if sg.Kind == "message" || sg.Kind == "connection_accepted" {
				return sg, true, nil
			}
		}
	}
	if len(list) > 0 {
		return list[len(list)-1], true, nil
	}
	return signals.Signal{}, false, nil
}

func (s *Server) campaignPhraseNote(ctx context.Context, campaignID int64, text string, approval bool) (string, error) {
	var name, rawCfg string
	err := s.d.DB.QueryRowContext(ctx, `SELECT name, source_config_json FROM campaigns WHERE id = ?`,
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
	_ = json.Unmarshal([]byte(rawCfg), &cfg)
	if p := matchCampaignPhrase(cfg.Phrases, text); p != "" {
		if approval {
			return fmt.Sprintf("Matched campaign phrase %q in %s", p, name), nil
		}
		return fmt.Sprintf("Matched phrase %q in %s", p, name), nil
	}
	return "Matched a post in " + name, nil
}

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
		if len(words) > 0 && slices.IndexFunc(words, func(w string) bool { return !strings.Contains(lower, w) }) < 0 {
			return p
		}
	}
	if len(clean) == 1 {
		return clean[0]
	}
	return ""
}

func newSocialMessageView(m message.Message, p settings.OwnerProfile) messageView {
	words := message.WordCount(m.Body)
	chars := len(utf16.Encode([]rune(m.Body)))
	mv := messageView{
		ID:       m.ID,
		Body:     m.Body,
		Words:    words,
		Problems: drafting.ValidateSocial(m.Body, m.Action, p),
	}
	switch m.Action {
	case "connect":
		mv.Heading = "Connection request · Note"
		mv.Rule = fmt.Sprintf("%d of 200 characters · plain text, no links", chars)
	case "comment":
		mv.Heading = "Drafted comment"
		mv.Rule = fmt.Sprintf("%s (%d characters) · plain text, no links", count(words, "word", "words"), chars)
	default:
		mv.Heading = "Drafted message"
		mv.Rule = fmt.Sprintf("%s · plain text; may include your booking link", count(words, "word", "words"))
	}
	return mv
}

func signalMeta(kind, channel string) (label, pillClass, allows string) {
	switch kind {
	case "intent_post":
		return "Matching post", "data", "Allows a comment on that post, or a connection request"
	case "comment_reply":
		return "Replied to your comment", "data", "Allows a connection request whose note names the reply"
	case "connection_accepted":
		return "Accepted your connection request", "pos", "Allows a " + networkName(channel) + " message"
	case "message":
		return "Sent you a message", "pos", "Allows an answer message"
	default:
		return "Recorded signal", "", "Allows a browser action"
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

func socialWhen(t, now time.Time) string {
	t = t.In(now.Location())
	if sameDay(t, now) {
		return "Today, " + t.Format("15:04")
	}
	return t.Format("Mon 2 Jan, 15:04")
}
