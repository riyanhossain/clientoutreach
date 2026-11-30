// Package web turns approved public listing pages and business websites into
// leads through sitecheck.Read and one extraction call per page. Shared
// platforms and commercial directories are never fetched, and listing-page
// contact addresses are never kept.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

const (
	modeListing = "listing"
	modeSite    = "site"
)

type readPayload struct {
	CampaignID int64  `json:"campaign_id"`
	URL        string `json:"url"`
	As         string `json:"as"`
	Fit        string `json:"fit"`
}

type evidencePayload struct {
	LeadID int64  `json:"lead_id"`
	Fit    string `json:"fit"`
}

// Source handles source.web.read jobs, turning approved listing pages into
// per-site reads and business sites into leads queued for evidence gathering.
type Source struct {
	leads *leads.Service
	ck    *sitecheck.Checker
	model llm.Client
	queue *jobs.Queue
	log   *actionlog.Log
	clock clock.Clock
}

// New returns a web Source reading pages with ck, extracting with model,
// storing leads in ld and enqueueing follow-on jobs on q.
func New(ld *leads.Service, ck *sitecheck.Checker, model llm.Client, q *jobs.Queue, l *actionlog.Log, c clock.Clock) *Source {
	return &Source{leads: ld, ck: ck, model: model, queue: q, log: l, clock: c}
}

// HandleRead handles a source.web.read job. Blocked platforms and directories
// are never fetched. Unreadable pages record source.page_read and finish
// without retrying; model errors store nothing and return an error so the job
// retries.
func (s *Source) HandleRead(ctx context.Context, payload json.RawMessage) error {
	var p readPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding source.web.read payload: %w", err))
	}
	if p.As != modeListing && p.As != modeSite {
		return jobs.Permanent(fmt.Errorf("source.web.read: unknown mode %q", p.As))
	}
	u, ok := parseTargetURL(p.URL)
	if !ok {
		return jobs.Permanent(errors.New("source.web.read: invalid address"))
	}
	if isBlockedHost(u.Hostname()) {
		return s.recordSkip(ctx, p.CampaignID, "blocked_host", zeroCounts(p.As))
	}

	page, err := s.ck.Read(ctx, u.String())
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return s.recordSkip(ctx, p.CampaignID, "unreadable", zeroCounts(p.As))
	}
	if isBlockedURL(page.FinalURL) {
		return s.recordSkip(ctx, p.CampaignID, "blocked_host", zeroCounts(p.As))
	}
	if p.As == modeListing {
		return s.readListing(ctx, p, page)
	}
	return s.readSite(ctx, p, page)
}

func (s *Source) readListing(ctx context.Context, p readPayload, page sitecheck.Page) error {
	candidates, allowed := eligibleLinks(page, p.URL)
	if len(candidates) == 0 {
		return s.recordSkip(ctx, p.CampaignID, "no_links", map[string]any{
			"links": len(page.Links), "queued": 0, "dropped": len(page.Links),
		})
	}
	user, err := listingUserMessage(page.FinalURL, page.Text, candidates)
	if err != nil {
		return err
	}
	resp, err := s.extract(ctx, listingSystemPrompt, user)
	if err != nil {
		return fmt.Errorf("reading listing page: %w", err)
	}
	businesses, err := parseListingReply(resp.Text)
	if err != nil {
		return fmt.Errorf("reading listing page: %w", err)
	}

	seen := map[string]bool{}
	queued, dropped := 0, 0
	for _, b := range businesses {
		site := strings.TrimSpace(b.Website)
		if !allowed[site] || isBlockedURL(site) || seen[site] {
			dropped++
			continue
		}
		seen[site] = true
		next := readPayload{CampaignID: p.CampaignID, URL: site, As: modeSite, Fit: p.Fit}
		key := fmt.Sprintf("web.read:%d:%s:%s", p.CampaignID, modeSite, site)
		if _, err := s.queue.Enqueue(ctx, "source.web.read", next, jobs.DedupeKey(key)); err != nil {
			return err
		}
		queued++
	}
	return s.recordRead(ctx, actionlog.Entry{
		CampaignID: p.CampaignID, Model: resp.Model, Result: actionlog.ResultSuccess,
		Detail: map[string]any{"links": len(page.Links), "queued": queued, "dropped": dropped},
	})
}

