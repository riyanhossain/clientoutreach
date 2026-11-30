package evidence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

const maxSubpages = 2

var subpageWords = []string{"about", "services", "team", "work", "contact"}

type gatherPayload struct {
	LeadID int64  `json:"lead_id"`
	Fit    string `json:"fit"`
}

type scorePayload struct {
	LeadID int64 `json:"lead_id"`
}

// Gatherer runs lead.evidence jobs, reading a lead's own website and storing
// verbatim quotes that bear on the brief.
type Gatherer struct {
	db    *sql.DB
	ck    *sitecheck.Checker
	model llm.Client
	leads *leads.Service
	queue *jobs.Queue
	log   *actionlog.Log
	clock clock.Clock
}

// NewGatherer returns a Gatherer using ck to read pages and model to pick
// verbatim quotes from them.
func NewGatherer(db *sql.DB, ck *sitecheck.Checker, model llm.Client, ld *leads.Service, q *jobs.Queue, l *actionlog.Log, c clock.Clock) *Gatherer {
	return &Gatherer{
		db:    db,
		ck:    ck,
		model: model,
		leads: ld,
		queue: q,
		log:   l,
		clock: c,
	}
}

// HandleGather handles a lead.evidence job. A lead no longer at found is left
// alone; a lead without a website fails permanently. Unreadable sites store
// nothing and still enqueue lead.score; model failures store nothing and
// return an error so the job retries.
func (g *Gatherer) HandleGather(ctx context.Context, payload json.RawMessage) error {
	var p gatherPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding lead.evidence payload: %w", err))
	}
	lead, err := g.leads.Get(ctx, p.LeadID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if lead.Stage != leads.StageFound {
		return nil
	}
	if strings.TrimSpace(lead.Website) == "" {
		return jobs.Permanent(fmt.Errorf("lead %d has no website", lead.ID))
	}

	pages, err := g.readSite(ctx, lead)
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		return g.save(ctx, lead.ID, nil, 0, 0, 0, "")
	}

	kept, dropped, modelName, err := g.extract(ctx, lead.ID, p.Fit, pages)
	if err != nil {
		return err
	}

	// AddIdentity runs its own transaction, and the SQLite pool holds one
	// connection, so identities are added after the model succeeds and right
	// before the evidence transaction. Repeating an identity on retry is a no-op.
	addresses, err := g.addEmails(ctx, lead.ID, pages)
	if err != nil {
		return err
	}
	return g.save(ctx, lead.ID, kept, len(pages), dropped, addresses, modelName)
}

// readSite reads the lead's website and up to maxSubpages same-domain links
// whose path names about, services, team, work or contact. Any page whose
// FinalURL leaves the lead's domain is discarded.
func (g *Gatherer) readSite(ctx context.Context, lead leads.Lead) ([]sitecheck.Page, error) {
	leadDomain := lead.Domain
	if leadDomain == "" {
		leadDomain = leads.NormalizeDomain(lead.Website)
	}
	if leadDomain == "" {
		return nil, nil
	}

	home, err := g.ck.Read(ctx, lead.Website)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, nil
	}
	if !sameDomain(home.FinalURL, leadDomain) {
		return nil, nil
	}

	pages := []sitecheck.Page{home}
	seenFinal := map[string]bool{home.FinalURL: true}
	for _, link := range selectSubpages(home, leadDomain) {
		sub, err := g.ck.Read(ctx, link)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		if !sameDomain(sub.FinalURL, leadDomain) || seenFinal[sub.FinalURL] {
			continue
		}
		seenFinal[sub.FinalURL] = true
		pages = append(pages, sub)
	}
	return pages, nil
}

func (g *Gatherer) extract(ctx context.Context, leadID int64, fit string, pages []sitecheck.Page) ([]Quote, int, string, error) {
	user, err := userMessage(fit, pages)
	if err != nil {
		return nil, 0, "", err
	}
	resp, err := g.model.Complete(ctx, llm.Request{
		Task:          "extract",
		PromptID:      promptID,
		PromptVersion: promptVersion,
		System:        systemPrompt,
		User:          user,
		JSON:          true,
		MaxTokens:     maxReplyTokens,
		LeadID:        leadID,
	})
	if err != nil {
		return nil, 0, "", fmt.Errorf("gathering evidence for lead %d: %w", leadID, err)
	}
	raw, err := parseReply(resp.Text)
	if err != nil {
		return nil, 0, "", fmt.Errorf("gathering evidence for lead %d: %w", leadID, err)
	}
	kept, dropped := filterQuotes(raw, pages)
	return kept, dropped, resp.Model, nil
}

func (g *Gatherer) addEmails(ctx context.Context, leadID int64, pages []sitecheck.Page) (int, error) {
	seen := map[string]bool{}
	added := 0
	for _, p := range pages {
		for _, raw := range p.Emails {
			addr := leads.NormalizeEmail(raw)
			if addr == "" || seen[addr] {
				continue
			}
			seen[addr] = true
			err := g.leads.AddIdentity(ctx, leads.Identity{
				LeadID:    leadID,
				Channel:   "email",
				Kind:      "email",
				Value:     addr,
				Published: true,
			})
			if errors.Is(err, leads.ErrIdentityTaken) {
				continue
			}
			if err != nil {
				return 0, err
			}
			added++
		}
	}
	return added, nil
}

func (g *Gatherer) save(ctx context.Context, leadID int64, quotes []Quote, pages, dropped, addresses int, modelName string) error {
	now := g.clock.Now()
	return store.InTx(ctx, g.db, func(tx *sql.Tx) error {
		for _, q := range quotes {
			q.LeadID = leadID
			q.FoundAt = now
			if err := Add(ctx, tx, q); err != nil {
				return err
			}
		}
		entry := actionlog.Entry{
			Type:   actionlog.EvidenceGathered,
			LeadID: leadID,
			Detail: map[string]any{
				"pages":          pages,
				"quotes_kept":    len(quotes),
				"quotes_dropped": dropped,
				"addresses":      addresses,
			},
		}
		if pages > 0 {
			entry.PromptID = promptID
			entry.PromptVersion = promptVersion
			entry.Model = modelName
		}
		if _, err := g.log.RecordTx(ctx, tx, entry); err != nil {
			return err
		}
		_, err := g.queue.EnqueueTx(ctx, tx, "lead.score", scorePayload{LeadID: leadID},
			jobs.DedupeKey(fmt.Sprintf("score:%d", leadID)))
		return err
	})
}

func selectSubpages(home sitecheck.Page, leadDomain string) []string {
	seen := map[string]bool{home.FinalURL: true}
	var out []string
	for _, link := range home.Links {
		if len(out) == maxSubpages {
			break
		}
		if seen[link] || !sameDomain(link, leadDomain) || !interestingPath(link) {
			continue
		}
		seen[link] = true
		out = append(out, link)
	}
	return out
}

func sameDomain(rawURL, leadDomain string) bool {
	return leadDomain != "" && leads.NormalizeDomain(rawURL) == leadDomain
}

func interestingPath(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	path := strings.ToLower(u.Path)
	for _, word := range subpageWords {
		if strings.Contains(path, word) {
			return true
		}
	}
	return false
}
