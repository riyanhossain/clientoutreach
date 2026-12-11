// Package drafting writes an enrolled lead's whole email sequence with one
// model call and queues it for the owner's approval as one item. Drafts may
// state facts only from the owner profile, the bot's brief and stored
// observations about the lead: its site check and evidence quotes
// (architecture §9, invariant 5, widened by architecture-fleet §14.7), so code
// checks every reply before anything is stored, and appends the footer itself.
package drafting

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const (
	channel       = "email"
	reasonInvalid = "draft_invalid"
)

// Service drafts sequences for enrolments.
type Service struct {
	db        *sql.DB
	llm       llm.Client
	settings  *settings.Store
	campaigns *campaign.Service
	leads     *leads.Service
	messages  *message.Store
	approvals *approval.Service
	notify    *notify.Notifier
	log       *actionlog.Log
	clock     clock.Clock
}

// New returns a Service over db.
func New(db *sql.DB, lc llm.Client, st *settings.Store, cs *campaign.Service, ld *leads.Service,
	ms *message.Store, ap *approval.Service, n *notify.Notifier, l *actionlog.Log, c clock.Clock) *Service {
	return &Service{db: db, llm: lc, settings: st, campaigns: cs, leads: ld, messages: ms, approvals: ap,
		notify: n, log: l, clock: c}
}

// sequence is what one enrolment's drafts are written from. A non-empty
// brief selects version 2 of both prompts.
type sequence struct {
	en       campaign.Enrollment
	lead     leads.Lead
	to       string
	steps    []campaign.Step
	brief    string
	quotes   []evidence.Quote
	findings []sitecheck.Finding
	profile  settings.OwnerProfile
	user     string
}

// draft writes and queues the sequence of enrolment id. Outcomes the owner
// must act on are recorded and return nil; only errors worth a retry, such
// as a model, budget or database failure, are returned.
func (s *Service) draft(ctx context.Context, id int64) error {
	en, err := s.campaigns.Enrollment(ctx, id)
	if err != nil {
		return err
	}
	if en.Status != "drafting" {
		return nil
	}
	p, err := s.settings.Profile(ctx)
	if err != nil {
		return fmt.Errorf("reading the owner profile: %w", err)
	}
	brief, err := s.settings.BotBrief(ctx)
	if err != nil {
		return fmt.Errorf("reading the brief: %w", err)
	}
	if missing := p.Missing(); len(missing) > 0 {
		// The enrolment stays in drafting; campaign.enroll re-enqueues it.
		_, version := draftPrompt(brief)
		if err := s.escalate(ctx, en, version, "profile_incomplete", map[string]any{"missing": missing}); err != nil {
			return err
		}
		return s.notify.Alert(ctx, notify.KindNeedsReview, "Complete your profile before drafts can be written",
			"Missing: "+strings.Join(missing, ", "), en.LeadID)
	}
	seq, ok, err := s.load(ctx, en, p, brief)
	if err != nil {
		return err
	}
	if !ok {
		return s.campaigns.Stop(ctx, en.ID, reasonInvalid)
	}
	return s.write(ctx, seq)
}

// load gathers the lead, its recipient address, the campaign steps, its
// evidence and the prompt. It reports false when the lead has no address a
// first email may go to.
func (s *Service) load(ctx context.Context, en campaign.Enrollment, p settings.OwnerProfile,
	brief string) (sequence, bool, error) {
	lead, err := s.leads.Get(ctx, en.LeadID)
	if err != nil {
		return sequence{}, false, err
	}
	ids, err := s.leads.Identities(ctx, lead.ID)
	if err != nil {
		return sequence{}, false, err
	}
	contactable, _, err := s.campaigns.Contactable(ctx, lead.ID)
	if err != nil {
		return sequence{}, false, err
	}
	to, ok := recipient(lead, ids, contactable)
	if !ok {
		return sequence{}, false, nil
	}
	_, steps, variants, err := s.campaigns.Get(ctx, en.CampaignID)
	if err != nil {
		return sequence{}, false, err
	}
	var variantBrief string
	if i := slices.IndexFunc(variants, func(v campaign.Variant) bool { return v.ID == en.VariantID }); i >= 0 {
		variantBrief = variants[i].Brief
	}
	check, _, err := sitecheck.Latest(ctx, s.db, lead.ID)
	if err != nil {
		return sequence{}, false, err
	}
	var quotes []evidence.Quote
	if brief != "" {
		if quotes, err = evidence.ForLead(ctx, s.db, lead.ID); err != nil {
			return sequence{}, false, err
		}
	}
	user, err := userMessage(lead, brief, quotes, check.Findings, steps, variantBrief, p)
	if err != nil {
		return sequence{}, false, err
	}
	return sequence{en: en, lead: lead, to: to, steps: steps, brief: brief, quotes: quotes, findings: check.Findings,
		profile: p, user: user}, true, nil
}

// recipient picks, among the contactable addresses, the lead's email address
// to write to: a published one before an unpublished one, and among those,
// one at the lead's own domain before one elsewhere, such as free mail.
func recipient(lead leads.Lead, ids []leads.Identity, contactable []string) (string, bool) {
	best, bestRank := "", -1
	for _, id := range ids {
		if id.Kind != "email" || !slices.Contains(contactable, id.Value) {
			continue
		}
		rank := 0
		if id.Published {
			rank = 2
		}
		if _, domain, _ := strings.Cut(id.Normalized, "@"); domain == lead.Domain {
			rank++
		}
		if rank > bestRank {
			best, bestRank = id.Value, rank
		}
	}
	return best, bestRank >= 0
}

