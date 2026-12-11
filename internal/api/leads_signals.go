package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// leadSignal is one LinkedIn (or other network) signal from the person, and
// the browser action it allows.
type leadSignal struct {
	Kind       string     `json:"kind"`
	Label      string     `json:"label"`
	ReplyClass string     `json:"reply_class"` // the class of a message signal's reply, once read
	ReplyLabel string     `json:"reply_label"`
	At         *time.Time `json:"at"` // null when the network gave no time
	Note       string     `json:"note"`
	Allows     string     `json:"allows"`
	Quote      string     `json:"quote"`
	URL        string     `json:"url"` // "" unless an http or https address
}

type signalRule struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Allows string `json:"allows"`
}

func addSignals(ctx context.Context, svc app.Services, leadID int64, d *leadDetail) error {
	list, err := svc.Signals.ListByLead(ctx, leadID)
	if err != nil || len(list) == 0 {
		return err
	}
	sameNet := list[0].Channel
	for _, sg := range list {
		if sg.Channel != sameNet {
			sameNet = ""
		}
		row, err := buildSignal(ctx, svc, sg)
		if err != nil {
			return err
		}
		d.Signals = append(d.Signals, row)
	}
	ruleChannel := list[0].Channel
	if sameNet != "" {
		d.SignalNetwork, ruleChannel = networkName(sameNet), sameNet
	}
	for _, kind := range []string{"intent_post", "comment_reply", "connection_accepted", "message"} {
		label, _, allows := signalMeta(kind, ruleChannel)
		d.SignalRules = append(d.SignalRules, signalRule{Kind: kind, Label: label, Allows: allows})
	}
	return nil
}

func buildSignal(ctx context.Context, svc app.Services, sg signals.Signal) (leadSignal, error) {
	label, _, allows := signalMeta(sg.Kind, sg.Channel)
	row := leadSignal{Kind: sg.Kind, Label: label, Allows: allows, Quote: strings.TrimSpace(sg.Text),
		URL: safePublishedURL(sg.URL)}
	if !sg.At.IsZero() {
		row.At = &sg.At
	}
	net := networkName(sg.Channel)
	switch sg.Kind {
	case "intent_post":
		if sg.CampaignID != 0 {
			note, err := campaignPhraseNote(ctx, svc.DB, sg.CampaignID, sg.Text)
			if err != nil {
				return leadSignal{}, err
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
			in, ok, err := svc.Messages.FindByExternalID(ctx, sg.ExternalID)
			if err != nil {
				return leadSignal{}, err
			}
			if ok && in.Classification != "" {
				row.ReplyClass, row.ReplyLabel = in.Classification, classLabel(in.Classification)
			}
		}
	default:
		row.Note = "Recorded on " + net
	}
	return row, nil
}

// campaignPhraseNote says which of the campaign's phrases a matching post
// contains, as the old lead screen did.
func campaignPhraseNote(ctx context.Context, db *sql.DB, campaignID int64, text string) (string, error) {
	var name, rawCfg string
	err := db.QueryRowContext(ctx, `SELECT name, source_config_json FROM campaigns WHERE id = ?`,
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
	// A campaign without phrases still names itself below.
	_ = json.Unmarshal([]byte(rawCfg), &cfg)
	if p := matchCampaignPhrase(cfg.Phrases, text); p != "" {
		return fmt.Sprintf("Matched phrase %q in %s", p, name), nil
	}
	return "Matched a post in " + name, nil
}

// safePublishedURL returns raw only when it is an http or https URL with a
// host. Anything else (javascript:, data:, relative paths) returns "".
func safePublishedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.Host == "" ||
		(!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return ""
	}
	return raw
}

func shortURL(raw string) string {
	for _, scheme := range []string{"https://", "http://"} {
		if strings.HasPrefix(strings.ToLower(raw), scheme) {
			return raw[len(scheme):]
		}
	}
	return raw
}
