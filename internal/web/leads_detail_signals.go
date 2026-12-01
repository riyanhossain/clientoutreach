package web

import (
	"context"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

type leadSignalRow struct {
	Label, PillClass   string
	ReplyClass         string
	ReplyClassPill     string
	When, Note, Allows string
	Quote              string
	URL, ShortURL      string
	SafeURL            bool
}

type signalRuleRow struct {
	Label, PillClass, Allows string
}

type contactRow struct {
	Label, Value, Note string
}

func (s *Server) loadLeadSignals(ctx context.Context, l leads.Lead, now time.Time, v *leadView) error {
	list, err := s.signalStore().ListByLead(ctx, l.ID)
	if err != nil || len(list) == 0 {
		return err
	}
	sameNet := list[0].Channel
	for _, sg := range list {
		if sg.Channel != sameNet {
			sameNet = ""
		}
		row, err := s.buildLeadSignalRow(ctx, sg, now)
		if err != nil {
			return err
		}
		v.Signals = append(v.Signals, row)
	}
	if sameNet != "" {
		v.SignalNetwork = networkName(sameNet)
	}
	ruleChannel := sameNet
	if ruleChannel == "" {
		ruleChannel = list[0].Channel
	}
	for _, kind := range []string{"intent_post", "comment_reply", "connection_accepted", "message"} {
		lbl, cls, allows := signalMeta(kind, ruleChannel)
		v.SignalRules = append(v.SignalRules, signalRuleRow{Label: lbl, PillClass: cls, Allows: allows})
	}
	return nil
}

func (s *Server) buildLeadSignalRow(ctx context.Context, sg signals.Signal, now time.Time) (leadSignalRow, error) {
	lbl, cls, allows := signalMeta(sg.Kind, sg.Channel)
	row := leadSignalRow{
		Label: lbl, PillClass: cls, Allows: allows, Quote: strings.TrimSpace(sg.Text),
	}
	if !sg.At.IsZero() {
		row.When = socialWhen(sg.At, now)
	}
	if safe := safePublishedURL(sg.URL); safe != "" {
		row.URL, row.ShortURL, row.SafeURL = safe, shortURL(safe), true
	}
	net := networkName(sg.Channel)
	switch sg.Kind {
	case "intent_post":
		if sg.CampaignID != 0 {
			note, err := s.campaignPhraseNote(ctx, sg.CampaignID, sg.Text, false)
			if err != nil {
				return leadSignalRow{}, err
			}
			row.Note = note
		}
		if row.Note == "" {
			row.Note = "Matched a post on " + net
		}
	case "comment_reply":
		row.Note = "Answered your comment on " + net
	case "connection_accepted":
		row.Note = "Accepted your connection request on " + net
	case "message":
		row.Note = "Read from " + net + " inbox"
		if sg.ExternalID != "" {
			if in, ok, err := s.d.Messages.FindByExternalID(ctx, sg.ExternalID); err != nil {
				return leadSignalRow{}, err
			} else if ok && in.Classification != "" {
				row.ReplyClass, row.ReplyClassPill = classLabel(in.Classification)
			}
		}
	default:
		row.Note = "Recorded on " + net
	}
	return row, nil
}

func buildContactRows(ids []leads.Identity) []contactRow {
	var out []contactRow
	for _, id := range ids {
		switch id.Kind {
		case "email":
			note := ""
			if id.Published {
				note = "published on their site"
			}
			out = append(out, contactRow{Label: "Email", Value: id.Value, Note: note})
		case "handle":
			val := "Profile"
			if id.Published {
				val = "Published profile"
			}
			out = append(out, contactRow{Label: networkName(id.Channel), Value: val})
		default:
			out = append(out, contactRow{Label: networkName(id.Channel), Value: id.Value})
		}
	}
	return out
}

func socialTimelineMessage(m message.Message) (title, note, showLabel string) {
	net := networkName(m.Channel)
	showLabel = "Show the message"
	if m.Direction == "in" {
		return net + " message received", "On " + net, showLabel
	}
	note = "On " + net
	switch m.Action {
	case "comment":
		showLabel = "Show the comment"
		if safe := safePublishedURL(m.To); safe != "" {
			note = "On " + shortURL(safe)
		}
		return "Comment " + m.Status, note, showLabel
	case "connect":
		showLabel = "Show the note"
		return "Connection request " + m.Status, note, showLabel
	default:
		return net + " message " + m.Status, note, showLabel
	}
}

func socialDraftActionTitle(channel string, detail map[string]any) string {
	act, _ := detail["action"].(string)
	switch act {
	case "comment":
		return "Comment drafted"
	case "connect":
		return "Connection request drafted"
	default:
		return networkName(channel) + " message drafted"
	}
}