// write makes at most two drafting calls, the second only when code rejected
// the first reply, listing why, and then the fact check of a trusted
// campaign's sequence.
func (s *Service) write(ctx context.Context, seq sequence) error {
	reply, model, probs, err := s.complete(ctx, seq, seq.user)
	if err != nil {
		return err
	}
	if len(probs) > 0 && len(reply.MissingFacts) == 0 {
		if reply, model, probs, err = s.complete(ctx, seq, retryMessage(seq.user, probs)); err != nil {
			return err
		}
	}
	switch {
	case len(reply.MissingFacts) > 0:
		return s.escalateMissingFacts(ctx, seq, reply.MissingFacts)
	case len(probs) > 0:
		_, version := draftPrompt(seq.brief)
		if err := s.escalate(ctx, seq.en, version, "invalid_draft", map[string]any{"problems": probs}); err != nil {
			return err
		}
		return s.campaigns.Stop(ctx, seq.en.ID, reasonInvalid)
	}
	matched, err := s.checkFacts(ctx, seq, reply)
	if err != nil {
		return err
	}
	return s.save(ctx, seq, reply, model, matched)
}

func (s *Service) complete(ctx context.Context, seq sequence, user string) (draftReply, string, []string, error) {
	system, version := draftPrompt(seq.brief)
	resp, err := s.llm.Complete(ctx, llm.Request{Task: "draft", PromptID: promptID, PromptVersion: version,
		System: system, User: user, JSON: true, LeadID: seq.lead.ID})
	if err != nil {
		return draftReply{}, "", nil, fmt.Errorf("drafting enrolment %d: %w", seq.en.ID, err)
	}
	reply, probs := parseReply(resp.Text, seq)
	return reply, resp.Model, probs, nil
}

func (s *Service) escalateMissingFacts(ctx context.Context, seq sequence, facts []string) error {
	_, version := draftPrompt(seq.brief)
	if err := s.escalate(ctx, seq.en, version, "missing_facts", map[string]any{"missing_facts": facts}); err != nil {
		return err
	}
	err := s.notify.Alert(ctx, notify.KindNeedsReview, "Drafts for "+seq.lead.Name+" need facts you have not given",
		"Add these to your profile, then enrol the lead again: "+strings.Join(facts, "; "), seq.lead.ID)
	if err != nil {
		return err
	}
	return s.campaigns.Stop(ctx, seq.en.ID, reasonInvalid)
}

func (s *Service) escalate(ctx context.Context, en campaign.Enrollment, version int, reason string,
	detail map[string]any) error {
	_, err := s.log.Record(ctx, actionlog.Entry{Type: actionlog.DraftEscalated, Channel: channel,
		CampaignID: en.CampaignID, LeadID: en.LeadID, VariantID: en.VariantID, PromptID: promptID,
		PromptVersion: version, Result: actionlog.ResultFailed, Reason: reason, Detail: detail})
	return err
}

// save stores one draft per step, moves the enrolment to pending_approval
// and submits the sequence, all in one transaction. The enrolment moves
// before SubmitTx so that a trusted approval, which happens inside it, has the
// last word.
func (s *Service) save(ctx context.Context, seq sequence, reply draftReply, model string, factsMatched bool) error {
	slices.SortFunc(reply.Steps, func(a, b draftStep) int { return cmp.Compare(a.StepNo, b.StepNo) })
	footer := message.Footer(seq.profile)
	_, version := draftPrompt(seq.brief)
	err := store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		ids := make([]int64, 0, len(reply.Steps))
		for _, st := range reply.Steps {
			var builtOn string
			if st.StepNo == 1 {
				builtOn = strings.TrimSpace(reply.BuiltOn)
			}
			id, err := s.messages.InsertTx(ctx, tx, message.Message{LeadID: seq.lead.ID, EnrollmentID: seq.en.ID,
				Channel: channel, Direction: message.DirectionOut, StepNo: st.StepNo, To: seq.to,
				Subject: strings.TrimSpace(st.Subject), Body: strings.TrimSpace(st.Body) + footer,
				Status: message.StatusDraft, PromptID: promptID, PromptVersion: version, Model: model,
				BuiltOn: builtOn})
			if err != nil {
				return err
			}
			if _, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.DraftCreated, Channel: channel,
				CampaignID: seq.en.CampaignID, LeadID: seq.lead.ID, VariantID: seq.en.VariantID,
				PromptID: promptID, PromptVersion: version, Model: model, Result: actionlog.ResultSuccess,
				Detail: map[string]any{"message_id": id, "step_no": st.StepNo}}); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		res, err := tx.ExecContext(ctx, `UPDATE enrollments SET status = 'pending_approval', updated_at = ?
			WHERE id = ? AND status = 'drafting'`, store.Ms(s.clock.Now()), seq.en.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return cmp.Or(err, errors.New("enrolment left drafting while it was being drafted"))
		}
		_, err = s.approvals.SubmitTx(ctx, tx, approval.Item{Kind: "sequence", EnrollmentID: seq.en.ID,
			LeadID: seq.lead.ID, FactsMatched: factsMatched}, ids)
		return err
	})
	if err != nil {
		return fmt.Errorf("saving drafts of enrolment %d: %w", seq.en.ID, err)
	}
	return nil
}
