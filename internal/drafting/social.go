package drafting

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	// maxSignalsPerRun bounds how many undrafted signals one draft.social pass
	// inspects, while still seeing later actions if an earlier action's cap is full.
	maxSignalsPerRun = 200

	// defaultEmailStepOneBrief matches campaign.defaultSteps()'s opening step so
	// email's default website-check brief is never forwarded into a social prompt.
	defaultEmailStepOneBrief = "One specific observation about their site, why it costs them customers, " +
		"a one-line offer. Under 90 words, plain text."
)

// Social drafts comments, connection requests and messages from undrafted
// browser-channel signals and queues each one for the owner's approval.
type Social struct {
	db        *sql.DB
	llm       llm.Client
	settings  *settings.Store
	signals   *signals.Store
	leads     *leads.Service
	campaigns *campaign.Service
	messages  *message.Store
	approvals *approval.Service
	log       *actionlog.Log
}

// NewSocial returns a Social drafter for the draft.social job. Time stamps
// are written by signals, messages, approvals and actionlog using their own
// clocks; the clock parameter keeps the constructor architecture-fleet §16.8 names.
func NewSocial(db *sql.DB, m llm.Client, st *settings.Store, sg *signals.Store, ld *leads.Service, cs *campaign.Service,
	ms *message.Store, a *approval.Service, l *actionlog.Log, _ clock.Clock) *Social {
	return &Social{
		db: db, llm: m, settings: st, signals: sg, leads: ld, campaigns: cs,
		messages: ms, approvals: a, log: l,
	}
}

// HandleSocial is the draft.social job handler. It reads undrafted signals
// oldest first, skips suppressed leads, respects each action's daily cap, and
// queues valid drafts as "social" approval items.
func (s *Social) HandleSocial(ctx context.Context, _ json.RawMessage) error {
	sgs, err := s.signals.Undrafted(ctx, maxSignalsPerRun)
	if err != nil {
		return fmt.Errorf("reading undrafted signals: %w", err)
	}
	if len(sgs) == 0 {
		return nil
	}
	profile, err := s.settings.Profile(ctx)
	if err != nil {
		return fmt.Errorf("reading owner profile: %w", err)
	}
	for _, sg := range sgs {
		if err := s.draftSignal(ctx, sg, profile); err != nil {
			return err
		}
	}
	return nil
}

func (s *Social) draftSignal(ctx context.Context, sg signals.Signal, profile settings.OwnerProfile) error {
	lead, err := s.leads.Get(ctx, sg.LeadID)
	if err != nil {
		return fmt.Errorf("reading lead %d for signal %d: %w", sg.LeadID, sg.ID, err)
	}
	ids, err := s.leads.Identities(ctx, sg.LeadID)
	if err != nil {
		return fmt.Errorf("reading identities of lead %d: %w", sg.LeadID, err)
	}
	suppressed, err := s.isSuppressed(ctx, lead, ids)
	if err != nil {
		return err
	}
	if suppressed {
		return s.markDrafted(ctx, sg.ID)
	}
	m, ok := motionFor(sg.Kind)
	if !ok {
		return s.escalate(ctx, sg, "", "", "invalid_draft", map[string]any{"signal_id": sg.ID, "kind": sg.Kind})
	}
	capPerDay, err := s.settings.CapFor(ctx, sg.Channel, m.action)
	if err != nil {
		return fmt.Errorf("reading cap for %s/%s: %w", sg.Channel, m.action, err)
	}
	queued, err := s.queuedCount(ctx, sg.Channel, m.action)
	if err != nil {
		return err
	}
	if queued >= capPerDay {
		return nil
	}
	target := targetFor(sg, m.action, ids)
	if target == "" {
		return s.escalate(ctx, sg, m.action, "", "no_target",
			map[string]any{"signal_id": sg.ID, "action": m.action})
	}
	return s.generateAndSave(ctx, sg, lead, m, target, profile)
}

func (s *Social) generateAndSave(ctx context.Context, sg signals.Signal, lead leads.Lead,
	m socialMotion, target string, profile settings.OwnerProfile) error {
	brief, err := s.campaignBrief(ctx, sg.CampaignID)
	if err != nil {
		return err
	}
	user, err := socialUserMessage(sg, lead, m, brief, profile)
	if err != nil {
		return err
	}
	resp, err := s.llm.Complete(ctx, llm.Request{
		Task: "draft", PromptID: socialPromptID, PromptVersion: socialPromptVersion,
		System: socialSystemPrompt, User: user, JSON: true, LeadID: sg.LeadID,
	})
	if err != nil {
		return fmt.Errorf("drafting %s for signal %d: %w", m.action, sg.ID, err)
	}
	reply, err := parseSocialReply(resp.Text)
	if err != nil {
		return s.escalate(ctx, sg, m.action, resp.Model, "invalid_draft",
			map[string]any{"signal_id": sg.ID, "action": m.action, "problems": []string{err.Error()}})
	}
	if len(reply.MissingFacts) > 0 {
		return s.escalate(ctx, sg, m.action, resp.Model, "missing_facts",
			map[string]any{"signal_id": sg.ID, "action": m.action, "missing_facts": reply.MissingFacts})
	}
	if probs := validateSocialDraft(reply.Body, m, profile); len(probs) > 0 {
		return s.escalate(ctx, sg, m.action, resp.Model, "invalid_draft",
			map[string]any{"signal_id": sg.ID, "action": m.action, "problems": probs})
	}
	return s.saveDraft(ctx, sg, m.action, target, reply.Body, resp.Model)
}