func (s *Source) readSite(ctx context.Context, p readPayload, page sitecheck.Page) error {
	domain, origin := leads.NormalizeDomain(page.FinalURL), originOf(page.FinalURL)
	if domain == "" || origin == "" {
		return s.recordSkip(ctx, p.CampaignID, "invalid_domain", zeroCounts(modeSite))
	}
	if strings.TrimSpace(page.Text) == "" {
		return s.recordSkip(ctx, p.CampaignID, "empty_page", zeroCounts(modeSite))
	}
	user, err := siteUserMessage(page.FinalURL, page.Text)
	if err != nil {
		return err
	}
	resp, err := s.extract(ctx, siteSystemPrompt, user)
	if err != nil {
		return fmt.Errorf("reading business site: %w", err)
	}
	info, err := parseSiteReply(resp.Text)
	if err != nil {
		return fmt.Errorf("reading business site: %w", err)
	}
	if !info.OwnSite || info.Name == "" {
		return s.recordRead(ctx, actionlog.Entry{
			CampaignID: p.CampaignID, Model: resp.Model, Result: actionlog.ResultSuccess,
			Reason: "not_own_site", Detail: map[string]any{"leads": 0, "addresses": 0},
		})
	}
	return s.storeLead(ctx, p, page, domain, origin, info, resp.Model)
}

func (s *Source) storeLead(ctx context.Context, p readPayload, page sitecheck.Page, domain, origin string, info siteReply, modelName string) error {
	ids := emailIdentities(page.Emails)
	lead, _, err := s.leads.Upsert(ctx, leads.NewLead{
		Kind:       "business",
		Name:       info.Name,
		Website:    origin,
		Country:    countryFromPage(page.Text, info.Address, info.Country),
		City:       info.City,
		Segment:    "A",
		Source:     "web",
		SourceRef:  domain,
		Identities: ids,
	})
	if err != nil {
		return err
	}
	if lead.Stage == leads.StageFound {
		_, err = s.queue.Enqueue(ctx, "lead.evidence", evidencePayload{LeadID: lead.ID, Fit: p.Fit},
			jobs.DedupeKey("evidence:"+strconv.FormatInt(lead.ID, 10)))
		if err != nil {
			return err
		}
	}
	return s.recordRead(ctx, actionlog.Entry{
		CampaignID: p.CampaignID, LeadID: lead.ID, Model: modelName, Result: actionlog.ResultSuccess,
		Detail: map[string]any{"leads": 1, "addresses": len(ids)},
	})
}

func (s *Source) extract(ctx context.Context, system, user string) (llm.Response, error) {
	return s.model.Complete(ctx, llm.Request{
		Task:          "extract",
		PromptID:      promptID,
		PromptVersion: promptVersion,
		System:        system,
		User:          user,
		JSON:          true,
		MaxTokens:     maxReplyTokens,
	})
}

func (s *Source) recordRead(ctx context.Context, e actionlog.Entry) error {
	e.At = s.clock.Now()
	e.Type = actionlog.SourcePageRead
	e.PromptID = promptID
	e.PromptVersion = promptVersion
	_, err := s.log.Record(ctx, e)
	return err
}

func (s *Source) recordSkip(ctx context.Context, campaignID int64, reason string, detail map[string]any) error {
	_, err := s.log.Record(ctx, actionlog.Entry{
		At:         s.clock.Now(),
		Type:       actionlog.SourcePageRead,
		CampaignID: campaignID,
		Result:     actionlog.ResultSkipped,
		Reason:     reason,
		Detail:     detail,
	})
	return err
}

func eligibleLinks(page sitecheck.Page, requestURL string) ([]string, map[string]bool) {
	candidates := make([]string, 0, len(page.Links))
	allowed := make(map[string]bool, len(page.Links))
	for _, link := range page.Links {
		if link == page.FinalURL || link == requestURL || isBlockedURL(link) || allowed[link] {
			continue
		}
		allowed[link] = true
		candidates = append(candidates, link)
	}
	return candidates, allowed
}

func zeroCounts(mode string) map[string]any {
	if mode == modeListing {
		return map[string]any{"links": 0, "queued": 0, "dropped": 0}
	}
	return map[string]any{"leads": 0, "addresses": 0}
}

func emailIdentities(raw []string) []leads.Identity {
	seen := make(map[string]bool, len(raw))
	ids := make([]leads.Identity, 0, len(raw))
	for _, r := range raw {
		addr := leads.NormalizeEmail(r)
		if addr == "" || seen[addr] {
			continue
		}
		seen[addr] = true
		ids = append(ids, leads.Identity{
			Channel:   "email",
			Kind:      "email",
			Value:     addr,
			Published: true,
		})
	}
	return ids
}

func parseTargetURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, false
	}
	return u, true
}

func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