func (s *Social) saveDraft(ctx context.Context, sg signals.Signal, action, target, body, model string) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		msgID, err := s.messages.InsertTx(ctx, tx, message.Message{
			LeadID: sg.LeadID, Channel: sg.Channel, Direction: message.DirectionOut,
			Action: action, To: target, Body: body, Status: message.StatusDraft,
			PromptID: socialPromptID, PromptVersion: socialPromptVersion, Model: model,
		})
		if err != nil {
			return err
		}
		if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.DraftCreated, Channel: sg.Channel, CampaignID: sg.CampaignID,
			LeadID: sg.LeadID, PromptID: socialPromptID, PromptVersion: socialPromptVersion,
			Model: model, Result: actionlog.ResultSuccess,
			Detail: map[string]any{"message_id": msgID, "signal_id": sg.ID, "action": action},
		}); err != nil {
			return err
		}
		if _, err := s.approvals.SubmitTx(ctx, tx, approval.Item{Kind: "social", LeadID: sg.LeadID},
			[]int64{msgID}); err != nil {
			return err
		}
		return s.signals.SetDrafted(ctx, tx, sg.ID)
	})
	if err != nil {
		return fmt.Errorf("saving social draft for signal %d: %w", sg.ID, err)
	}
	return nil
}

// escalate records draft.escalated and marks the signal drafted in one
// transaction so failed signals are never queued and never retried every tick.
func (s *Social) escalate(ctx context.Context, sg signals.Signal, action, model, reason string,
	detail map[string]any) error {
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{
			Type: actionlog.DraftEscalated, Channel: sg.Channel, CampaignID: sg.CampaignID,
			LeadID: sg.LeadID, PromptID: socialPromptID, PromptVersion: socialPromptVersion,
			Model: model, Result: actionlog.ResultFailed, Reason: reason, Detail: detail,
		}); err != nil {
			return err
		}
		return s.signals.SetDrafted(ctx, tx, sg.ID)
	})
	if err != nil {
		return fmt.Errorf("escalating %s draft for signal %d: %w", action, sg.ID, err)
	}
	return nil
}

func (s *Social) markDrafted(ctx context.Context, signalID int64) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.signals.SetDrafted(ctx, tx, signalID)
	})
}

func (s *Social) queuedCount(ctx context.Context, channel, action string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages
		WHERE direction = ? AND channel = ? AND action = ? AND status IN (?, ?, ?)`,
		message.DirectionOut, channel, action,
		message.StatusDraft, message.StatusApproved, message.StatusScheduled).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting queued %s/%s drafts: %w", channel, action, err)
	}
	return n, nil
}

func (s *Social) isSuppressed(ctx context.Context, lead leads.Lead, ids []leads.Identity) (bool, error) {
	if lead.Stage == leads.StageDoNotContact {
		return true, nil
	}
	if ok, err := s.hasSuppression(ctx, "lead", strconv.FormatInt(lead.ID, 10)); err != nil || ok {
		return ok, err
	}
	if lead.Domain != "" {
		if ok, err := s.hasSuppression(ctx, "domain", strings.ToLower(lead.Domain)); err != nil || ok {
			return ok, err
		}
	}
	for _, id := range ids {
		if ok, err := s.identitySuppressed(ctx, id); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func (s *Social) identitySuppressed(ctx context.Context, id leads.Identity) (bool, error) {
	switch id.Kind {
	case "handle":
		h := normalizeSocialHandle(cmp.Or(id.Normalized, id.Value))
		if h == "" {
			return false, nil
		}
		return s.hasSuppression(ctx, "handle", h)
	case "email":
		addr := leads.NormalizeEmail(cmp.Or(id.Normalized, id.Value))
		if addr == "" {
			return false, nil
		}
		if ok, err := s.hasSuppression(ctx, "email", addr); err != nil || ok {
			return ok, err
		}
		if _, domain, ok := strings.Cut(addr, "@"); ok && domain != "" {
			return s.hasSuppression(ctx, "domain", domain)
		}
	case "url":
		dom := leads.NormalizeDomain(cmp.Or(id.Normalized, id.Value))
		if dom != "" {
			return s.hasSuppression(ctx, "domain", dom)
		}
	}
	return false, nil
}

func (s *Social) hasSuppression(ctx context.Context, kind, value string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM suppressions WHERE kind = ? AND value = ?)`, kind, value).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("checking %s suppression: %w", kind, err)
	}
	return exists, nil
}

func (s *Social) campaignBrief(ctx context.Context, campaignID int64) (string, error) {
	if campaignID == 0 {
		return "", nil
	}
	_, steps, variants, err := s.campaigns.Get(ctx, campaignID)
	if err != nil {
		return "", fmt.Errorf("reading campaign %d: %w", campaignID, err)
	}
	var parts []string
	for _, v := range variants {
		if v.Active {
			if b := strings.TrimSpace(v.Brief); b != "" {
				parts = append(parts, b)
			}
		}
	}
	if len(steps) > 0 && !(len(steps) == 3 && steps[0].Brief == defaultEmailStepOneBrief) {
		if b := strings.TrimSpace(steps[0].Brief); b != "" {
			parts = append(parts, b)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func targetFor(sg signals.Signal, action string, ids []leads.Identity) string {
	if action == "comment" {
		return strings.TrimSpace(sg.URL)
	}
	for _, id := range ids {
		if id.Channel == sg.Channel && id.Kind == "handle" {
			return normalizeSocialHandle(cmp.Or(id.Normalized, id.Value))
		}
	}
	return ""
}

func normalizeSocialHandle(s string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
}
